package main

import (
	"errors"
	"strings"
)

// execExitError simulates an *exec.ExitError so tests can exercise the
// process-exited path of waitForDSHReady without launching a real process.
type execExitError struct{}

func (e *execExitError) Error() string { return "exit status 1" }

func (e *execExitError) Unwrap() error { return errors.New("exit status 1") }

// stringsContains is a tiny helper so tests read cleanly.
func stringsContains(haystack, needle string) bool {
	return strings.Contains(haystack, needle)
}
