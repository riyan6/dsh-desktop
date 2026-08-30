package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// execExitError simulates an *exec.ExitError so tests can exercise the
// process-exited path of awaitDSHReady without launching a real process.
type execExitError struct{}

func (e *execExitError) Error() string { return "exit status 1" }

func (e *execExitError) Unwrap() error { return errors.New("exit status 1") }

// stringsContains is a tiny helper so tests read cleanly.
func stringsContains(haystack, needle string) bool {
	return strings.Contains(haystack, needle)
}

// fakeDSHExecutable creates a fake dsh executable in a temp dir and returns
// its path, suitable for DSH_PATH so findDSHExecutable succeeds regardless
// of what is installed on the machine running the tests.
func fakeDSHExecutable(t interface {
	Helper()
	TempDir() string
	Fatalf(format string, args ...any)
}) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "dsh.cmd")
	if err := os.WriteFile(path, []byte("@echo off\n"), 0o755); err != nil {
		t.Fatalf("failed to create fake dsh executable: %v", err)
	}
	return path
}

// newFakeDSHProcess builds a dshProcess with working channels but no real
// process, for tests that stub launchDSHWeb or drive awaitDSHReady /
// monitorDSHProcess directly.
func newFakeDSHProcess() *dshProcess {
	return &dshProcess{
		urlCh:    make(chan string, 1),
		exitCh:   make(chan error, 1),
		finished: make(chan struct{}),
	}
}
