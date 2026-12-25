package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"prochub/internal/config"
	"prochub/internal/control"
	"prochub/internal/logging"
	"prochub/internal/platform"
	"prochub/internal/process"
	"prochub/internal/service"
	"prochub/internal/store"
	"prochub/internal/updater"

	"github.com/google/uuid"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

const (
	AppName        = "prochub"
	AppDisplayName = "ProcHub"
)

// App struct
type App struct {
	ctx           context.Context
	pm            *process.Manager
	store         *store.Store
	config        config.AppConfig
	loggers       map[string]*ProcessLogger
	autoStartMgr  *service.AutoStartManager
	wslMgr        *service.WSLManager
	controlServer *control.Server
	systemLogger  *logging.RollingStore
	wailsLogger   *logging.WailsLogger
	updateMgr     *updater.Manager
	dataDir       string
	// configMu serializes configuration writes. Reads and writes can originate
	// from the GUI, the CLI control server and the tray at the same time, so
	// every read-modify-write sequence must hold this lock to avoid lost
	// updates when two callers patch different fields concurrently.
	configMu sync.Mutex
	// processMu serializes process definition writes for the same reason.
	processMu sync.Mutex
	// logMu guards loggers. The process manager's output goroutines look a
	// logger up for every single log line, while adding, importing and removing
	// a process replaces or drops entries from the GUI side. An unguarded map
	// turns that overlap into a fatal "concurrent map read and map write", which
	// no recover can catch and which takes the whole application down. Reads use
	// the read side only so a log burst never queues behind a config write.
	logMu sync.RWMutex
}

// ProcessLogger holds the logger for a specific process
type ProcessLogger struct {
	store *logging.RollingStore
}

// loggerFor returns the logger registered for a process, or nil when it has
// none (removed already, or not created yet).
func (a *App) loggerFor(id string) *ProcessLogger {
	a.logMu.RLock()
	defer a.logMu.RUnlock()
	return a.loggers[id]
}

// setLogger registers the logger of a process, replacing any previous one.
func (a *App) setLogger(id string, logger *ProcessLogger) {
	a.logMu.Lock()
	defer a.logMu.Unlock()
	if a.loggers == nil {
		a.loggers = make(map[string]*ProcessLogger)
	}
	a.loggers[id] = logger
}

// removeLogger drops the logger of a removed process.
func (a *App) removeLogger(id string) {
	a.logMu.Lock()
	defer a.logMu.Unlock()
	delete(a.loggers, id)
}

// NewApp creates a new App application struct
func NewApp() *App {
	dataDir := platform.MustDataDir()

	app := &App{
		dataDir:      dataDir,
		pm:           process.NewManager(),
		store:        store.NewStore(dataDir),
		loggers:      make(map[string]*ProcessLogger),
		autoStartMgr: service.NewAutoStartManager(AppName, AppDisplayName),
		wslMgr:       service.NewWSLManager(),
		wailsLogger:  logging.NewWailsLogger(),
	}
	app.updateMgr = updater.New(updater.Options{
		Endpoint:       updateEndpoint(),
		CurrentVersion: appConfig.Version,
		DataDir:        dataDir,
		UserAgent:      fmt.Sprintf("AppOpen/%s/%s", appConfig.Name, appConfig.Version),
		Platform:       updater.CurrentPlatform(),
		// Updates require a full stop, exactly like quitting: no managed
		// process may keep running while the installation is replaced.
		RunningProcesses: func() []string { return app.pm.ActiveNames() },
		OnEvent: func(ev updater.Event) {
			if app.ctx != nil {
				runtime.EventsEmit(app.ctx, ev.Type, ev.State)
			}
		},
	})
	return app
}

// updateEndpoint allows local testing against a development backend.
func updateEndpoint() string {
	if value := os.Getenv("PROCHUB_UPDATE_ENDPOINT"); value != "" {
		return value
	}
	return appConfig.VersionCheckUrl
}

// GetLocale returns the current app locale, implementing platform.AppRef
func (a *App) GetLocale() string {
	defer a.recoverPanic("GetLocale")
	return a.config.Locale
}

// GetCtx returns the Wails context, implementing platform.AppRef
func (a *App) GetCtx() context.Context {
	defer a.recoverPanic("GetCtx")
	return a.ctx
}

