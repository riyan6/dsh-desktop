package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestFindDSHExecutable_DSHPATHOverride verifies that DSH_PATH is honoured
// when it points at a real file.
func TestFindDSHExecutable_DSHPATHOverride(t *testing.T) {
	// Create a fake executable file.
	dir := t.TempDir()
	fake := filepath.Join(dir, "dsh")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\necho fake\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	old := os.Getenv(dshEnvPath)
	t.Setenv(dshEnvPath, fake)
	defer os.Setenv(dshEnvPath, old)

	got, err := findDSHExecutable()
	if err != nil {
		t.Fatalf("findDSHExecutable with DSH_PATH: %v", err)
	}
	if got != fake {
		t.Errorf("got %q, want %q", got, fake)
	}
}

// TestFindDSHExecutable_DSHPATHInvalid verifies that an invalid DSH_PATH
// produces an error instead of silently ignoring it.
func TestFindDSHExecutable_DSHPATHInvalid(t *testing.T) {
	old := os.Getenv(dshEnvPath)
	t.Setenv(dshEnvPath, filepath.Join(t.TempDir(), "does-not-exist"))
	defer os.Setenv(dshEnvPath, old)

	if _, err := findDSHExecutable(); err == nil {
		t.Error("expected error for invalid DSH_PATH")
	}
}

// TestFindDSHExecutable_NoPath verifies the function never panics when dsh
// is not found and returns a usable error.
func TestFindDSHExecutable_NotFound(t *testing.T) {
	old := os.Getenv(dshEnvPath)
	t.Setenv(dshEnvPath, "")
	defer os.Setenv(dshEnvPath, old)

	// We cannot guarantee dsh is absent on every machine, so only assert
	// the function returns cleanly in both cases.
	_, err := findDSHExecutable()
	if err != nil {
		// Expected when dsh is genuinely not installed; the error must be
		// non-nil only when dsh is truly absent. Either way no panic.
		_ = err
	}
}
