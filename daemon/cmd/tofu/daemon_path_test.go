package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPathWithTofu(t *testing.T) {
	sep := string(os.PathListSeparator)
	dir, other := filepath.Join(t.TempDir(), "Tofu"), t.TempDir()
	exe := filepath.Join(dir, "tofu.exe")
	for _, tc := range []struct{ path, exe, want string }{
		{other, exe, dir + sep + other},
		{dir + sep + other, exe, dir + sep + other}, // started again by itself
		{other + sep + dir, exe, dir + sep + other + sep + dir},
		{"", exe, dir},
		{other, filepath.Join(dir, "tofu-dev.exe"), other},
		{other, "", other},
	} {
		if got := pathWithTofu(tc.path, tc.exe); got != tc.want {
			t.Errorf("pathWithTofu(%q, %q) = %q, want %q", tc.path, tc.exe, got, tc.want)
		}
	}
}
