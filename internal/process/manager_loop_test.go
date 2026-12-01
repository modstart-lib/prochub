package process

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"prochub/internal/platform"
)

// TestMain lets the test binary double as the child process the manager spawns,
// so the run-loop guard can be exercised on every platform without depending on
// a shell or on OS-specific commands.
func TestMain(m *testing.M) {
	if mode := os.Getenv("PROCHUB_TEST_CHILD"); mode != "" {
		os.Exit(runTestChild(mode))
	}
	os.Exit(m.Run())
}

// runTestChild implements the child behaviours used by the tests:
//   - "fail":                exit non-zero immediately
//   - "run":                 record the pid and stay alive
//   - "ignore-term":         ignore SIGTERM, then stay alive (a service that
//     installs its own shutdown handling and hangs)
//   - "fail-until-flag":     fail until PROCHUB_TEST_CHILD_FLAG exists, then "run"
//   - "count-fail":          record the pid and exit non-zero
func runTestChild(mode string) int {
	switch mode {
	case "ignore-term":
		signal.Ignore(syscall.SIGTERM)
		recordPID()
		time.Sleep(30 * time.Second)
		return 0
	case "fail-until-flag":
		if _, err := os.Stat(os.Getenv("PROCHUB_TEST_CHILD_FLAG")); err != nil {
			return 1
		}
		fallthrough
	case "run":
		recordPID()
		time.Sleep(30 * time.Second)
		return 0
	case "count-fail":
		recordPID()
		return 1
	default:
		return 1
	}
}

// recordPID appends the child pid to $PROCHUB_TEST_CHILD_PIDFILE so a test can
// count how many children one entry actually spawned.
func recordPID() {
	path := os.Getenv("PROCHUB_TEST_CHILD_PIDFILE")
	if path == "" {
		return
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	_, _ = fmt.Fprintf(f, "%d\n", os.Getpid())
	_ = f.Close()
}

func testChildEnv(mode string, extra map[string]string) Environment {
	env := Environment{"PROCHUB_TEST_CHILD": mode}
	for k, v := range extra {
		env[k] = v
	}
	return env
}

func pidFileLines(t *testing.T, path string) []int {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatalf("read pid file: %v", err)
	}
	var pids []int
	for _, field := range strings.Fields(string(raw)) {
		if n, err := strconv.Atoi(field); err == nil {
			pids = append(pids, n)
		}
	}
	return pids
}

func waitFor(t *testing.T, timeout time.Duration, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", desc)
}

// TestStartDuringRetryCooldownKeepsSingleChild is the regression test for the
// duplicate-child bug: after a failed attempt the entry sits in its retry
// cooldown, and a Start() during that window used to launch a second run loop
// (and therefore a second child process) for the same entry.
func TestStartDuringRetryCooldownKeepsSingleChild(t *testing.T) {
	dir := t.TempDir()
	flag := filepath.Join(dir, "flag")
	pidFile := filepath.Join(dir, "pids")

	m := NewManager()
	m.Register(Definition{
		ID:      "proc-1",
		Name:    "demo",
		Command: os.Args[0],
		Env: testChildEnv("fail-until-flag", map[string]string{
			"PROCHUB_TEST_CHILD_FLAG":    flag,
			"PROCHUB_TEST_CHILD_PIDFILE": pidFile,
		}),
		RestartPolicy: RestartOnFailure,
	})

	if err := m.Start(context.Background(), "proc-1"); err != nil {
		t.Fatalf("Start: %v", err)
	}

	// First attempt fails; the loop enters its retry cooldown.
	waitFor(t, 5*time.Second, "the first failed attempt to be recorded", func() bool {
		snap, err := m.Get("proc-1")
		return err == nil && snap.Restarts >= 1
	})

	// A second Start during the cooldown must be a no-op, not a second loop.
	if err := m.Start(context.Background(), "proc-1"); err != nil {
		t.Fatalf("second Start: %v", err)
	}

	// Let the pending retry succeed and stay alive, then count the children.
	if err := os.WriteFile(flag, []byte("go"), 0o644); err != nil {
		t.Fatalf("write flag: %v", err)
	}
	time.Sleep(3 * time.Second)

	if pids := pidFileLines(t, pidFile); len(pids) != 1 {
		t.Fatalf("expected exactly 1 child process for one entry, got %d: %v", len(pids), pids)
	}

	_ = m.Stop("proc-1")
}

