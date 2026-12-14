//go:build windows

package mux

import (
	"os"
	"path/filepath"
)

const defaultBackend = "psmux"

// fallbackBinary finds a winget-installed psmux when the daemon was started
// from a process whose PATH predates the install.
func fallbackBinary(name string) string {
	local := os.Getenv("LOCALAPPDATA")
	if local == "" {
		return ""
	}
	for _, pattern := range []string{
		filepath.Join(local, "Microsoft", "WinGet", "Links", name+".exe"),
		filepath.Join(local, "Microsoft", "WinGet", "Packages", "marlocarlo."+name+"_*", name+".exe"),
	} {
		if m, _ := filepath.Glob(pattern); len(m) > 0 {
			return m[0]
		}
	}
	return ""
}

// PaneShell is Git Bash (DESIGN §4.1), or "" to keep the multiplexer default.
func PaneShell() string {
	for _, p := range []string{
		filepath.Join(os.Getenv("ProgramFiles"), "Git", "bin", "bash.exe"),
		filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Git", "bin", "bash.exe"),
	} {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}
