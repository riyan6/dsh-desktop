//go:build windows

package main

import (
	"fmt"
	"log/slog"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

// findPortListenerPID returns the PID of the process listening on the given
// TCP port on this machine.
//
// netstat.exe is used instead of GetExtendedTcpTable because its state
// column is not localized, so the LISTENING filter works on every Windows
// locale. Only LISTENING rows are considered, which excludes unrelated
// outbound connections that happen to carry the port as their local port.
func findPortListenerPID(port int) (int, error) {
	cmd := exec.Command("netstat", "-ano", "-p", "tcp")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	out, err := cmd.Output()
	if err != nil {
		return 0, fmt.Errorf("无法查询端口 %d 的监听进程 (netstat): %w", port, err)
	}

	suffix := fmt.Sprintf(":%d", port)
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 5 || !strings.EqualFold(fields[0], "TCP") {
			continue
		}
		if !strings.EqualFold(fields[3], "LISTENING") {
			continue
		}
		// Local address (fields[1]) is either host:port or [host]:port.
		local := fields[1]
		if !strings.HasSuffix(local, suffix) {
			continue
		}
		pid, err := strconv.Atoi(fields[len(fields)-1])
		if err != nil || pid <= 0 {
			continue
		}
		return pid, nil
	}
	return 0, fmt.Errorf("没有找到监听端口 %d 的进程", port)
}

// terminateForeignProcess terminates a process this app did not launch,
// including its children (the dsh launcher may have spawned them).
func terminateForeignProcess(pid int) error {
	if pid <= 0 {
		return fmt.Errorf("invalid pid %d", pid)
	}
	// taskkill /T /F guarantees a tree kill; CREATE_NO_WINDOW prevents a
	// console flash while taskkill runs.
	cmd := exec.Command("taskkill", "/PID", strconv.Itoa(pid), "/T", "/F")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	out, err := cmd.CombinedOutput()
	if err != nil {
		slog.Debug("taskkill result", "output", strings.TrimSpace(string(out)), "error", err)
		return fmt.Errorf("taskkill 结束进程 %d 失败: %w", pid, err)
	}
	return nil
}