// startup is called when the app starts. The context is saved
// so we can call the runtime methods
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx

	// Load configuration
	cfg, err := a.store.Load()
	if err != nil {
		cfg = config.DefaultConfig()
		// Initialize system logger first before logging errors
		a.systemLogger = logging.NewSystemLogger(a.dataDir)
		a.LogSystemError("startup", fmt.Sprintf("Failed to load config, using default: %v", err))
	}
	a.config = cfg

	// Initialize log directory
	if a.config.LogDir == "" {
		a.config.LogDir = "logs"
	}
	logDir := filepath.Join(a.dataDir, a.config.LogDir)
	os.MkdirAll(logDir, 0755)
	// Initialize system logger
	a.systemLogger = logging.NewSystemLogger(a.dataDir)
	// A broken client.json is resolved before any logger exists (the data
	// directory is needed to create one), so its notice is written here.
	if notice := platform.DataDirNotice(); notice != "" {
		a.LogSystemError("startup", notice)
	}
	// Route the Wails framework logger into the same system log file.
	if a.wailsLogger != nil {
		a.wailsLogger.SetSink(func(level, message string) {
			a.LogSystemError("wails."+level, message)
		})
	}
	// Set up log callback for process manager
	a.pm.SetLogCallback(func(processID, stream, line string) {
		logger := a.loggerFor(processID)
		if logger == nil {
			return
		}

		entry := logging.Entry{
			Timestamp: time.Now(),
			Stream:    stream,
			Line:      line,
		}

		// The log window reads the rolling files directly, so this is the only
		// place a line is stored.
		logger.store.Append(entry)
	})

	// Record every spawn/exit/restart/stop to the system log so a stray child
	// process (one entry with two children) can be traced back to its entry,
	// trigger and reason instead of only being visible in the OS process list.
	a.pm.SetLifecycleCallback(func(ev process.LifecycleEvent) {
		a.LogSystemError("process."+string(ev.Action), fmt.Sprintf(
			"id=%s pid=%d reason=%s command=%s", ev.ID, ev.PID, ev.Reason, ev.Command))
	})

	

	// Repair IDs that collide before registering anything: two definitions sharing
	// an ID would let one take over the other's manager entry and log directory.
	a.repairProcessIDs()

	// Register saved processes
	for _, def := range a.config.Processes {
		a.pm.Register(def)

		// Create logger for this process
		a.setLogger(def.ID, a.newProcessLogger(def.ID))

		// Auto-start processes if configured
		if def.AutoStart {
			go a.pm.Start(ctx, def.ID)
		}
	}

	// Start the local control server used by the CLI.
	a.startControlServer()

	// Boot WSL on start-up when the independent WSL auto-start option is enabled.
	if a.config.AutoStartWSL {
		go a.startWSLOnBoot()
	}

	// Log successful startup
	a.LogSystemError("startup", fmt.Sprintf("Application started successfully, version: %s, platform: %s", appConfig.Version, a.autoStartMgr.GetPlatform()))

	// Start automation test HTTP server (no-op without autotest build tag)
	startAutotestServer(ctx, a)
}

// Greet returns a greeting for the given name
func (a *App) Greet(name string) string {
	defer a.recoverPanic("Greet")
	return fmt.Sprintf("Hello %s, It's show time!", name)
}

// AddProcess registers a new process
func (a *App) AddProcess(def process.Definition) error {
	defer a.recoverPanic("AddProcess")
	a.processMu.Lock()
	defer a.processMu.Unlock()

	// Allocate the ID and append the definition under the config lock: the used
	// set and the append have to come from the same snapshot, otherwise two
	// writers can agree on the same number. assignUniqueID keeps a supplied ID
	// that is still free and otherwise picks the lowest free proc-N, the same
	// rule the import path uses.
	added := def
	if err := a.patchConfig(func(cfg *config.AppConfig) {
		assignUniqueID(&added, usedProcessIDs(*cfg))
		if added.RestartPolicy == "" {
			added.RestartPolicy = process.RestartOnFailure
		}
		cfg.Processes = append(cfg.Processes, added)
	}, originGUI); err != nil {
		a.LogSystemError("AddProcess", fmt.Sprintf("Failed to save config after adding process %s: %v", def.Name, err))
		return err
	}

	// Register only after the definition is persisted: a write that failed leaves
	// nothing behind, instead of a process the list cannot show and the UI cannot
	// remove again.
	a.pm.Register(added)

	// Create logger for this process
	a.setLogger(added.ID, a.newProcessLogger(added.ID))

	a.notifyProcessesChanged()
	return nil
}

// RemoveProcess removes a process by ID
func (a *App) RemoveProcess(id string) error {
	defer a.recoverPanic("RemoveProcess")
	// Stop the process first. A child that cannot be stopped keeps the entry: it
	// must stay tracked instead of becoming an orphan nothing can kill.
	if err := a.pm.Stop(id); err != nil {
		a.LogSystemError("RemoveProcess", fmt.Sprintf("Failed to stop process %s: %v", id, err))
		return err
	}

	// Unregister from process manager
	if err := a.pm.Unregister(id); err != nil {
		a.LogSystemError("RemoveProcess", fmt.Sprintf("Failed to unregister process %s: %v", id, err))
		return err
	}

	// Remove from config through the single write path: the read-modify-write
	// stays under the config lock, so a concurrent settings write keeps its field.
	a.processMu.Lock()
	err := a.patchConfig(func(cfg *config.AppConfig) {
		remaining := make([]process.Definition, 0, len(cfg.Processes))
		for _, p := range cfg.Processes {
			if p.ID != id {
				remaining = append(remaining, p)
			}
		}
		cfg.Processes = remaining
	}, originGUI)
	if err != nil {
		a.processMu.Unlock()
		a.LogSystemError("RemoveProcess", fmt.Sprintf("Failed to save config after removing process %s: %v", id, err))
		return err
	}

	// Remove logger
	a.removeLogger(id)
	a.processMu.Unlock()

	a.notifyProcessesChanged()
	return nil
}

