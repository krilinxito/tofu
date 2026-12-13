//go:build windows

package config

import "os"

// %APPDATA%
func baseConfigDir() (string, error) { return os.UserConfigDir() }

// %LOCALAPPDATA%
func baseDataDir() (string, error) { return os.UserCacheDir() }
