package process

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"prochub/internal/platform"
)

const (
	// GracefulStopTimeout is the time to wait for graceful process termination
	GracefulStopTimeout = 5 * time.Second
	// forceKillTimeout bounds how long a stop waits for the process to disappear
	// after the force kill.
	forceKillTimeout = 2 * time.Second
	// stopPollInterval is how often a stop re-checks whether the process is gone.
	stopPollInterval = 50 * time.Millisecond
	// retryCooldown is the pause between an automatic restart and the next
	// spawn attempt.
	retryCooldown = 2 * time.Second
	// retryPollInterval is how often the cooldown re-checks for a stop request,
	// so a stop during the cooldown takes effect promptly.
	retryPollInterval = 50 * time.Millisecond
	// loopExitTimeout bounds how long Stop waits for a run loop to end. It must
	// cover a full graceful wait plus the force kill, because the loop is the
	// only goroutine that can reap a child it is waiting on.
	loopExitTimeout = GracefulStopTimeout + forceKillTimeout + time.Second
)

var (
	ErrNotFound = errors.New("process not found")
	// ErrStillStopping is returned by Start while a stop request for the same
	// entry has not finished. Returning nil there made a start/restart look
	// successful while nothing was started.
	ErrStillStopping = errors.New("process is still stopping")
	// errProcessStillRunning means a stop could not confirm that the process is
	// gone; callers must not report the process as stopped then.
	errProcessStillRunning = errors.New("process did not stop")
)

// LogCallback is called when process outputs data
type LogCallback func(processID, stream, line string)

// LifecycleAction identifies a process lifecycle transition.
type LifecycleAction string

const (
	// ActionSpawn is emitted whenever a child process is started (successfully
	// or not).
	ActionSpawn LifecycleAction = "spawn"
	// ActionExit is emitted when a child process has exited.
	ActionExit LifecycleAction = "exit"
	// ActionRestart is emitted when the run loop schedules an automatic retry.
	ActionRestart LifecycleAction = "restart"
	// ActionStop is emitted when a stop is requested for an entry.
	ActionStop LifecycleAction = "stop"
)

// LifecycleEvent records one process lifecycle transition for auditing. Without
// it "one entry ended up with two children" can only be reconstructed from the
// OS process list, which loses the trigger and the owning entry.
type LifecycleEvent struct {
	Action  LifecycleAction
	ID      string
	PID     int
	Command string
	Reason  string
}

// LifecycleCallback receives lifecycle events for audit logging.
type LifecycleCallback func(LifecycleEvent)

type Manager struct {
	mu                sync.RWMutex
	entries           map[string]*entry
	logCallback       LogCallback
	lifecycleCallback LifecycleCallback
}

type entry struct {
	definition Definition
	restarts   int
	status     Status
	cmd        *exec.Cmd
	// pid is the process id of the current child, published only after the
	// child started successfully and cleared when the loop ends. It is kept
	// separate from cmd because cmd.Process is written by exec.Cmd.Start() and
	// reading it from another goroutine (List/Get/Stop) would race with Start.
	pid             int
	lastError       string
	manuallyStopped bool // true when stopped by user, false when stopped automatically
	// loopActive is true while a run loop is alive for this entry. It is the
	// authoritative "is this entry started" flag: status is not usable for that
	// because it also reflects non-running states (retry cooldown, errored)
	// during which the loop is still alive and will spawn again.
	loopActive bool
}

func NewManager() *Manager {
	return &Manager{
		entries: make(map[string]*entry),
	}
}

// SetLogCallback sets the callback function for process logs
func (m *Manager) SetLogCallback(cb LogCallback) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.logCallback = cb
}

// SetLifecycleCallback sets the callback function for lifecycle audit events.
func (m *Manager) SetLifecycleCallback(cb LifecycleCallback) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lifecycleCallback = cb
}

func (m *Manager) emitLifecycle(ev LifecycleEvent) {
	m.mu.RLock()
	cb := m.lifecycleCallback
	m.mu.RUnlock()
	if cb != nil {
		cb(ev)
	}
}