// UpdateProcess updates a process configuration
func (a *App) UpdateProcess(id string, def process.Definition) error {
	defer a.recoverPanic("UpdateProcess")
	// Stop the process first (kept outside the lock: it can block for seconds).
	// Re-registering while the old child still runs would replace the entry under
	// a live run loop, so a stop that could not be confirmed aborts the update.
	if err := a.pm.Stop(id); err != nil {
		a.LogSystemError("UpdateProcess", fmt.Sprintf("Failed to stop process %s: %v", id, err))
		return err
	}

	// Update in config through the single write path, keeping the read-modify-write
	// under the config lock so a concurrent settings write keeps its field.
	updated := def
	updated.ID = id // Preserve the ID
	a.processMu.Lock()
	err := a.patchConfig(func(cfg *config.AppConfig) {
		for i, p := range cfg.Processes {
			if p.ID == id {
				cfg.Processes[i] = updated
				break
			}
		}
	}, originGUI)
	a.processMu.Unlock()
	if err != nil {
		a.LogSystemError("UpdateProcess", fmt.Sprintf("Failed to save config after updating process %s: %v", id, err))
		return err
	}

	// Re-register with process manager
	a.pm.Register(updated)

	a.notifyProcessesChanged()
	return nil
}

// SetProcessAutoStart toggles the auto-start flag of a process without
// stopping or restarting the process if it is currently running.
func (a *App) SetProcessAutoStart(id string, enabled bool) error {
	defer a.recoverPanic("SetProcessAutoStart")
	a.processMu.Lock()
	found := false
	err := a.patchConfig(func(cfg *config.AppConfig) {
		for i, p := range cfg.Processes {
			if p.ID == id {
				p.AutoStart = enabled
				cfg.Processes[i] = p
				found = true
				break
			}
		}
	}, originGUI)
	a.processMu.Unlock()
	if err != nil {
		a.LogSystemError("SetProcessAutoStart", fmt.Sprintf("Failed to save config after updating auto-start for process %s: %v", id, err))
		return err
	}
	if !found {
		return fmt.Errorf("process %s not found", id)
	}

	if err := a.pm.SetAutoStart(id, enabled); err != nil {
		a.LogSystemError("SetProcessAutoStart", fmt.Sprintf("Failed to update auto-start flag for process %s: %v", id, err))
		return err
	}

	a.notifyProcessesChanged()
	return nil
}

// StartProcess starts a process by ID
func (a *App) StartProcess(id string) error {
	defer a.recoverPanic("StartProcess")
	err := a.pm.Start(a.ctx, id)
	if err != nil {
		a.LogSystemError("StartProcess", fmt.Sprintf("Failed to start process %s: %v", id, err))
	}
	// The status change happens asynchronously; let the frontend re-read it.
	a.notifyProcessesChanged()
	return err
}

// StopProcess stops a process by ID
func (a *App) StopProcess(id string) error {
	defer a.recoverPanic("StopProcess")
	err := a.pm.Stop(id)
	if err != nil {
		a.LogSystemError("StopProcess", fmt.Sprintf("Failed to stop process %s: %v", id, err))
	}
	a.notifyProcessesChanged()
	return err
}

// RestartProcess restarts a process by ID
func (a *App) RestartProcess(id string) error {
	defer a.recoverPanic("RestartProcess")
	if err := a.pm.Stop(id); err != nil {
		a.LogSystemError("RestartProcess", fmt.Sprintf("Failed to stop process %s during restart: %v", id, err))
		return err
	}
	err := a.pm.Start(a.ctx, id)
	if err != nil {
		a.LogSystemError("RestartProcess", fmt.Sprintf("Failed to start process %s during restart: %v", id, err))
	}
	a.notifyProcessesChanged()
	return err
}

// notifyProcessesChanged tells the frontend that the process list or the state
// of some process changed, so it can re-read the list from the backend.
func (a *App) notifyProcessesChanged() {
	a.emit("processes:changed", map[string]interface{}{})
}

// ListProcesses returns all processes with their status
func (a *App) ListProcesses() []process.Snapshot {
	defer a.recoverPanic("ListProcesses")
	return a.pm.List()
}

// GetConfig returns the current configuration
func (a *App) GetConfig() config.AppConfig {
	defer a.recoverPanic("GetConfig")
	return a.config
}

