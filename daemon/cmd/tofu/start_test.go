package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLastLine(t *testing.T) {
	log := filepath.Join(t.TempDir(), "daemon.log")
	os.WriteFile(log, []byte("old run\ntime=1 level=INFO msg=x\ntofu: psmux isn't installed\r\n"), 0o600)
	if got := lastLine(log, 8); got != "psmux isn't installed" {
		t.Fatal(got)
	}
	st, _ := os.Stat(log)
	for _, from := range []int64{st.Size(), st.Size() + 5} {
		if got := lastLine(log, from); got == "" || got == "psmux isn't installed" {
			t.Fatal(from, got)
		}
	}
}
