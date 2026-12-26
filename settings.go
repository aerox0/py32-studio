package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// settings is persisted to %LOCALAPPDATA%\Py32Studio\settings.json.
type settings struct {
	LastProject string `json:"lastProject,omitempty"`
	LastDest    string `json:"lastDest,omitempty"`
}

func settingsPath() string {
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		return filepath.Join(local, "Py32Studio", "settings.json")
	}
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "Py32Studio", "settings.json")
}

func loadSettings() settings {
	var s settings
	p := settingsPath()
	if p == "" {
		return s
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return s
	}
	_ = json.Unmarshal(data, &s)
	return s
}

func saveSettings(s settings) {
	p := settingsPath()
	if p == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(p, data, 0o644)
}