// UpdateConfig updates the configuration
func (a *App) UpdateConfig(cfg config.AppConfig) error {
	defer a.recoverPanic("UpdateConfig")
	return a.applyConfig(cfg, originGUI)
}

// SelectDirectory opens a directory selection dialog
func (a *App) SelectDirectory() (string, error) {
	defer a.recoverPanic("SelectDirectory")
	dir, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Select Working Directory",
	})
	if err != nil {
		return "", err
	}
	return dir, nil
}

// DataDirInfo describes the effective data directory resolved at runtime.
type DataDirInfo struct {
	// Path is the absolute directory where app data is stored.
	Path string `json:"path"`
	// IsDefault is true when Path is the built-in default (~/.prochub/data).
	IsDefault bool `json:"isDefault"`
}

// GetDataDirInfo returns the effective data directory and whether it is the
// built-in default, so the UI can warn about a custom location.
func (a *App) GetDataDirInfo() DataDirInfo {
	defer a.recoverPanic("GetDataDirInfo")
	return DataDirInfo{
		Path:      a.dataDir,
		IsDefault: platform.IsDefaultDataDir(),
	}
}

// OpenDataDir opens the effective data directory in the system file manager.
func (a *App) OpenDataDir() error {
	defer a.recoverPanic("OpenDataDir")
	return platform.RevealPath(a.dataDir)
}

// SelectFile opens a file selection dialog for selecting executable/command
func (a *App) SelectFile() (string, error) {
	defer a.recoverPanic("SelectFile")
	file, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Select Command/Executable",
	})
	if err != nil {
		return "", err
	}
	return file, nil
}

// GetAutoStartEnabled returns whether auto-start is enabled
func (a *App) GetAutoStartEnabled() (bool, error) {
	defer a.recoverPanic("GetAutoStartEnabled")
	return a.autoStartMgr.IsEnabled()
}

// SetAutoStartEnabled enables or disables auto-start
func (a *App) SetAutoStartEnabled(enabled bool) error {
	defer a.recoverPanic("SetAutoStartEnabled")
	return a.patchConfig(func(cfg *config.AppConfig) { cfg.AutoStart = enabled }, originGUI)
}

// GetAutoStartWSLEnabled returns whether WSL should start together with the app.
func (a *App) GetAutoStartWSLEnabled() bool {
	defer a.recoverPanic("GetAutoStartWSLEnabled")
	return a.config.AutoStartWSL
}

// SetAutoStartWSLEnabled enables or disables starting WSL when the app boots.
// It is an independent setting: it does not require the application auto-start
// option to be enabled, and it does not block manual start/stop.
func (a *App) SetAutoStartWSLEnabled(enabled bool) error {
	defer a.recoverPanic("SetAutoStartWSLEnabled")
	return a.patchConfig(func(cfg *config.AppConfig) { cfg.AutoStartWSL = enabled }, originGUI)
}

// GetWSLStatus returns the current WSL runtime status.
func (a *App) GetWSLStatus() service.WSLStatus {
	defer a.recoverPanic("GetWSLStatus")
	return a.wslMgr.Status()
}

// StartWSL boots the default WSL distribution.
func (a *App) StartWSL() error {
	defer a.recoverPanic("StartWSL")
	if err := a.wslMgr.Start(); err != nil {
		a.LogSystemError("StartWSL", fmt.Sprintf("Failed to start WSL: %v", err))
		return err
	}
	return nil
}

// StopWSL shuts down the whole WSL subsystem.
func (a *App) StopWSL() error {
	defer a.recoverPanic("StopWSL")
	if err := a.wslMgr.Stop(); err != nil {
		a.LogSystemError("StopWSL", fmt.Sprintf("Failed to stop WSL: %v", err))
		return err
	}
	return nil
}

// RestartWSL shuts down and boots the WSL subsystem again.
func (a *App) RestartWSL() error {
	defer a.recoverPanic("RestartWSL")
	if err := a.wslMgr.Restart(); err != nil {
		a.LogSystemError("RestartWSL", fmt.Sprintf("Failed to restart WSL: %v", err))
		return err
	}
	return nil
}

// startWSLOnBoot boots WSL when the WSL auto-start option is enabled. The
// option is independent from the application auto-start option.
func (a *App) startWSLOnBoot() {
	if a.wslMgr == nil {
		return
	}
	if err := a.wslMgr.Start(); err != nil {
		a.LogSystemError("wsl", fmt.Sprintf("Failed to auto-start WSL: %v", err))
		return
	}
	a.LogSystemError("wsl", "WSL started automatically on boot")
}

// GetPlatform returns the current operating system
func (a *App) GetPlatform() string {
	defer a.recoverPanic("GetPlatform")
	return a.autoStartMgr.GetPlatform()
}

// GetAppName returns the application display name
func (a *App) GetAppName() string {
	defer a.recoverPanic("GetAppName")
	return AppDisplayName
}

