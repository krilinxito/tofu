//go:build !windows

package tailnet

import "os"

func fallbackBinary() string {
	const mac = "/Applications/Tailscale.app/Contents/MacOS/Tailscale"
	if _, err := os.Stat(mac); err == nil {
		return mac
	}
	return ""
}
