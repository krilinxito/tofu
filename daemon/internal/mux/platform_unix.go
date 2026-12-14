//go:build !windows

package mux

const defaultBackend = "tmux"

func fallbackBinary(string) string { return "" }

// PaneShell is "": panes keep the user's login shell.
func PaneShell() string { return "" }
