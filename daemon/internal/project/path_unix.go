//go:build !windows

package project

func samePath(a, b string) bool { return a == b }
