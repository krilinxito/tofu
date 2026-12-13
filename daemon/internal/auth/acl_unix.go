//go:build !windows

package auth

import "os"

func restrictToUser(path string) error { return os.Chmod(path, 0o600) }