// GetAppVersion returns the current app version
func (a *App) GetAppVersion() string {
	defer a.recoverPanic("GetAppVersion")
	return appConfig.Version
}

// GetSystemVersion returns detailed system version information
func (a *App) GetSystemVersion() map[string]string {
	defer a.recoverPanic("GetSystemVersion")
	info := make(map[string]string)
	info["os"] = goruntime.GOOS
	info["arch"] = goruntime.GOARCH
	info["platform"] = a.autoStartMgr.GetPlatform()

	// Get OS version based on platform
	var cmd *exec.Cmd
	switch goruntime.GOOS {
	case "darwin":
		cmd = exec.Command("sw_vers", "-productVersion")
	case "linux":
		cmd = exec.Command("lsb_release", "-ds")
		// Fallback to /etc/os-release if lsb_release not available
		if _, err := exec.LookPath("lsb_release"); err != nil {
			cmd = exec.Command("sh", "-c", "cat /etc/os-release | grep PRETTY_NAME | cut -d'=' -f2 | tr -d '\"'")
		}
	case "windows":
		cmd = exec.Command("cmd", "/c", "ver")
	}

	if cmd != nil {
		if output, err := cmd.Output(); err == nil {
			info["osVersion"] = strings.TrimSpace(platform.DecodeOutput(output))
		} else {
			info["osVersion"] = "unknown"
		}
	}

	// Get hostname
	if hostname, err := os.Hostname(); err == nil {
		info["hostname"] = hostname
	}

	info["goVersion"] = goruntime.Version()
	info["numCPU"] = fmt.Sprintf("%d", goruntime.NumCPU())

	return info
}

// LogSystemError logs system errors to the system log file
func (a *App) LogSystemError(component, message string) {
	if a.systemLogger == nil {
		return
	}
	entry := logging.Entry{
		Timestamp: time.Now(),
		Stream:    component,
		Line:      message,
	}
	a.systemLogger.Append(entry)
}

// LogFrontendError writes a renderer-side event or error to the system log. It
// is the local counterpart of the remote analytics report, so renderer errors
// are still recorded when offline or when the analytics endpoint is down.
func (a *App) LogFrontendError(level string, label string, data map[string]interface{}) {
	defer a.recoverPanic("LogFrontendError")
	if a.systemLogger == nil {
		return
	}
	if level != "error" {
		level = "info"
	}
	line := label
	if len(data) > 0 {
		if raw, err := json.Marshal(data); err == nil {
			line = label + " " + string(raw)
		}
	}
	a.systemLogger.Append(logging.Entry{
		Timestamp: time.Now(),
		Stream:    "renderer." + level,
		Line:      line,
	})
}

// recoverPanic logs the panic that aborted a bound method call (with its stack)
// to the system log, then re-panics so the Wails dispatcher still turns the
// call into a rejected promise for the frontend instead of a silent success.
// It is meant to be used as `defer a.recoverPanic("MethodName")`.
func (a *App) recoverPanic(name string) {
	if r := recover(); r != nil {
		a.LogSystemError("panic", fmt.Sprintf("%s panicked: %v\n%s", name, r, debug.Stack()))
		panic(r)
	}
}

// GetSystemLogs returns system logs in the given local time range
// ("YYYY-MM-DD HH:mm:ss"). Empty or invalid bounds fall back to the last 24
// hours.
func (a *App) GetSystemLogs(startTime string, endTime string) (string, error) {
	defer a.recoverPanic("GetSystemLogs")
	var logs strings.Builder

	// Collect application system logs
	dataDir := a.dataDir
	if dataDir == "" {
		dataDir = platform.MustDataDir()
	}
	systemLogDir := logging.SystemLogDir(dataDir)
	start, end := resolveSystemLogRange(startTime, endTime, time.Now())

	logs.WriteString("=== Application System Logs ===\n")
	if entries, err := os.ReadDir(systemLogDir); err == nil {
		totalSize := 0
		maxSize := systemLogMaxBytes

		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}

			filePath := filepath.Join(systemLogDir, entry.Name())
			content, err := os.ReadFile(filePath)
			if err != nil {
				continue
			}
			filtered := filterSystemLogContent(string(content), start, end)
			if filtered == "" {
				continue
			}
			section := fmt.Sprintf("\n--- %s ---\n%s", entry.Name(), filtered)
			if totalSize+len(section) > maxSize {
				logs.WriteString(fmt.Sprintf("\n... (remaining logs truncated, limit %dKB reached)\n", maxSize/1024))
				break
			}
			logs.WriteString(section)
			totalSize += len(section)
		}

		if totalSize == 0 {
			logs.WriteString("No system logs found in the selected time range\n")
		}
	} else {
		logs.WriteString(fmt.Sprintf("Unable to read system logs directory: %v\n", err))
	}

	return logs.String(), nil
}

