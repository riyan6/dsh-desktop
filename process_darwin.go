//go:build darwin

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// configureDSHProcess prepares the exec.Cmd for launching dsh on macOS.
//
// dsh runs directly; we start it in its own process group so that on app
// exit we can signal only the tree we created.
// In addition, we inject a rich PATH containing the executable's directory
// (e.g. nvm node directory) and all standard bin paths, ensuring shebangs like
// #!/usr/bin/env node resolve cleanly when launched from Finder.
func configureDSHProcess(cmd *exec.Cmd, executable string, args []string) {
	cmd.Args = append([]string{executable}, args...)
	// Start the child in a new process group (setsid). A positive
	// Setpgid value makes the child the group leader.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	// Construct comprehensive PATH for child process
	exeDir := filepath.Dir(executable)
	currentPath := os.Getenv("PATH")

	paths := []string{exeDir}
	if home, err := os.UserHomeDir(); err == nil {
		paths = append(paths,
			filepath.Join(home, ".local", "bin"),
			filepath.Join(home, "bin"),
			filepath.Join(home, ".cargo", "bin"),
			filepath.Join(home, ".bun", "bin"),
			filepath.Join(home, ".volta", "bin"),
			filepath.Join(home, ".fnm", "current", "bin"),
			filepath.Join(home, ".asdf", "shims"),
			filepath.Join(home, "Library", "pnpm"),
			filepath.Join(home, ".pnpm-global", "bin"),
			filepath.Join(home, ".yarn", "bin"),
		)
	}
	paths = append(paths,
		"/opt/homebrew/bin",
		"/opt/homebrew/sbin",
		"/usr/local/bin",
		"/usr/bin",
		"/bin",
		"/usr/sbin",
		"/sbin",
	)
	if currentPath != "" {
		paths = append(paths, currentPath)
	}

	seen := make(map[string]bool)
	var cleanPaths []string
	for _, p := range paths {
		if p != "" && !seen[p] {
			seen[p] = true
			cleanPaths = append(cleanPaths, p)
		}
	}
	newPath := strings.Join(cleanPaths, ":")

	env := os.Environ()
	pathSet := false
	for i, e := range env {
		if strings.HasPrefix(e, "PATH=") {
			env[i] = "PATH=" + newPath
			pathSet = true
			break
		}
	}
	if !pathSet {
		env = append(env, "PATH="+newPath)
	}
	cmd.Env = env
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

// terminateProcessDirect forcibly terminates a single process by PID on macOS.
func terminateProcessDirect(pid int) error {
	if pid <= 0 {
		return fmt.Errorf("invalid pid %d", pid)
	}
	return syscall.Kill(pid, syscall.SIGKILL)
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

// postStartDSHProcess is a no-op on macOS as process group (setpgid) is used.
func postStartDSHProcess(cmd *exec.Cmd) error {
	return nil
}
