package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// newTestSettingsStore builds a settings store backed by a temp file.
func newTestSettingsStore(t *testing.T) *SettingsStore {
	t.Helper()
	return newSettingsStoreAt(filepath.Join(t.TempDir(), "settings.json"))
}

func TestSettingsStore_RoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")

	store := newSettingsStoreAt(path)
	if _, err := store.Save(Settings{LaunchCommand: "dsh web --port 3000"}); err != nil {
		t.Fatalf("Save returned error: %v", err)
	}
	if got := store.Get().LaunchCommand; got != "dsh web --port 3000" {
		t.Errorf("in-memory LaunchCommand = %q", got)
	}

	// A fresh store must load what was persisted.
	reloaded := newSettingsStoreAt(path)
	if got := reloaded.Get().LaunchCommand; got != "dsh web --port 3000" {
		t.Errorf("persisted LaunchCommand = %q, want dsh web --port 3000", got)
	}
}

func TestSettingsStore_Defaults(t *testing.T) {
	store := newTestSettingsStore(t)
	if got := store.Get().LaunchCommand; got != defaultLaunchCommand {
		t.Errorf("default LaunchCommand = %q, want %q", got, defaultLaunchCommand)
	}
	if got := store.LaunchCommand(); got != defaultLaunchCommand {
		t.Errorf("LaunchCommand() = %q, want %q", got, defaultLaunchCommand)
	}

	// Saving an empty command normalizes to the default.
	saved, err := store.Save(Settings{LaunchCommand: "  "})
	if err != nil {
		t.Fatalf("Save(empty) returned error: %v", err)
	}
	if saved.LaunchCommand != defaultLaunchCommand {
		t.Errorf("saved empty command = %q, want default", saved.LaunchCommand)
	}
}

func TestSettingsStore_RejectsInvalidCommand(t *testing.T) {
	store := newTestSettingsStore(t)

	saved, err := store.Save(Settings{LaunchCommand: `dsh "unterminated`})
	if err == nil {
		t.Fatal("expected Save to reject an unterminated quote")
	}
	if saved.LaunchCommand != "" {
		t.Errorf("rejected Save returned %+v, want zero value", saved)
	}
	if got := store.Get().LaunchCommand; got != defaultLaunchCommand {
		t.Errorf("store changed after rejected Save: %q", got)
	}
	if _, err := os.Stat(store.path + ".tmp"); !os.IsNotExist(err) {
		t.Error("rejected Save left a temp file behind")
	}
}

func TestSettingsStore_CorruptFileFallsBackToDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatalf("failed to write corrupt settings file: %v", err)
	}

	store := newSettingsStoreAt(path)
	if got := store.Get().LaunchCommand; got != defaultLaunchCommand {
		t.Errorf("LaunchCommand after corrupt load = %q, want default", got)
	}
}

func TestSettingsStore_InvalidStoredCommandFallsBackToDefault(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	raw := `{"launchCommand": "dsh \"unterminated"}`
	if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
		t.Fatalf("failed to write settings file: %v", err)
	}

	store := newSettingsStoreAt(path)
	if got := store.Get().LaunchCommand; got != defaultLaunchCommand {
		t.Errorf("LaunchCommand = %q, want default", got)
	}
}

func TestSettingsService_BindingRoundTrip(t *testing.T) {
	store := newTestSettingsStore(t)
	svc := NewSettingsService(store)

	got, err := svc.SaveSettings(Settings{LaunchCommand: " dsh web --port 4545 "})
	if err != nil {
		t.Fatalf("SaveSettings returned error: %v", err)
	}
	if !strings.HasSuffix(got.LaunchCommand, "--port 4545") || strings.HasPrefix(got.LaunchCommand, " ") {
		t.Errorf("SaveSettings = %+v, want trimmed command", got)
	}
	if loaded := svc.GetSettings(); loaded.LaunchCommand != "dsh web --port 4545" {
		t.Errorf("GetSettings = %+v, want saved command", loaded)
	}
}
