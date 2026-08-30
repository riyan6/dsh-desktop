//go:build windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigureDSHProcess_CmdWrapper(t *testing.T) {
	cmd := exec.Command("dummy", "web")
	fakeScript := filepath.Join(t.TempDir(), "dsh.cmd")
	if err := os.WriteFile(fakeScript, []byte("@echo off\n"), 0755); err != nil {
		t.Fatalf("failed to create fake script: %v", err)
	}

	configureDSHProcess(cmd, fakeScript, []string{"web", "--port", "3000"})

	if !filepath.IsAbs(cmd.Path) && !strings.HasSuffix(strings.ToLower(cmd.Path), ".exe") {
		t.Fatalf("expected cmd.Path to be an absolute path to cmd.exe, got: %s", cmd.Path)
	}
	want := []string{cmd.Args[0], "/c", fakeScript, "web", "--port", "3000"}
	if len(cmd.Args) != len(want) {
		t.Fatalf("unexpected cmd.Args: %v", cmd.Args)
	}
	for i := range want {
		if cmd.Args[i] != want[i] {
			t.Fatalf("cmd.Args = %v, want %v", cmd.Args, want)
		}
	}
}

func TestConfigureDSHProcess_Exe(t *testing.T) {
	cmd := exec.Command("dummy", "web")
	fakeExe := filepath.Join(t.TempDir(), "dsh.exe")
	if err := os.WriteFile(fakeExe, []byte(""), 0755); err != nil {
		t.Fatalf("failed to create fake exe: %v", err)
	}

	configureDSHProcess(cmd, fakeExe, []string{"web"})

	if len(cmd.Args) != 2 || cmd.Args[0] != fakeExe || cmd.Args[1] != "web" {
		t.Fatalf("unexpected cmd.Args for exe: %v", cmd.Args)
	}
}
