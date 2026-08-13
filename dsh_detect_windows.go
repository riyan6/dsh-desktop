//go:build windows

package main

import (
	"os/exec"
)

// findDSHExecutablePlatform looks for dsh variants on Windows.
//
// exec.LookPath("dsh") already consults PATHEXT (.EXE;.BAT;.CMD;...) so a
// bare lookup normally finds dsh.cmd/dsh.bat shims. We still try the common
// variants explicitly to be robust against unusual PATHEXT settings.
func findDSHExecutablePlatform() (string, error) {
	variants := []string{"dsh.exe", "dsh.cmd", "dsh.bat"}
	for _, v := range variants {
		if path, err := exec.LookPath(v); err == nil && isRegularFile(path) {
			return path, nil
		}
	}
	return "", errDSHNotFound
}
