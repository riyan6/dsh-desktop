//go:build darwin

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// darwinCommonPaths are the well-known locations where dsh is likely to be
// installed on macOS. A GUI .app launched from Finder does not inherit the
// shell PATH, so we probe these explicitly.
var darwinCommonPaths = []string{
	"/opt/homebrew/bin/dsh", // Apple Silicon Homebrew
	"/usr/local/bin/dsh",    // Intel Homebrew / manual installs
	"/usr/bin/dsh",
}

// findDSHExecutablePlatform looks for dsh on macOS.
func findDSHExecutablePlatform() (string, error) {
	// 1. Common install locations.
	for _, p := range darwinCommonPaths {
		if isRegularFile(p) {
			return p, nil
		}
	}

	// 2. User-local binary directories.
	if home, err := os.UserHomeDir(); err == nil {
		local := []string{
			filepath.Join(home, ".local", "bin", "dsh"),
			filepath.Join(home, "bin", "dsh"),
		}
		for _, p := range local {
			if isRegularFile(p) {
				return p, nil
			}
		}
	}

	// 3. Safe, fixed shell query. No user input is interpolated.
	if path := lookupDSHViaShell(); path != "" && isRegularFile(path) {
		return path, nil
	}

	return "", errDSHNotFound
}

// lookupDSHViaShell runs a fixed command to locate dsh. The command string
// is constant and never contains user input. Failure is not fatal.
func lookupDSHViaShell() string {
	out, err := exec.Command("/bin/sh", "-c", "command -v dsh").Output()
	if err != nil {
		return ""
	}
	path := strings.TrimSpace(string(out))
	if path == "" {
		return ""
	}
	return path
}
