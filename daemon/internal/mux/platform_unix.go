//go:build !windows

package mux

const defaultBackend = "tmux"

func fallbackBinary(string) string { return "" }

// paneShell keeps the user's login shell.
func paneShell() string { return "" }