func (m *Manager) List() []Snapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()

	snapshots := make([]Snapshot, 0, len(m.entries))
	for _, item := range m.entries {
		snapshots = append(snapshots, Snapshot{
			Definition: item.definition,
			PID:        item.pid,
			Status:     item.status,
			Restarts:   item.restarts,
			LastError:  item.lastError,
		})
	}
	return snapshots
}

func (m *Manager) Register(def Definition) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.entries[def.ID] = &entry{
		definition: def,
		status:     StatusStopped,
	}
}

// UpdateDefinition replaces the stored definition of an existing entry without
// touching its runtime state. A running process keeps running and uses the new
// command only after its next start or restart, which makes it safe for bulk
// operations such as importing configuration over live processes.
func (m *Manager) UpdateDefinition(id string, def Definition) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	item, ok := m.entries[id]
	if !ok {
		return ErrNotFound
	}
	// The entry is keyed by ID; never let a caller move it under another key.
	def.ID = id
	item.definition = def
	return nil
}

// SetAutoStart updates the auto-start flag of a process without disturbing a
// running process (it does not stop or restart the process).
func (m *Manager) SetAutoStart(id string, enabled bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	item, ok := m.entries[id]
	if !ok {
		return ErrNotFound
	}
	item.definition.AutoStart = enabled
	return nil
}

// Unregister removes a process from the manager
func (m *Manager) Unregister(id string) error {
	m.mu.Lock()
	item, ok := m.entries[id]
	if !ok {
		m.mu.Unlock()
		return ErrNotFound
	}

	// Stop the process if a run loop is still alive. A stop that cannot confirm
	// the child's death keeps the entry registered: dropping it would leave a
	// running process that nothing can track or kill any more.
	if item.loopActive {
		m.mu.Unlock()
		if err := m.Stop(id); err != nil {
			return err
		}
		m.mu.Lock()
	}

	delete(m.entries, id)
	m.mu.Unlock()
	return nil
}

// Get returns a snapshot for a specific process
func (m *Manager) Get(id string) (Snapshot, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	item, ok := m.entries[id]
	if !ok {
		return Snapshot{}, ErrNotFound
	}

	return Snapshot{
		Definition: item.definition,
		PID:        item.pid,
		Status:     item.status,
		Restarts:   item.restarts,
		LastError:  item.lastError,
	}, nil
}

// RunningNames returns the names of all processes that currently hold a child:
// running, starting, and stopping (its child is still alive until the stop
// finishes). It is used to block quitting while processes are still active.
func (m *Manager) RunningNames() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()

	names := make([]string, 0, len(m.entries))
	for _, item := range m.entries {
		if item.status == StatusRunning || item.status == StatusStarting || item.status == StatusStopping {
			name := item.definition.Name
			if name == "" {
				name = item.definition.ID
			}
			names = append(names, name)
		}
	}
	return names
}

// ActiveNames returns the names of processes whose run loop is alive. Unlike
// RunningNames it also covers entries in retry cooldown, which would spawn
// again moments later, so update guards must use this.
func (m *Manager) ActiveNames() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()

	names := make([]string, 0, len(m.entries))
	for _, item := range m.entries {
		if item.loopActive {
			name := item.definition.Name
			if name == "" {
				name = item.definition.ID
			}
			names = append(names, name)
		}
	}
	return names
}

// StopAll stops all processes
func (m *Manager) StopAll() {
	m.mu.RLock()
	ids := make([]string, 0, len(m.entries))
	for id, item := range m.entries {
		if item.loopActive {
			ids = append(ids, id)
		}
	}
	m.mu.RUnlock()

	for _, id := range ids {
		_ = m.Stop(id)
	}
}

