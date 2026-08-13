//go:build darwin

package main

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// configureDSHProcess prepares the exec.Cmd for launching dsh on macOS.
//
// dsh runs directly; we start it in its own process group so that on app
// exit we can signal only the tree we created.
func configureDSHProcess(cmd *exec.Cmd, executable string) {
	cmd.Args = []string{executable, "web"}
	// Start the child in a new process group (setsid). A positive
	// Setpgid value makes the child the group leader.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// terminateOwnedProcessTree sends SIGTERM to the process group, waits a
// short grace period, then escalates to SIGKILL. Only the PID that this
// app itself launched is touched.
func terminateOwnedProcessTree(pid int) error {
	if pid <= 0 {
		return fmt.Errorf("invalid pid %d", pid)
	}

	// Negative PID targets the process group (we set Setpgid: true).
	group := -pid
	_ = syscall.Kill(group, syscall.SIGTERM)

	// Wait for graceful shutdown.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if !processAlive(pid) {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}

	// Escalate.
	_ = syscall.Kill(group, syscall.SIGKILL)
	return nil
}

// processAlive reports whether a process with the given PID exists.
func processAlive(pid int) bool {
	process, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	// Signal 0 only checks for existence.
	err = process.Signal(syscall.Signal(0))
	return err == nil
}

// processExitCode extracts the exit code from a process wait status on
// macOS.
func processExitCode(err error) int {
	if err == nil {
		return 0
	}
	if exitErr, ok := err.(*exec.ExitError); ok {
		if ws, ok := exitErr.Sys().(syscall.WaitStatus); ok {
			return ws.ExitStatus()
		}
	}
	return -1
}
