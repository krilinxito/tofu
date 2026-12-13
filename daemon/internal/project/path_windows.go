//go:build windows

package project

import "strings"

// samePath compares cleaned paths; Windows paths are case-insensitive.
func samePath(a, b string) bool { return strings.EqualFold(a, b) }