func (m *Manager) Start(ctx context.Context, id string) error {
	m.mu.Lock()
	item, ok := m.entries[id]
	if !ok {
		m.mu.Unlock()
		return ErrNotFound
	}

	// The run loop is the only thing that spawns children, so the entry is
	// already started whenever its loop is alive - regardless of the status
	// field, which also holds non-running values (retry cooldown, errored)
	// while the loop is still alive and will spawn again. Guarding on status
	// alone let a second Start launch a second loop (and a second child).
	if item.loopActive {
		stopping := item.status == StatusStopping
		m.mu.Unlock()
		if stopping {
			// Report the truth instead of a nil that reads as "started": the old
			// child is still there, so nothing was started.
			return ErrStillStopping
		}
		return nil
	}

	item.loopActive = true
	item.manuallyStopped = false // Reset manual stop flag when starting
	item.status = StatusStarting
	m.mu.Unlock()

	go m.run(ctx, id)
	return nil
}

func (m *Manager) Stop(id string) error {
	m.mu.Lock()
	item, ok := m.entries[id]
	if !ok {
		m.mu.Unlock()
		return ErrNotFound
	}

	// Mark the entry as stopping, not stopped: the child is still alive until
	// terminate returns. Reporting it as stopped beforehand is what let a
	// process that ignores SIGTERM look stopped while it was still running, and
	// a following start then silently did nothing.
	item.status = StatusStopping
	item.manuallyStopped = true // Mark as manually stopped to prevent auto-restart
	cmd := item.cmd
	pid := item.pid
	def := item.definition
	m.mu.Unlock()

	m.emitLifecycle(LifecycleEvent{
		Action:  ActionStop,
		ID:      id,
		PID:     pid,
		Command: commandLine(def),
		Reason:  "manual",
	})

	// pid > 0 means the child had already started, so cmd.Process is published
	// and safe to read here. When it is still 0 the loop has not finished
	// starting the child yet; the loop itself kills it (see run).
	var stopErr error
	if cmd != nil && pid > 0 {
		stopErr = terminate(cmd)
	}

	// Wait for the run loop to end. Without this a stop during the retry
	// cooldown would be undone by the loop, and a following Start (as done by
	// RestartProcess) could race with the loop it is replacing.
	if !m.waitLoopExit(id) && stopErr == nil {
		stopErr = errProcessStillRunning
	}

	// Settle the status on what is actually true: a loop that is gone leaves the
	// entry stopped, a loop that survived the stop is still running whatever it
	// is doing (retry cooldown included).
	m.mu.Lock()
	if current, ok := m.entries[id]; ok && current.status == StatusStopping {
		if current.loopActive && stopErr != nil {
			current.status = StatusRunning
		} else if !current.loopActive {
			current.status = StatusStopped
		}
	}
	m.mu.Unlock()

	return stopErr
}

// terminate stops a running command: it signals the process tree gracefully,
// force-kills whatever is still alive once the graceful timeout elapses, and
// returns only after the command is gone. A non-nil error means the process
// could not be confirmed dead, so the caller must not report it as stopped.
func terminate(cmd *exec.Cmd) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}

	_ = gracefulStop(cmd)
	if waitProcessGone(cmd, GracefulStopTimeout) {
		return nil
	}

	_ = killProcess(cmd)
	if waitProcessGone(cmd, forceKillTimeout) {
		return nil
	}
	return errProcessStillRunning
}

// waitProcessGone polls until the command is gone or the timeout elapses.
func waitProcessGone(cmd *exec.Cmd, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if !commandAlive(cmd) {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(stopPollInterval)
	}
}

// forceKillWhenAlive force-kills the command after d unless it is gone already.
// It is used by the run loop, which cannot poll for the child's death itself:
// that goroutine is the only reaper, so an exited child still looks alive to it
// until Wait returns. killProcess is a no-op on a child that Wait already
// collected.
func forceKillWhenAlive(cmd *exec.Cmd, d time.Duration) {
	time.Sleep(d)
	if commandAlive(cmd) {
		_ = killProcess(cmd)
	}
}

