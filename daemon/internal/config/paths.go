package config

import (
	"os"
	"path/filepath"
)

// Env overrides, mainly for tests and development.
const (
	EnvConfigDir = "TOFU_CONFIG_DIR"
	EnvDataDir   = "TOFU_DATA_DIR"
)

// ConfigDir is where config.toml, token and mux.conf live
// (%APPDATA%\tofu on Windows, ~/.config/tofu elsewhere).
func ConfigDir() (string, error) {
	if d := os.Getenv(EnvConfigDir); d != "" {
		return d, nil
	}
	base, err := baseConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "tofu"), nil
}

// DataDir is where tofu.db lives
// (%LOCALAPPDATA%\tofu on Windows, ~/.local/share/tofu elsewhere).
func DataDir() (string, error) {
	if d := os.Getenv(EnvDataDir); d != "" {
		return d, nil
	}
	base, err := baseDataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "tofu"), nil
}
