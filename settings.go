package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// defaultLaunchCommand is the launch command used when the user has not
// configured one.
const defaultLaunchCommand = "dsh web"

// Settings holds the user-editable application settings persisted to disk.
type Settings struct {
	// LaunchCommand is the full command line used to start the DSH web
	// service, e.g. "dsh web" or "dsh web --port 3000". The first token
	// is resolved like the dsh executable (DSH_PATH, PATH, platform
	// variants); the remaining tokens are passed as arguments.
	LaunchCommand string `json:"launchCommand"`
}

// settingsFileName is the settings file name inside the app config dir.
const settingsFileName = "settings.json"

// SettingsStore persists Settings as JSON. All methods are safe for
// concurrent use. A store with an empty path is memory-only (used when the
// config directory cannot be determined and by tests).
type SettingsStore struct {
	mu   sync.Mutex
	path string
	data Settings
}

// NewSettingsStore loads settings.json from the user config directory
// (e.g. %AppData%\dsh-desktop on Windows, ~/Library/Application Support on
// macOS). Any problem falls back to an in-memory store with defaults so
// the app always starts.
func NewSettingsStore() *SettingsStore {
	dir, err := os.UserConfigDir()
	if err != nil {
		slog.Warn("cannot resolve user config dir; settings will not persist", "error", err)
		return &SettingsStore{data: Settings{LaunchCommand: defaultLaunchCommand}}
	}
	return newSettingsStoreAt(filepath.Join(dir, "dsh-desktop", settingsFileName))
}

// newSettingsStoreAt builds a store backed by path, loading existing
// settings when present. A missing or corrupt file falls back to defaults.
func newSettingsStoreAt(path string) *SettingsStore {
	store := &SettingsStore{path: path, data: Settings{LaunchCommand: defaultLaunchCommand}}

	raw, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			slog.Warn("cannot read settings file; using defaults", "path", path, "error", err)
		}
		return store
	}
	var data Settings
	if err := json.Unmarshal(raw, &data); err != nil {
		slog.Warn("settings file is corrupt; using defaults", "path", path, "error", err)
		return store
	}
	cmd, err := normalizeLaunchCommand(data.LaunchCommand)
	if err != nil {
		slog.Warn("stored launch command is invalid; using default", "value", data.LaunchCommand, "error", err)
		data.LaunchCommand = defaultLaunchCommand
	} else {
		data.LaunchCommand = cmd
	}
	store.data = data
	return store
}

// Get returns the current settings.
func (s *SettingsStore) Get() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.data
}

// Path returns the backing settings file path ("" for memory-only stores).
func (s *SettingsStore) Path() string {
	return s.path
}

// EnsurePersisted writes the current settings to disk when the backing
// file does not exist yet, so callers can hand out a real file path.
func (s *SettingsStore) EnsurePersisted() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.path == "" {
		return errors.New("settings are not backed by a file")
	}
	if _, err := os.Stat(s.path); err == nil {
		return nil
	}
	return writeSettingsFile(s.path, s.data)
}

// Save validates and persists the settings, returning the normalized
// values that were stored. An error means nothing was saved.
func (s *SettingsStore) Save(settings Settings) (Settings, error) {
	cmd, err := normalizeLaunchCommand(settings.LaunchCommand)
	if err != nil {
		return Settings{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.data = Settings{LaunchCommand: cmd}
	if s.path != "" {
		if err := writeSettingsFile(s.path, s.data); err != nil {
			return Settings{}, err
		}
	}
	return s.data, nil
}

// LaunchCommand returns the configured launch command, falling back to the
// default when unset.
func (s *SettingsStore) LaunchCommand() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.data.LaunchCommand == "" {
		return defaultLaunchCommand
	}
	return s.data.LaunchCommand
}

// normalizeLaunchCommand trims and validates a launch command, returning
// the canonical stored form. An empty command resolves to the default.
func normalizeLaunchCommand(cmd string) (string, error) {
	trimmed := strings.TrimSpace(cmd)
	if trimmed == "" {
		return defaultLaunchCommand, nil
	}
	tokens, err := parseCommandLine(trimmed)
	if err != nil {
		return "", fmt.Errorf("启动命令无法解析: %w", err)
	}
	if len(tokens) == 0 {
		return "", errors.New("启动命令不能为空")
	}
	return trimmed, nil
}

// writeSettingsFile atomically-ish writes the settings JSON, creating the
// parent directory when needed.
func writeSettingsFile(path string, data Settings) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("无法创建设置目录: %w", err)
	}
	raw, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return fmt.Errorf("无法序列化设置: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return fmt.Errorf("无法写入设置文件: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		// Fall back to a direct write when rename is not possible.
		if err := os.WriteFile(path, raw, 0o644); err != nil {
			return fmt.Errorf("无法写入设置文件: %w", err)
		}
	}
	return nil
}
