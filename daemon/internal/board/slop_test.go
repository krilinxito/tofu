package board

import (
	"strings"
	"testing"
)

func TestAnalyzeDiffScopeAndAntiSlop(t *testing.T) {
	numstat := strings.Join([]string{
		"12\t3\tsrc/ui/Button.svelte",
		"5\t1\tapi/auth.go",
		"2\t0\t.tofu/cards/c1.md",
	}, "\n")
	patch := strings.Join([]string{
		"+++ b/src/ui/Button.svelte",
		"+  console.log('clicked')",
		"+  // TODO: clean up later",
		"+++ b/src/ui/Button.test.ts",
		"+  console.log('allowed in tests')",
		"+++ b/api/auth.go",
		"+<<<<<<< HEAD",
	}, "\n")

	rep := AnalyzeDiff(numstat, "", patch, "src/ui/")
	if rep.Added != 19 || rep.Deleted != 4 || len(rep.Files) != 3 {
		t.Fatalf("unexpected stat: %+v", rep)
	}
	// .tofu/ must be ignored by owns check, while api/auth.go MUST be caught.
	if len(rep.OutOfScope) != 1 || rep.OutOfScope[0] != "api/auth.go" {
		t.Fatalf("expected only api/auth.go out of scope, got %v", rep.OutOfScope)
	}
	// Both scope violation and conflict marker must be hard issues.
	if len(rep.HardIssues) != 2 {
		t.Fatalf("expected 2 hard issues, got %v", rep.HardIssues)
	}
	// Debug log and TODO in non-test code must produce warnings (not test file).
	joinedWarn := strings.Join(rep.Warnings, "\n")
	if !strings.Contains(joinedWarn, "Debug statements") || !strings.Contains(joinedWarn, "TODO/FIXME") {
		t.Fatalf("expected debug + TODO warnings, got %v", rep.Warnings)
	}
	if strings.Contains(joinedWarn, "Button.test.ts") {
		t.Fatalf("test file should not trigger debug warning: %v", rep.Warnings)
	}
}

func TestAnalyzeDiffCleanAndLargeWarning(t *testing.T) {
	rep := AnalyzeDiff("950\t20\tsrc/ui/Huge.svelte\n", "", "+++ b/src/ui/Huge.svelte\n+const ok = true\n", "src/ui/")
	if len(rep.HardIssues) != 0 || len(rep.OutOfScope) != 0 {
		t.Fatalf("expected clean scope & hard checks, got %+v", rep)
	}
	if len(rep.Warnings) != 1 || !strings.Contains(rep.Warnings[0], "Large diff") {
		t.Fatalf("expected large diff warning, got %v", rep.Warnings)
	}
}
