//go:build darwin

package main

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// findPortListenerPID returns the PID of the process listening on the given
// TCP port on this machine, resolved with lsof.
func findPortListenerPID(port int) (int, error) {
	cmd := exec.Command("lsof", "-ti", fmt.Sprintf("tcp:%d", port), "-sTCP:LISTEN")
	out, err := cmd.Output()
	if err != nil {
		// lsof exits non-zero when nothing matches.
		return 0, fmt.Errorf("没有找到监听端口 %d 的进程 (lsof): %w", port, err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		pid, err := strconv.Atoi(strings.TrimSpace(line))
		if err != nil || pid <= 0 {
			continue
		}
		return pid, nil
	}
	return 0, fmt.Errorf("没有找到监听端口 %d 的进程", port)
}

// terminateForeignProcess terminates a process this app did not launch:
// SIGTERM first, then SIGKILL after a short grace period.
func terminateForeignProcess(pid int) error {
	if pid <= 0 {
		return fmt.Errorf("invalid pid %d", pid)
	}
	_ = syscall.Kill(pid, syscall.SIGTERM)

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if !processAlive(pid) {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return syscall.Kill(pid, syscall.SIGKILL)
}