// TestStopDuringRetryCooldownEndsLoop guards the companion problem: a stop while
// the loop was waiting to retry used to be undone by the loop (which reset its
// manual-stop flag and spawned again).
func TestStopDuringRetryCooldownEndsLoop(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "pids")

	m := NewManager()
	m.Register(Definition{
		ID:      "proc-1",
		Name:    "demo",
		Command: os.Args[0],
		Env: testChildEnv("count-fail", map[string]string{
			"PROCHUB_TEST_CHILD_PIDFILE": pidFile,
		}),
		RestartPolicy: RestartOnFailure,
	})

	if err := m.Start(context.Background(), "proc-1"); err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitFor(t, 5*time.Second, "the first failed attempt", func() bool {
		snap, err := m.Get("proc-1")
		return err == nil && snap.Restarts >= 1
	})

	if err := m.Stop("proc-1"); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	before := len(pidFileLines(t, pidFile))

	time.Sleep(3 * time.Second)
	if after := len(pidFileLines(t, pidFile)); after != before {
		t.Fatalf("process respawned after Stop: %d -> %d attempts", before, after)
	}

	snap, err := m.Get("proc-1")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if snap.Status != StatusStopped {
		t.Fatalf("expected status stopped after Stop, got %s", snap.Status)
	}

	// The entry must be startable again once the previous loop has ended.
	if err := m.Start(context.Background(), "proc-1"); err != nil {
		t.Fatalf("Start after Stop: %v", err)
	}
	waitFor(t, 5*time.Second, "a new attempt after the restart", func() bool {
		return len(pidFileLines(t, pidFile)) > before
	})
	_ = m.Stop("proc-1")
}

// TestStopThenStartLeavesSingleChild covers the RestartProcess sequence
// (Stop immediately followed by Start): the first child must be gone before the
// next one starts, and the entry must never hold two living children.
func TestStopThenStartLeavesSingleChild(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "pids")

	m := NewManager()
	m.Register(Definition{
		ID:      "proc-1",
		Name:    "demo",
		Command: os.Args[0],
		Env: testChildEnv("run", map[string]string{
			"PROCHUB_TEST_CHILD_PIDFILE": pidFile,
		}),
		RestartPolicy: RestartAlways,
	})

	if err := m.Start(context.Background(), "proc-1"); err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitFor(t, 5*time.Second, "the first child", func() bool {
		return len(pidFileLines(t, pidFile)) == 1
	})
	first := pidFileLines(t, pidFile)[0]

	if err := m.Stop("proc-1"); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if platform.ProcessAlive(first) {
		t.Fatalf("child %d is still alive after Stop", first)
	}

	if err := m.Start(context.Background(), "proc-1"); err != nil {
		t.Fatalf("Start after Stop: %v", err)
	}
	waitFor(t, 5*time.Second, "the second child", func() bool {
		return len(pidFileLines(t, pidFile)) == 2
	})

	time.Sleep(500 * time.Millisecond)
	pids := pidFileLines(t, pidFile)
	if len(pids) != 2 {
		t.Fatalf("expected 2 total spawns, got %d: %v", len(pids), pids)
	}
	if !platform.ProcessAlive(pids[1]) {
		t.Fatalf("second child %d should be alive", pids[1])
	}

	_ = m.Stop("proc-1")
}

