//go:build windows

package main

import (
	"fmt"
	"os/exec"
	"strings"
	"syscall"
)

// configureDSHProcess prepares the exec.Cmd for launching dsh on Windows.
//
// Requirements:
//   - .exe binaries run directly.
//   - .cmd / .bat wrappers must be launched through cmd.exe so that
//     Windows batch shims (npm-style .cmd files) work correctly.
//   - No console window may appear, so the child process is created with
//     CREATE_NO_WINDOW.
func configureDSHProcess(cmd *exec.Cmd, executable string) {
	lower := strings.ToLower(executable)
	if strings.HasSuffix(lower, ".cmd") || strings.HasSuffix(lower, ".bat") {
		// cmd.exe /c dsh.cmd web
		cmd.Path = "cmd.exe"
		cmd.Args = []string{"cmd.exe", "/c", executable, "web"}
	} else {
		cmd.Args = []string{executable, "web"}
	}

	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP | 0x08000000, // CREATE_NO_WINDOW
	}
}

// terminateOwnedProcessTree kills the process tree rooted at the given PID
// on Windows. Only the saved PID (which the app itself launched) is used;
// never an image name.
func terminateOwnedProcessTree(pid int) error {
	if pid <= 0 {
		return fmt.Errorf("invalid pid %d", pid)
	}
	// taskkill /PID <pid> /T /F kills the process and its descendants.
	// CREATE_NO_WINDOW prevents a console flash while taskkill runs.
	cmd := exec.Command("taskkill", "/PID", fmt.Sprintf("%d", pid), "/T", "/F")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("taskkill failed: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// terminateProcessDirect forcibly terminates a single process by PID.
func terminateProcessDirect(pid int) error {
	handle, err := syscall.OpenProcess(syscall.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		return fmt.Errorf("OpenProcess failed: %w", err)
	}
	defer syscall.CloseHandle(handle)
	err = syscall.TerminateProcess(handle, 1)
	if err != nil {
		return fmt.Errorf("TerminateProcess failed: %w", err)
	}
	return nil
}

// processExitCode extracts the exit code from a process wait status on
// Windows. The wait status from cmd.Wait() carries the exit code directly.
func processExitCode(err error) int {
	if err == nil {
		return 0
	}
	if exitErr, ok := err.(*exec.ExitError); ok {
		if ws, ok := exitErr.Sys().(syscall.WaitStatus); ok {
			return int(ws.ExitCode)
		}
	}
	return -1
}
