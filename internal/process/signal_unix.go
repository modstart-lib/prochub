//go:build !windows

package process

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// setupProcessGroup sets up process group for Unix-like systems
// This allows us to kill the entire process tree
func setupProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setpgid: true,
	}
}

// processGroupID returns the process group to signal for a command's tree. Every
// child is started through setupProcessGroup, so it leads its own group and the
// id equals the child pid. The id is only returned while the child still holds
// that pid: once the child was waited for, the pid may belong to an unrelated
// process and signalling its group would hit the wrong tree.
func processGroupID(cmd *exec.Cmd) (int, bool) {
	if cmd == nil || cmd.Process == nil || cmd.Process.Pid <= 0 {
		return 0, false
	}
	if err := cmd.Process.Signal(syscall.Signal(0)); errors.Is(err, os.ErrProcessDone) {
		return 0, false
	}
	pgid, err := syscall.Getpgid(cmd.Process.Pid)
	if err != nil || pgid != cmd.Process.Pid {
		return 0, false
	}
	return pgid, true
}

// killProcess force-kills a process and its children on Unix-like systems.
// Callers only reach it once the graceful SIGTERM timed out, so it has to
// deliver SIGKILL. This used to send SIGTERM again and fall back to SIGKILL only
// when that call itself failed - which never happens for a live process, so a
// service that ignores SIGTERM survived every stop while the entry was already
// reported as stopped.
func killProcess(cmd *exec.Cmd) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	if pgid, ok := processGroupID(cmd); ok {
		if err := syscall.Kill(-pgid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
			return err
		}
		return nil
	}
	// Not a group leader (or already reaped): kill just the process. cmd.Process
	// reports ErrProcessDone instead of signalling a reused pid.
	if err := cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	return nil
}

// commandAlive reports whether the child, or a survivor of its process group, is
// still there. Stop polls it to confirm that a stop really happened, so a child
// that was already reaped must not be reported as alive.
func commandAlive(cmd *exec.Cmd) bool {
	if cmd == nil || cmd.Process == nil || cmd.Process.Pid <= 0 {
		return false
	}
	if err := cmd.Process.Signal(syscall.Signal(0)); errors.Is(err, os.ErrProcessDone) {
		return false
	}
	if pgid, ok := processGroupID(cmd); ok {
		err := syscall.Kill(-pgid, 0)
		return err == nil || errors.Is(err, syscall.EPERM)
	}
	return isProcessRunning(cmd.Process.Pid)
}

// gracefulStop asks a process tree to stop with SIGTERM. A process that ignores
// it keeps running; the caller force-kills it afterwards.
func gracefulStop(cmd *exec.Cmd) error {
	if cmd == nil || cmd.Process == nil || cmd.Process.Pid <= 0 {
		return nil
	}
	if pgid, ok := processGroupID(cmd); ok {
		if err := syscall.Kill(-pgid, syscall.SIGTERM); err != nil && !errors.Is(err, syscall.ESRCH) {
			return err
		}
		return nil
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil && !errors.Is(err, os.ErrProcessDone) && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	return nil
}

// isProcessRunning checks if a process is still running
func isProcessRunning(pid int) bool {
	process, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	// On Unix, FindProcess always succeeds, so we need to send signal 0
	err = process.Signal(syscall.Signal(0))
	return err == nil
}

// getExitCode returns the exit code of a finished process
func getExitCode(cmd *exec.Cmd) int {
	if cmd == nil || cmd.ProcessState == nil {
		return -1
	}
	return cmd.ProcessState.ExitCode()
}
