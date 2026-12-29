package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/krilinxito/tofu/daemon/internal/board"
)

// runCheck implements `tofu check [name]`: runs deterministic scripts in
// .tofu/checks/ at 0 tokens (ADR 0038).
func runCheck(args []string) error {
	if len(args) > 1 {
		return fmt.Errorf("usage: tofu check [name]")
	}
	only := ""
	if len(args) == 1 {
		only = args[0]
	}

	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	root := findChecksRoot(cwd)
	rep, err := board.RunChecks(context.Background(), root, cwd, only)
	if err != nil {
		return err
	}
	if len(rep.Checks) == 0 {
		fmt.Println("No checks in .tofu/checks/ (nothing to run).")
		return nil
	}
	for _, c := range rep.Checks {
		mark := "PASS"
		if !c.Passed {
			mark = fmt.Sprintf("FAIL (exit %d)", c.ExitCode)
		}
		fmt.Printf("[%s] %s (%dms)\n", mark, c.Name, c.DurationMs)
		if !c.Passed && c.Tail != "" {
			fmt.Println(c.Tail)
		}
	}
	if !rep.Passed {
		os.Exit(1)
	}
	return nil
}

func findChecksRoot(start string) string {
	dir := start
	for {
		if st, err := os.Stat(filepath.Join(dir, ".tofu", "checks")); err == nil && st.IsDir() {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return start
		}
		dir = parent
	}
}
