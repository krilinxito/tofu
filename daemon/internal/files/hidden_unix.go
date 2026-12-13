//go:build !windows

package files

// hidden: on Unix, hidden folders are dot-names, which skipName handles.
func hidden(string) bool { return false }