// waitLoopExit blocks until the entry's run loop has ended, or until the timeout
// elapses. It reports whether the loop ended. Callers use it after asking a
// process to stop so the loop cannot interfere with a following start.
func (m *Manager) waitLoopExit(id string) bool {
	deadline := time.Now().Add(loopExitTimeout)
	for {
		m.mu.RLock()
		item, ok := m.entries[id]
		active := ok && item.loopActive
		m.mu.RUnlock()
		if !active {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// finishLoop clears the run-loop bookkeeping of an entry. It runs exactly once
// per loop, on every return path, so a concurrent Start sees the entry as
// stopped only after the previous loop has really ended.
func (m *Manager) finishLoop(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	item, ok := m.entries[id]
	if !ok {
		return
	}
	item.loopActive = false
	item.cmd = nil
	item.pid = 0
	// A stopped entry must end up stopped on every return path, including stops
	// that arrived during the retry cooldown or a failed spawn, which never reach
	// the wait branch that also settles the status.
	if item.manuallyStopped {
		item.status = StatusStopped
	}
}

func (m *Manager) setStatus(id string, status Status) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if item, ok := m.entries[id]; ok {
		item.status = status
	}
}

func (m *Manager) run(ctx context.Context, id string) {
	// The loop guard is cleared once, on every return path, so Start can rely on
	// it to know whether a loop is still alive.
	defer m.finishLoop(id)

	for {
		m.mu.Lock()
		item, ok := m.entries[id]
		if !ok {
			m.mu.Unlock()
			return
		}

		// A stop requested while the loop was between attempts must end the loop
		// instead of spawning the process again.
		if item.manuallyStopped {
			item.status = StatusStopped
			m.mu.Unlock()
			return
		}

		// Clear previous error on restart
		item.lastError = ""
		reason := "start"
		if item.restarts > 0 {
			reason = "retry"
		}
		policy := item.definition.RestartPolicy
		command := commandLine(item.definition)

		cmd := exec.CommandContext(ctx, item.definition.Command, item.definition.Args...)
		cmd.Dir = item.definition.WorkingDir
		cmd.Env = append(cmd.Env, os.Environ()...)
		cmd.Env = append(cmd.Env, envFromMap(item.definition.Env)...)

		// Set up platform-specific process group for proper child process handling
		setupProcessGroup(cmd)

		// Capture stdout and stderr
		stdout, _ := cmd.StdoutPipe()
		stderr, _ := cmd.StderrPipe()

		item.cmd = cmd
		item.pid = 0
		item.status = StatusStarting
		logCb := m.logCallback
		m.mu.Unlock()

		err := cmd.Start()
		if err != nil {
			m.recordError(id, err)
			m.emitLifecycle(LifecycleEvent{
				Action: ActionSpawn, ID: id, Command: command, Reason: "failed: " + err.Error(),
			})
			if !m.shouldRestart(id) {
				return
			}
			if !m.waitForRetry(id) {
				return
			}
			continue
		}

		// Publish the child pid under the lock, which also makes cmd.Process safe
		// to read from Stop. A stop (or removal) that arrived while the child was
		// starting kills it here instead, and the wait path below reaps it, so a
		// stop can never be undone by a child it did not get to see.
		childPID := cmd.Process.Pid
		m.mu.Lock()
		current, ok := m.entries[id]
		stopped := !ok || current.manuallyStopped
		if !stopped {
			current.pid = childPID
			current.status = StatusRunning
		}
		m.mu.Unlock()

		if stopped {
			// The stop arrived while the child was starting, so this path owns the
			// kill. This goroutine is the child's only reaper, so it cannot poll for
			// its death (an exited child still looks alive until Wait returns): ask
			// it to exit, force-kill from a watchdog, and reap it below.
			_ = gracefulStop(cmd)
			go forceKillWhenAlive(cmd, GracefulStopTimeout)
		}

		m.emitLifecycle(LifecycleEvent{
			Action: ActionSpawn, ID: id, PID: childPID, Command: command, Reason: reason,
		})

		// Stream stdout
		if stdout != nil && logCb != nil {
			go m.streamOutput(id, "stdout", stdout, logCb)
		}

		// Stream stderr
		if stderr != nil && logCb != nil {
			go m.streamOutput(id, "stderr", stderr, logCb)
		}

		err = cmd.Wait()

		// Re-read the manual-stop flag after the wait: a stop (or removal) that
		// arrived while the process was exiting must end the loop. It is read
		// before the error is recorded, so a stop does not leave "signal: killed"
		// behind as a failure the user never caused.
		m.mu.Lock()
		current, ok = m.entries[id]
		stopped = !ok || current.manuallyStopped
		m.mu.Unlock()

		if err != nil && !stopped {
			m.recordError(id, err)
		}

		exitReason := "exit 0"
		if err != nil {
			exitReason = err.Error()
		}
		if stopped {
			exitReason = "stopped"
		}
		m.emitLifecycle(LifecycleEvent{
			Action: ActionExit, ID: id, PID: childPID, Command: command, Reason: exitReason,
		})

		if stopped {
			m.setStatus(id, StatusStopped)
			return
		}

		if !m.shouldRestart(id) {
			return
		}
		if policy == "" {
			policy = RestartOnFailure
		}
		m.emitLifecycle(LifecycleEvent{
			Action: ActionRestart, ID: id, PID: childPID, Command: command,
			Reason: "policy=" + string(policy),
		})
		if !m.waitForRetry(id) {
			return
		}
	}
}

func (m *Manager) streamOutput(id, stream string, reader io.Reader, callback LogCallback) {
	scanner := bufio.NewScanner(reader)
	for scanner.Scan() {
		// Console programs on Windows emit legacy-encoded bytes when their
		// output is piped, so decode to UTF-8 before the line is stored.
		line := platform.DecodeOutput(scanner.Bytes())
		if callback != nil {
			callback(id, stream, line)
		}
	}
}

func (m *Manager) shouldRestart(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()

	item, ok := m.entries[id]
	if !ok {
		return false
	}

	policy := item.definition.RestartPolicy
	if policy == "" {
		policy = RestartOnFailure
	}

	if policy == RestartNever {
		item.status = StatusStopped
		return false
	}

	if policy == RestartOnFailure && item.lastError == "" {
		item.status = StatusStopped
		return false
	}

	item.restarts++
	if item.definition.MaxRetries > 0 && item.restarts > item.definition.MaxRetries {
		item.status = StatusErrored
		return false
	}

	return true
}

// waitForRetry waits out the restart cooldown. It returns false when the entry
// disappeared or a stop was requested while waiting, so the caller ends the loop
// instead of spawning again.
func (m *Manager) waitForRetry(id string) bool {
	m.mu.Lock()
	item, ok := m.entries[id]
	if !ok {
		m.mu.Unlock()
		return false
	}
	if item.manuallyStopped {
		m.mu.Unlock()
		return false
	}
	// The entry is waiting to retry, not failed: report it as starting so the UI
	// offers "stop" instead of "start" while a child is imminent.
	item.status = StatusStarting
	m.mu.Unlock()

	deadline := time.Now().Add(retryCooldown)
	for {
		m.mu.RLock()
		current, ok := m.entries[id]
		stopped := !ok || current.manuallyStopped
		m.mu.RUnlock()
		if stopped {
			return false
		}
		if !time.Now().Before(deadline) {
			return true
		}
		time.Sleep(retryPollInterval)
	}
}

// commandLine renders a definition's command with its arguments for audit logs.
func commandLine(def Definition) string {
	if len(def.Args) == 0 {
		return def.Command
	}
	return def.Command + " " + strings.Join(def.Args, " ")
}

func (m *Manager) recordError(id string, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	item, ok := m.entries[id]
	if !ok {
		return
	}
	item.lastError = err.Error()
	item.status = StatusErrored
}

func envFromMap(extra Environment) []string {
	output := make([]string, 0, len(extra))
	for key, value := range extra {
		output = append(output, key+"="+value)
	}
	return output
}
