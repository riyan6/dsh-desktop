//go:build darwin

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// darwinCommonPaths are the well-known locations where dsh is likely to be
// installed on macOS. A GUI .app launched from Finder does not inherit the
// shell PATH, so we probe these explicitly.
var darwinCommonPaths = []string{
	"/opt/homebrew/bin/dsh", // Apple Silicon Homebrew
	"/usr/local/bin/dsh",    // Intel Homebrew / manual installs
	"/usr/bin/dsh",
	"/usr/local/opt/dsh/bin/dsh",
}

// findDSHExecutablePlatform looks for dsh on macOS.
func findDSHExecutablePlatform() (string, error) {
	// 1. Common system/Homebrew install locations.
	for _, p := range darwinCommonPaths {
		if isRegularFile(p) {
			return p, nil
		}
	}

	// 2. User home directories (standard local bin, NVM, fnm, Volta, pnpm, etc.).
	if home, err := os.UserHomeDir(); err == nil {
		// Standard user bin paths
		local := []string{
			filepath.Join(home, ".local", "bin", "dsh"),
			filepath.Join(home, "bin", "dsh"),
			filepath.Join(home, ".cargo", "bin", "dsh"),
			filepath.Join(home, ".bun", "bin", "dsh"),
			filepath.Join(home, ".volta", "bin", "dsh"),
			filepath.Join(home, ".fnm", "current", "bin", "dsh"),
			filepath.Join(home, ".asdf", "shims", "dsh"),
			filepath.Join(home, "Library", "pnpm", "dsh"),
			filepath.Join(home, ".pnpm-global", "bin", "dsh"),
			filepath.Join(home, ".yarn", "bin", "dsh"),
		}
		for _, p := range local {
			if isRegularFile(p) {
				return p, nil
			}
		}

		// NVM versions: ~/.nvm/versions/node/*/bin/dsh
		if matches, err := filepath.Glob(filepath.Join(home, ".nvm", "versions", "node", "*", "bin", "dsh")); err == nil && len(matches) > 0 {
			// Sort descending so newer node versions are tried first
			sort.Sort(sort.Reverse(sort.StringSlice(matches)))
			for _, match := range matches {
				if isRegularFile(match) {
					return match, nil
				}
			}
		}

		// ASDF nodejs versions: ~/.asdf/installs/nodejs/*/bin/dsh
		if matches, err := filepath.Glob(filepath.Join(home, ".asdf", "installs", "nodejs", "*", "bin", "dsh")); err == nil && len(matches) > 0 {
			sort.Sort(sort.Reverse(sort.StringSlice(matches)))
			for _, match := range matches {
				if isRegularFile(match) {
					return match, nil
				}
			}
		}
	}

	// 3. Safe, fixed shell query with login shell (-l) to load user rc/profile scripts.
	if path := lookupDSHViaShell(); path != "" && isRegularFile(path) {
		return path, nil
	}

	return "", errDSHNotFound
}

// lookupDSHViaShell runs a fixed command to locate dsh using user login shell.
// A login shell loads user profiles (.zprofile, .zshrc, .bash_profile) where
// nvm/volta/homebrew PATH modifications reside. The command string is constant
// and never contains user input. Failure is not fatal.
func lookupDSHViaShell() string {
	shell := strings.TrimSpace(os.Getenv("SHELL"))
	if shell == "" || !isRegularFile(shell) {
		if isRegularFile("/bin/zsh") {
			shell = "/bin/zsh"
		} else if isRegularFile("/bin/bash") {
			shell = "/bin/bash"
		} else {
			shell = "/bin/sh"
		}
	}

	// Try login shell first: -l ensures profile/rc is evaluated
	cmd := exec.Command(shell, "-l", "-c", "command -v dsh || which dsh")
	out, err := cmd.Output()
	if err == nil {
		path := strings.TrimSpace(string(out))
		if path != "" && isRegularFile(path) {
			return path
		}
	}

	// Fallback to standard -c
	cmd = exec.Command(shell, "-c", "command -v dsh || which dsh")
	out, err = cmd.Output()
	if err == nil {
		path := strings.TrimSpace(string(out))
		if path != "" && isRegularFile(path) {
			return path
		}
	}
	return ""
}