// TestStopKillsSigtermIgnoringChild is the regression test for the stop path's
// core promise: a service that ignores SIGTERM must still be gone when Stop
// returns. It used to survive, because the force kill was only sent when the
// second SIGTERM call itself failed, and the entry was reported as stopped while
// its child kept running, so the next Start returned nil without spawning.
func TestStopKillsSigtermIgnoringChild(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "pids")

	m := NewManager()
	m.Register(Definition{
		ID:      "proc-1",
		Name:    "demo",
		Command: os.Args[0],
		Env: testChildEnv("ignore-term", map[string]string{
			"PROCHUB_TEST_CHILD_PIDFILE": pidFile,
		}),
		RestartPolicy: RestartAlways,
	})

	if err := m.Start(context.Background(), "proc-1"); err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitFor(t, 5*time.Second, "the first child", func() bool {
		return len(pidFileLines(t, pidFile)) == 1
	})
	first := pidFileLines(t, pidFile)[0]

	if err := m.Stop("proc-1"); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if platform.ProcessAlive(first) {
		t.Fatalf("child %d is still alive after Stop", first)
	}

	snap, err := m.Get("proc-1")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if snap.Status != StatusStopped {
		t.Fatalf("expected status stopped after Stop, got %s", snap.Status)
	}
	if snap.PID != 0 {
		t.Fatalf("expected pid cleared after Stop, got %d", snap.PID)
	}

	// The old loop is gone, so this must really spawn instead of returning nil
	// while the previous child is still the one running.
	if err := m.Start(context.Background(), "proc-1"); err != nil {
		t.Fatalf("Start after Stop: %v", err)
	}
	waitFor(t, 5*time.Second, "a new child after Stop", func() bool {
		return len(pidFileLines(t, pidFile)) == 2
	})
	pids := pidFileLines(t, pidFile)
	if !platform.ProcessAlive(pids[1]) {
		t.Fatalf("second child %d should be alive", pids[1])
	}

	_ = m.Stop("proc-1")
}

// TestStopOnStoppedEntryKeepsStatusStopped guards the new intermediate status: a
// stop for an entry without a run loop must not leave it stuck in stopping.
func TestStopOnStoppedEntryKeepsStatusStopped(t *testing.T) {
	m := NewManager()
	m.Register(Definition{ID: "proc-1", Name: "demo", Command: os.Args[0]})

	if err := m.Stop("proc-1"); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	snap, err := m.Get("proc-1")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if snap.Status != StatusStopped {
		t.Fatalf("expected status stopped, got %s", snap.Status)
	}
}

// TestStartWhileStoppingReportsError pins the contract that a start during an
// unfinished stop says so instead of returning a nil that reads as "started".
func TestStartWhileStoppingReportsError(t *testing.T) {
	m := NewManager()
	m.Register(Definition{ID: "proc-1", Name: "demo", Command: os.Args[0]})

	m.mu.Lock()
	m.entries["proc-1"].loopActive = true
	m.entries["proc-1"].status = StatusStopping
	m.mu.Unlock()

	if err := m.Start(context.Background(), "proc-1"); !errors.Is(err, ErrStillStopping) {
		t.Fatalf("expected ErrStillStopping, got %v", err)
	}
}

// TestForceKillWhenAliveKillsIgnoringChild covers the watchdog used when a stop
// arrives while the run loop is still spawning: that goroutine is the only
// reaper, so it must not poll, and the child has to die anyway.
func TestForceKillWhenAliveKillsIgnoringChild(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "pids")

	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(),
		"PROCHUB_TEST_CHILD=ignore-term",
		"PROCHUB_TEST_CHILD_PIDFILE="+pidFile,
	)
	setupProcessGroup(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatalf("start child: %v", err)
	}
	pid := cmd.Process.Pid

	start := time.Now()
	go forceKillWhenAlive(cmd, 200*time.Millisecond)
	if err := cmd.Wait(); err == nil {
		t.Fatalf("expected the child to be killed")
	}
	if elapsed := time.Since(start); elapsed > GracefulStopTimeout {
		t.Fatalf("watchdog took %v, expected the force kill within the graceful timeout", elapsed)
	}
	if platform.ProcessAlive(pid) {
		t.Fatalf("child %d is still alive after the watchdog", pid)
	}
}
