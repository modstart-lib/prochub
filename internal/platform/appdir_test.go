package platform

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// setupEnv points HOME/USERPROFILE at base and clears the PROCHUB_DATA_ROOT
// override so each test starts from a clean environment.
func setupEnv(t *testing.T, base string) {
	t.Helper()
	t.Setenv("HOME", base)
	t.Setenv("USERPROFILE", base)
	t.Setenv("PROCHUB_DATA_ROOT", "")
}

// writeTestClientConfig writes a client.json at path (creating its directory).
func writeTestClientConfig(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir for client.json failed: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write client.json failed: %v", err)
	}
}

func TestDataDir(t *testing.T) {
	base := t.TempDir()
	setupEnv(t, base)

	dir, err := DataDir()
	if err != nil {
		t.Fatalf("DataDir() failed: %v", err)
	}
	if want := filepath.Join(base, appDirName, dataDirName); dir != want {
		t.Errorf("DataDir() = %q, want %q", dir, want)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("data dir was not created: %v", err)
	}
	if !info.IsDir() {
		t.Error("data dir is not a directory")
	}
}

func TestMustDataDir(t *testing.T) {
	base := t.TempDir()
	setupEnv(t, base)

	dir := MustDataDir()
	if want := filepath.Join(base, appDirName, dataDirName); dir != want {
		t.Errorf("MustDataDir() = %q, want %q", dir, want)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Errorf("data dir was not created: %v", err)
	}
}

func TestDataDirEnvOverride(t *testing.T) {
	base := t.TempDir()
	setupEnv(t, base)
	envRoot := filepath.Join(base, "custom-data")
	t.Setenv("PROCHUB_DATA_ROOT", envRoot)

	dir, err := DataDir()
	if err != nil {
		t.Fatalf("DataDir() failed: %v", err)
	}
	if dir != envRoot {
		t.Errorf("DataDir() = %q, want %q", dir, envRoot)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("override data dir was not created: %v", err)
	}
	if !info.IsDir() {
		t.Error("override data dir is not a directory")
	}
}

func TestDataDirEnvTilde(t *testing.T) {
	base := t.TempDir()
	setupEnv(t, base)
	t.Setenv("PROCHUB_DATA_ROOT", "~/custom-data")

	dir, err := DataDir()
	if err != nil {
		t.Fatalf("DataDir() failed: %v", err)
	}
	if want := filepath.Join(base, "custom-data"); dir != want {
		t.Errorf("DataDir() = %q, want %q", dir, want)
	}
}

func TestDataDirEnvBlankFallsBack(t *testing.T) {
	base := t.TempDir()
	setupEnv(t, base)
	t.Setenv("PROCHUB_DATA_ROOT", "   ")

	dir, err := DataDir()
	if err != nil {
		t.Fatalf("DataDir() failed: %v", err)
	}
	if want := filepath.Join(base, appDirName, dataDirName); dir != want {
		t.Errorf("DataDir() = %q, want %q", dir, want)
	}
}

func TestDataDirClientConfig(t *testing.T) {
	base := t.TempDir()
	setupEnv(t, base)
	writeTestClientConfig(t, filepath.Join(base, appDirName, clientConfigName), `{"dataRoot": "~/custom-client-data"}`)

	dir, err := DataDir()
	if err != nil {
		t.Fatalf("DataDir() failed: %v", err)
	}
	if want := filepath.Join(base, "custom-client-data"); dir != want {
		t.Errorf("DataDir() = %q, want %q", dir, want)
	}
}

func TestDataDirClientConfigMissing(t *testing.T) {
	base := t.TempDir()
	setupEnv(t, base)

	dir, err := DataDir()
	if err != nil {
		t.Fatalf("DataDir() failed: %v", err)
	}
	if want := filepath.Join(base, appDirName, dataDirName); dir != want {
		t.Errorf("DataDir() = %q, want %q", dir, want)
	}
	path := filepath.Join(base, appDirName, clientConfigName)
	if _, err := os.Stat(path); err != nil {
		t.Errorf("client.json was not created: %v", err)
	}
}

func TestDataDirClientConfigBlankFallsBack(t *testing.T) {
	base := t.TempDir()
	setupEnv(t, base)
	writeTestClientConfig(t, filepath.Join(base, appDirName, clientConfigName), `{"dataRoot": "   "}`)

	dir, err := DataDir()
	if err != nil {
		t.Fatalf("DataDir() failed: %v", err)
	}
	if want := filepath.Join(base, appDirName, dataDirName); dir != want {
		t.Errorf("DataDir() = %q, want %q", dir, want)
	}
}

func TestDataDirEnvOverridesClientConfig(t *testing.T) {
	base := t.TempDir()
	setupEnv(t, base)
	writeTestClientConfig(t, filepath.Join(base, appDirName, clientConfigName), `{"dataRoot": "~/client-data"}`)
	t.Setenv("PROCHUB_DATA_ROOT", "~/env-data")

	dir, err := DataDir()
	if err != nil {
		t.Fatalf("DataDir() failed: %v", err)
	}
	if want := filepath.Join(base, "env-data"); dir != want {
		t.Errorf("DataDir() = %q, want %q", dir, want)
	}
}