// GetAppConfig returns application configuration
func (a *App) GetAppConfig() map[string]interface{} {
	defer a.recoverPanic("GetAppConfig")
	return map[string]interface{}{
		"name":            appConfig.Name,
		"title":           appConfig.Title,
		"slogan":          appConfig.Slogan,
		"version":         appConfig.Version,
		"website":         appConfig.Website,
		"websiteGithub":   appConfig.WebsiteGithub,
		"websiteGitee":    appConfig.WebsiteGitee,
		"apiBaseUrl":      appConfig.ApiBaseUrl,
		"analyticsUrl":    appConfig.AnalyticsUrl,
		"versionCheckUrl": appConfig.VersionCheckUrl,
		"feedbackUrl":     appConfig.FeedbackUrl,
		"guideUrl":        appConfig.GuideUrl,
		"helpUrl":         appConfig.HelpUrl,
	}
}

// GetProcess returns a single process by ID
func (a *App) GetProcess(id string) (process.Snapshot, error) {
	defer a.recoverPanic("GetProcess")
	return a.pm.Get(id)
}

// AnalyticsEvent represents an analytics event to be sent
type AnalyticsEvent struct {
	Name string                 `json:"name"`
	Data map[string]interface{} `json:"data,omitempty"`
}

// AnalyticsPayload is the request body format for analytics
type AnalyticsPayload struct {
	Data []AnalyticsEvent `json:"data"`
}

const baseURL = "https://open.tecmz.com/open_app/ProcHub"

// AppConfig holds application-wide configuration
var appConfig = struct {
	Name            string
	Title           string
	Slogan          string
	Version         string
	Website         string
	WebsiteGithub   string
	WebsiteGitee    string
	ApiBaseUrl      string
	AnalyticsUrl    string
	VersionCheckUrl string
	FeedbackUrl     string
	GuideUrl        string
	HelpUrl         string
}{
	Name:            "ProcHub",
	Title:           "ProcHub",
	Slogan:          "Manage processes easily",
	Version:         "0.9.0",
	Website:         baseURL,
	WebsiteGithub:   "https://github.com/modstart-lib/prochub",
	WebsiteGitee:    "https://gitee.com/modstart-lib/prochub",
	ApiBaseUrl:      baseURL + "/api",
	AnalyticsUrl:    baseURL + "/app_manager/collect",
	VersionCheckUrl: baseURL + "/app_manager/updater",
	FeedbackUrl:     baseURL + "/feedback_ticket",
	GuideUrl:        baseURL + "/app_manager/guide",
	HelpUrl:         baseURL + "/app_manager/help",
}

// getDeviceUUID returns a persistent UUID for this device
func (a *App) getDeviceUUID() string {
	// Try to load existing UUID from config
	if a.config.DeviceUUID != "" {
		return a.config.DeviceUUID
	}

	// Generate new UUID
	newUUID := uuid.New().String()

	// Persist through the single write path, keeping the read-modify-write under
	// the config lock: assigning a new snapshot here would drop a process added
	// concurrently. A caller that never persisted keeps the value it asked for.
	chosen := newUUID
	_ = a.patchConfig(func(cfg *config.AppConfig) {
		if cfg.DeviceUUID != "" {
			chosen = cfg.DeviceUUID
			return
		}
		cfg.DeviceUUID = newUUID
	}, originGUI)

	return chosen
}

// getPlatform returns the current platform name
func getPlatform() string {
	switch goruntime.GOOS {
	case "darwin":
		return "mac"
	case "windows":
		return "win"
	case "linux":
		return "linux"
	default:
		return goruntime.GOOS
	}
}

// getPlatformArch returns the current platform architecture
func getPlatformArch() string {
	switch goruntime.GOARCH {
	case "amd64":
		return "x64"
	case "arm64":
		return "arm64"
	case "386":
		return "x86"
	default:
		return goruntime.GOARCH
	}
}

// getPlatformVersion returns the OS version
func getPlatformVersion() string {
	switch goruntime.GOOS {
	case "darwin":
		// macOS: use sw_vers command
		out, err := exec.Command("sw_vers", "-productVersion").Output()
		if err == nil {
			return strings.TrimSpace(string(out))
		}
	case "windows":
		// Windows: use cmd /c ver
		out, err := exec.Command("cmd", "/c", "ver").Output()
		if err == nil {
			// Parse "Microsoft Windows [Version 10.0.19041.1234]"
			s := platform.DecodeOutput(out)
			if start := strings.Index(s, "[Version "); start != -1 {
				s = s[start+9:]
				if end := strings.Index(s, "]"); end != -1 {
					return strings.TrimSpace(s[:end])
				}
			}
		}
	case "linux":
		// Linux: try /etc/os-release
		data, err := os.ReadFile("/etc/os-release")
		if err == nil {
			for _, line := range strings.Split(string(data), "\n") {
				if strings.HasPrefix(line, "VERSION_ID=") {
					v := strings.TrimPrefix(line, "VERSION_ID=")
					return strings.Trim(v, "\"")
				}
			}
		}
	}
	return "0"
}

