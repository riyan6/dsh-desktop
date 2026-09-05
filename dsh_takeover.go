package main

import (
	"fmt"
	"log/slog"
	"net/url"
	"time"
)

// takeoverWaitTimeout bounds how long terminatePortListener waits for the
// port to become free after the listener was terminated.
const takeoverWaitTimeout = 5 * time.Second

// takeOverPortListenerFn is the seam used by tests to replace
// terminatePortListener, so the takeover state machine can be exercised
// without touching real processes.
var takeOverPortListenerFn = terminatePortListener

// portFromURL extracts the numeric TCP port of a loopback URL.
func portFromURL(raw string) (int, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return 0, err
	}
	port := u.Port()
	if port == "" {
		return 0, fmt.Errorf("URL %q has no port", raw)
	}
	n, ok := parsePort(port)
	if !ok {
		return 0, fmt.Errorf("URL %q has invalid port %q", raw, port)
	}
	return n, nil
}

// terminatePortListener finds the process listening on the loopback port
// and terminates it, then waits until the port is free again so a relaunch
// cannot run into a port conflict.
//
// Callers must have verified that the endpoint answered 401 with dsh web's
// fixed auth message (probeResult.dshUnauthorized) — that is the strongest
// available proof that the listener really is dsh web before its process is
// terminated.
func terminatePortListener(port int) error {
	pid, err := findPortListenerPID(port)
	if err != nil {
		return err
	}
	slog.Info("terminating dsh web listener without a known launch token", "port", port, "pid", pid)
	if err := terminateForeignProcess(pid); err != nil {
		return fmt.Errorf("结束进程 %d 失败: %w", pid, err)
	}

	hostport := fmt.Sprintf("127.0.0.1:%d", port)
	deadline := time.Now().Add(takeoverWaitTimeout)
	for isPortInUse(hostport) {
		if time.Now().After(deadline) {
			return fmt.Errorf("端口 %d 在结束进程 %d 后仍被占用", port, pid)
		}
		time.Sleep(100 * time.Millisecond)
	}
	slog.Info("dsh web listener terminated; port is free", "port", port, "pid", pid)
	return nil
}