func TestIsDefaultDataDir(t *testing.T) {
	base := t.TempDir()
	setupEnv(t, base)

	if !IsDefaultDataDir() {
		t.Error("IsDefaultDataDir() = false, want true for the built-in location")
	}
}

func TestIsDefaultDataDirEnvOverride(t *testing.T) {
	base := t.TempDir()
	setupEnv(t, base)
	t.Setenv("PROCHUB_DATA_ROOT", filepath.Join(base, "custom-data"))

	if IsDefaultDataDir() {
		t.Error("IsDefaultDataDir() = true, want false for an env override")
	}
}

func TestIsDefaultDataDirClientConfigOverride(t *testing.T) {
	base := t.TempDir()
	setupEnv(t, base)
	writeTestClientConfig(t, filepath.Join(base, appDirName, clientConfigName), `{"dataRoot": "~/custom-client-data"}`)

	if IsDefaultDataDir() {
		t.Error("IsDefaultDataDir() = true, want false for a client.json override")
	}
}

func TestIsDefaultDataDirEnvEqualsDefault(t *testing.T) {
	base := t.TempDir()
	setupEnv(t, base)
	t.Setenv("PROCHUB_DATA_ROOT", filepath.Join(base, appDirName, dataDirName))

	if !IsDefaultDataDir() {
		t.Error("IsDefaultDataDir() = false, want true when the override points at the default path")
	}
}

// resetDataDirNotice clears the notice recorded by an earlier test in the same
// process, so each case starts from a known state.
func resetDataDirNotice() {
	noticeMu.Lock()
	lastDataDirNotice = ""
	noticeMu.Unlock()
}

// A broken client.json must not silently send the user to another data
// directory: the original is preserved next to it and the reason is reported.
func TestDataDirPreservesCorruptClientConfig(t *testing.T) {
	base := t.TempDir()
	setupEnv(t, base)
	resetDataDirNotice()

	path := filepath.Join(base, appDirName, clientConfigName)
	corrupt := `{"dataRoot": "~/custom-client-data"`
	writeTestClientConfig(t, path, corrupt)

	dir, err := DataDir()
	if err != nil {
		t.Fatalf("DataDir() failed: %v", err)
	}
	if want := filepath.Join(base, appDirName, dataDirName); dir != want {
		t.Errorf("DataDir() = %q, want the default %q", dir, want)
	}
	if DataDirNotice() == "" {
		t.Error("DataDirNotice() is empty, want the parse failure to be reported")
	}

	matches, err := filepath.Glob(path + ".corrupt-*")
	if err != nil {
		t.Fatalf("Glob() failed: %v", err)
	}
	if len(matches) != 1 {
		t.Fatalf("found %d preserved files, want exactly 1: %v", len(matches), matches)
	}
	preserved, err := os.ReadFile(matches[0])
	if err != nil {
		t.Fatalf("read preserved file failed: %v", err)
	}
	if string(preserved) != corrupt {
		t.Errorf("preserved content = %q, want the original bytes", preserved)
	}

	// The next start must not keep hitting the broken file.
	if DataDirNotice() == "" {
		t.Error("notice disappeared after the file was preserved")
	}
}

// A client.json that exists but cannot be read is reported too. Leaving it in
// place is correct: only unparsable content is preserved under a new name.
func TestDataDirReportsUnreadableClientConfig(t *testing.T) {
	base := t.TempDir()
	setupEnv(t, base)
	resetDataDirNotice()

	path := filepath.Join(base, appDirName, clientConfigName)
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatalf("create blocking directory failed: %v", err)
	}

	dir, err := DataDir()
	if err != nil {
		t.Fatalf("DataDir() failed: %v", err)
	}
	if want := filepath.Join(base, appDirName, dataDirName); dir != want {
		t.Errorf("DataDir() = %q, want the default %q", dir, want)
	}
	if DataDirNotice() == "" {
		t.Error("DataDirNotice() is empty, want the read failure to be reported")
	}
	if matches, _ := filepath.Glob(path + ".corrupt-*"); len(matches) != 0 {
		t.Errorf("unreadable file was preserved as %v, want it left in place", matches)
	}
}

// A healthy client.json leaves no notice behind for the start-up log.
func TestDataDirNoticeEmptyForHealthyConfig(t *testing.T) {
	base := t.TempDir()
	setupEnv(t, base)
	resetDataDirNotice()
	writeTestClientConfig(t, filepath.Join(base, appDirName, clientConfigName), `{"dataRoot": "~/custom-client-data"}`)

	if _, err := DataDir(); err != nil {
		t.Fatalf("DataDir() failed: %v", err)
	}
	if notice := DataDirNotice(); notice != "" {
		t.Errorf("DataDirNotice() = %q, want an empty notice", notice)
	}
}

func TestWriteClientConfigIsAtomic(t *testing.T) {
	base := t.TempDir()
	path := filepath.Join(base, clientConfigName)

	if err := writeClientConfig(path, clientConfig{DataRoot: "/tmp/example"}); err != nil {
		t.Fatalf("writeClientConfig() failed: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read client.json failed: %v", err)
	}
	if !strings.Contains(string(data), "/tmp/example") {
		t.Errorf("client.json = %q, want the data root to be stored", data)
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Errorf("temporary file left behind, err = %v", err)
	}
}