// SendAnalytics sends analytics events to the collection endpoint
func (a *App) SendAnalytics(events []AnalyticsEvent) {
	defer a.recoverPanic("SendAnalytics")
	go func() {
		client := &http.Client{Timeout: 10 * time.Second}

		// Build User-Agent: AppOpen/{AppName}/{Version} Platform/{PlatformName}/{PlatformArch}/{PlatformVersion}/{UUID}
		userAgent := fmt.Sprintf("AppOpen/%s/%s Platform/%s/%s/%s/%s",
			appConfig.Name,
			appConfig.Version,
			getPlatform(),
			getPlatformArch(),
			getPlatformVersion(),
			a.getDeviceUUID(),
		)

		// Build form data
		formData := map[string]interface{}{
			"uuid":    a.getDeviceUUID(),
			"version": appConfig.Version,
			"data":    events,
			"platform": map[string]string{
				"name":    getPlatform(),
				"arch":    getPlatformArch(),
				"version": getPlatformVersion(),
			},
		}

		jsonData, err := json.Marshal(formData)
		if err != nil {
			fmt.Printf("[Analytics] Failed to marshal payload: %v\n", err)
			return
		}

		req, err := http.NewRequest("POST", appConfig.AnalyticsUrl, bytes.NewBuffer(jsonData))
		if err != nil {
			fmt.Printf("[Analytics] Failed to create request: %v\n", err)
			return
		}

		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", userAgent)

		resp, err := client.Do(req)
		if err != nil {
			fmt.Printf("[Analytics] Failed to send request: %v\n", err)
			return
		}
		defer resp.Body.Close()

	}()
}

// SaveLogsToFile opens a save dialog and saves logs to the selected file
func (a *App) SaveLogsToFile(processName string, content string) error {
	defer a.recoverPanic("SaveLogsToFile")
	return a.saveTextWithDialog(fmt.Sprintf("%s-logs.txt", processName), content)
}

// saveTextWithDialog asks for a destination and writes content there. It is
// shared by the log window export and the feedback attachment.
func (a *App) saveTextWithDialog(defaultFilename string, content string) error {
	filePath, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           "Save Logs",
		DefaultFilename: defaultFilename,
		Filters: []runtime.FileFilter{
			{DisplayName: "Text Files", Pattern: "*.txt"},
			{DisplayName: "All Files", Pattern: "*.*"},
		},
	})
	if err != nil {
		return err
	}
	if filePath == "" {
		return nil // User cancelled
	}
	return os.WriteFile(filePath, []byte(content), 0644)
}

// ShowWindow shows the main window (used by the frontend)
func (a *App) ShowWindow() {
	defer a.recoverPanic("ShowWindow")
	platform.ShowMainWindow(a.ctx)
}

// HideWindow hides the main window and Dock icon
func (a *App) HideWindow() {
	defer a.recoverPanic("HideWindow")
	runtime.WindowHide(a.ctx)
	// Hide Dock icon on macOS
	platform.HideDockIcon()
}

// PrepareQuit marks the application as quitting so the window close handler
// stops preventing the close. Implements platform.AppRef.
func (a *App) PrepareQuit() {
	defer a.recoverPanic("PrepareQuit")
	a.logLifecycle("quit prepared: window close will now let the app exit")
	SetQuitting(true)
}

// RunningProcessNames returns the names of processes that are still running or
// starting. Implements platform.AppRef.
func (a *App) RunningProcessNames() []string {
	defer a.recoverPanic("RunningProcessNames")
	return a.pm.RunningNames()
}

// NotifyQuitBlocked tells the frontend that quitting was blocked because some
// processes are still running. Implements platform.AppRef.
func (a *App) NotifyQuitBlocked(names []string) {
	defer a.recoverPanic("NotifyQuitBlocked")
	if a.ctx == nil {
		return
	}
	runtime.EventsEmit(a.ctx, "app:quitBlocked", map[string]interface{}{
		"count": len(names),
		"names": names,
	})
}

// DescribeProcesses renders every process entry with its status and pid. It is
// logged around a tray quit so a report shows why the quit was blocked (or why
// the app believed nothing was running). Implements platform.AppRef.
func (a *App) DescribeProcesses() string {
	defer a.recoverPanic("DescribeProcesses")

	snapshots := a.pm.List()
	if len(snapshots) == 0 {
		return "no processes configured"
	}

	parts := make([]string, 0, len(snapshots))
	for _, snapshot := range snapshots {
		name := snapshot.Definition.Name
		if name == "" {
			name = snapshot.Definition.ID
		}
		part := fmt.Sprintf("%s(%s) status=%s pid=%d restarts=%d",
			name, snapshot.Definition.ID, snapshot.Status, snapshot.PID, snapshot.Restarts)
		if snapshot.LastError != "" {
			part += " lastError=" + snapshot.LastError
		}
		parts = append(parts, part)
	}
	return "processes: " + strings.Join(parts, "; ")
}

