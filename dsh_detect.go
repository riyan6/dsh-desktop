package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// dshEnvPath is the environment variable a user can set to point the app
// at a specific dsh executable.
const dshEnvPath = "DSH_PATH"

// findDSHExecutable locates the dsh executable.
//
// Strategy:
//  1. If the DSH_PATH environment variable is set, verify it points at a
//     real file and use it.
//  2. Try exec.LookPath with the bare name plus platform specific variants
//     (see findDSHExecutablePlatform for the per-OS extras).
//  3. On macOS, additionally probe the common Homebrew/manual install
//     locations because a GUI .app launched from Finder does not inherit
//     the shell PATH.
//
// The returned path is verified to exist and not be a directory.
func findDSHExecutable() (string, error) {
	// 1. Explicit user override via DSH_PATH.
	if env := strings.TrimSpace(os.Getenv(dshEnvPath)); env != "" {
		if info, err := os.Stat(env); err == nil && !info.IsDir() {
			return env, nil
		}
		return "", fmt.Errorf("%s is set to %q but it is not a valid executable file", dshEnvPath, env)
	}

	// 2. PATH lookup.
	if path, err := exec.LookPath("dsh"); err == nil && isRegularFile(path) {
		return path, nil
	}
	if path, err := findDSHExecutablePlatform(); err == nil {
		return path, nil
	}

	return "", fmt.Errorf("dsh executable not found (set %s to its absolute path if it is not on PATH)", dshEnvPath)
}

// isRegularFile reports whether path exists and is not a directory.
func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// executableVariants returns the file name variants to try for "dsh" on
// this platform, e.g. dsh.exe / dsh.cmd / dsh.bat on Windows.
func executableVariants() []string {
	return []string{"dsh"}
}

// resolveCommandLine turns a found executable path into a command-line that
// can be passed to exec.Command. For .cmd/.bat wrappers this may need the
// platform specific handling implemented in the platform files.
func resolveCommandLine(path string) (name string, args []string) {
	return path, nil
}

// findInDir looks for any executable variant of "dsh" in dir.
func findInDir(dir string) (string, error) {
	if dir == "" {
		return "", fmt.Errorf("empty directory")
	}
	variants := executableVariants()
	for _, v := range variants {
		candidate := filepath.Join(dir, v)
		if isRegularFile(candidate) {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("no dsh variant found in %s", dir)
}
