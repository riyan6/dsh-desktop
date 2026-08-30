package main

import (
	"os/exec"
	"path/filepath"
	"runtime"
)

// SettingsService is the Wails service exposing application settings to
// the frontend. Only GetSettings / SaveSettings / OpenConfigFile are
// exposed as bindings; the store itself is shared with DSHService.
type SettingsService struct {
	store *SettingsStore
}

// NewSettingsService creates the settings service on top of a store.
func NewSettingsService(store *SettingsStore) *SettingsService {
	return &SettingsService{store: store}
}

// ServiceName lets Wails name this service in logs.
func (s *SettingsService) ServiceName() string { return "SettingsService" }

// GetSettings returns the current settings.
func (s *SettingsService) GetSettings() Settings {
	return s.store.Get()
}

// SaveSettings validates and persists the settings, returning the stored
// (normalized) values. An error indicates the settings were rejected and
// nothing was saved.
func (s *SettingsService) SaveSettings(settings Settings) (Settings, error) {
	return s.store.Save(settings)
}

// OpenConfigFile reveals the settings file in the system file manager
// (Explorer on Windows, Finder on macOS), creating it first if needed.
func (s *SettingsService) OpenConfigFile() error {
	path := s.store.Path()
	if path == "" {
		return errConfigUnavailable
	}
	if err := s.store.EnsurePersisted(); err != nil {
		return err
	}

	switch runtime.GOOS {
	case "windows":
		// explorer /select highlights the file; explorer returns a
		// non-zero exit code even on success, so it is ignored.
		_ = exec.Command("explorer", "/select,"+path).Start()
	case "darwin":
		return exec.Command("open", "-R", path).Run()
	default:
		return exec.Command("xdg-open", filepath.Dir(path)).Run()
	}
	return nil
}
