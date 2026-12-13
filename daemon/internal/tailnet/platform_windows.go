//go:build windows

package tailnet

import (
	"os"
	"path/filepath"
)

func fallbackBinary() string {
	p := filepath.Join(os.Getenv("ProgramFiles"), "Tailscale", "tailscale.exe")
	if _, err := os.Stat(p); err == nil {
		return p
	}
	return ""
}