// QuitApp quits the application. Quitting is blocked while any process is still
// running: the window is shown and the frontend displays a warning instead.
func (a *App) QuitApp() {
	defer a.recoverPanic("QuitApp")
	a.logLifecycle("quit requested from the frontend")
	if names := a.pm.RunningNames(); len(names) > 0 {
		platform.ShowMainWindow(a.ctx)
		a.NotifyQuitBlocked(names)
		return
	}

	SetQuitting(true)
	runtime.Quit(a.ctx)
}

// CheckUpdate queries the update backend (or GitHub) and returns the state.
func (a *App) CheckUpdate(channel string) (updater.State, error) {
	defer a.recoverPanic("CheckUpdate")
	if channel != "" {
		a.updateMgr.SetChannel(channel)
	}
	return a.updateMgr.Check(a.ctx)
}

// StartUpdateDownload downloads the newest asset in the background. Progress
// and the final state are pushed through the update:state event.
func (a *App) StartUpdateDownload() error {
	defer a.recoverPanic("StartUpdateDownload")
	go func() {
		if _, err := a.updateMgr.Download(context.Background()); err != nil {
			a.LogSystemError("update", "download failed: "+err.Error())
		}
	}()
	return nil
}

// InstallUpdate replaces the installation and restarts the application. It
// fails while any managed process is still running.
func (a *App) InstallUpdate() (updater.InstallResult, error) {
	defer a.recoverPanic("InstallUpdate")
	result, _, err := a.updateMgr.Install(a.ctx)
	if err != nil {
		return result, err
	}
	if result.RestartRequired {
		SetQuitting(true)
		go func() {
			time.Sleep(500 * time.Millisecond)
			runtime.Quit(a.ctx)
		}()
	}
	return result, nil
}

// GetUpdateState returns the last known update state.
func (a *App) GetUpdateState() updater.State {
	defer a.recoverPanic("GetUpdateState")
	return a.updateMgr.State()
}

// SetUpdateChannel switches between the stable and beta release channels.
func (a *App) SetUpdateChannel(channel string) updater.State {
	defer a.recoverPanic("SetUpdateChannel")
	a.updateMgr.SetChannel(channel)
	return a.updateMgr.State()
}

// VersionInfo represents version information from the server
type VersionInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Time    string `json:"time"`
	Url     string `json:"url,omitempty"`
}

// versionCheckResponse is the API response format
type versionCheckResponse struct {
	Code int         `json:"code"`
	Data VersionInfo `json:"data"`
}

// CheckVersion checks for new version from the server
func (a *App) CheckVersion() (VersionInfo, error) {
	defer a.recoverPanic("CheckVersion")
	client := &http.Client{Timeout: 10 * time.Second}

	// Build User-Agent: AppOpen/{AppName}/{Version} Platform/{PlatformName}/{PlatformArch}/{PlatformVersion}/{UUID}
	userAgent := fmt.Sprintf("AppOpen/%s/%s Platform/%s/%s/%s/%s",
		appConfig.Name,
		appConfig.Version,
		getPlatform(),
		getPlatformArch(),
		getPlatformVersion(),
		a.getDeviceUUID(),
	)

	// Build form data
	formData := map[string]interface{}{
		"uuid":    a.getDeviceUUID(),
		"version": appConfig.Version,
		"platform": map[string]string{
			"name":    getPlatform(),
			"arch":    getPlatformArch(),
			"version": getPlatformVersion(),
		},
	}

	jsonData, err := json.Marshal(formData)
	if err != nil {
		return VersionInfo{}, fmt.Errorf("failed to marshal request: %w", err)
	}

	req, err := http.NewRequest("POST", appConfig.VersionCheckUrl, bytes.NewBuffer(jsonData))
	if err != nil {
		return VersionInfo{}, fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", userAgent)

	resp, err := client.Do(req)
	if err != nil {
		return VersionInfo{}, fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return VersionInfo{}, fmt.Errorf("HTTP error: status %d", resp.StatusCode)
	}

	var result versionCheckResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return VersionInfo{}, fmt.Errorf("failed to decode response: %w", err)
	}

	if result.Code != 0 {
		return VersionInfo{}, fmt.Errorf("API error: code %d", result.Code)
	}

	return result.Data, nil
}

// shutdown is called when the app is closing
func (a *App) shutdown(ctx context.Context) {
	// Stop the CLI control server and remove its auth file
	a.stopControlServer()

	// Log shutdown
	a.LogSystemError("shutdown", "Application is shutting down")

	// Stop all running processes gracefully
	a.pm.StopAll()

	// Final log
	a.LogSystemError("shutdown", "Application shutdown complete")
}
