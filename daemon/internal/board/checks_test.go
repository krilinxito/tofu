package board

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/krilinxito/tofu/daemon/internal/errs"
)

func TestChecksZeroConfigAndOrdering(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()

	// Zero-config: missing .tofu/checks/ passes cleanly with 0 checks.
	rep, err := RunChecks(ctx, dir, dir, "")
	if err != nil {
		t.Fatalf("empty RunChecks: %v", err)
	}
	if !rep.Passed || len(rep.Checks) != 0 {
		t.Fatalf("expected clean empty report, got %+v", rep)
	}

	// Add two checks out of order plus an ignored _helper.sh.
	ext := ".sh"
	passBody := "#!/usr/bin/env bash\necho ok-01\n"
	failBody := "#!/usr/bin/env bash\necho err-line >&2\nexit 2\n"
	if runtime.GOOS == "windows" && resolveBash() == "" {
		ext = ".ps1"
		passBody = "Write-Output 'ok-01'\n"
		failBody = "Write-Error 'err-line'; exit 2\n"
	}

	if _, err := WriteCheck(dir, "02-fail"+ext, failBody); err != nil {
		t.Fatal(err)
	}
	if _, err := WriteCheck(dir, "01-pass"+ext, passBody); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".tofu", "checks", "_helper"+ext), []byte("exit 99\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	list, err := ListChecks(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].Name != "01-pass"+ext || list[1].Name != "02-fail"+ext {
		t.Fatalf("expected deterministic lexicographic order, got %+v", list)
	}

	rep, err = RunChecks(ctx, dir, dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if rep.Passed || len(rep.Checks) != 2 {
		t.Fatalf("expected failed suite with 2 results, got %+v", rep)
	}
	if !rep.Checks[0].Passed || rep.Checks[0].ExitCode != 0 {
		t.Fatalf("expected 01-pass to pass, got %+v", rep.Checks[0])
	}
	if rep.Checks[1].Passed || rep.Checks[1].ExitCode != 2 || !strings.Contains(rep.Checks[1].Tail, "err-line") {
		t.Fatalf("expected 02-fail exit 2 with err-line, got %+v", rep.Checks[1])
	}

	// Single-check run by slug without extension.
	single, err := RunChecks(ctx, dir, dir, "01-pass")
	if err != nil || !single.Passed || len(single.Checks) != 1 {
		t.Fatalf("single check failed: %+v %v", single, err)
	}
}

func TestChecksPathTraversalAndSymlinkRejected(t *testing.T) {
	dir := t.TempDir()
	for _, bad := range []string{"../escape.sh", "sub/a.sh", "bad.exe", ".hidden.sh", "a..b.sh"} {
		if _, err := WriteCheck(dir, bad, "echo hi"); !errors.Is(err, errs.BadRequest) {
			t.Fatalf("expected BadRequest for %q, got %v", bad, err)
		}
	}

	// Symlink check inside .tofu/checks/ must be refused (AGENTS.md rule #5).
	checksDir := filepath.Join(dir, ".tofu", "checks")
	if err := os.MkdirAll(checksDir, 0o755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "evil.sh")
	_ = os.WriteFile(outside, []byte("echo pwn\n"), 0o755)
	linkPath := filepath.Join(checksDir, "01-link.sh")
	if err := os.Symlink(outside, linkPath); err != nil {
		t.Skipf("symlink creation not permitted in this environment: %v", err)
	}
	if _, err := ListChecks(dir); !errors.Is(err, errs.Forbidden) {
		t.Fatalf("expected Forbidden on symlink check, got %v", err)
	}
}

func TestCompleteWithScopeRunsProjectChecksByDefault(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	card, err := Create(dir, "proj", Card{Title: "Implement check gate", Status: Doing})
	if err != nil {
		t.Fatal(err)
	}

	ext := ".sh"
	failScript := "#!/usr/bin/env bash\necho 'broken build' >&2\nexit 1\n"
	passScript := "#!/usr/bin/env bash\necho 'all green'\n"
	if runtime.GOOS == "windows" && resolveBash() == "" {
		ext = ".ps1"
		failScript = "Write-Error 'broken build'; exit 1\n"
		passScript = "Write-Output 'all green'\n"
	}

	if _, err := WriteCheck(dir, "01-build"+ext, failScript); err != nil {
		t.Fatal(err)
	}

	res, err := CompleteWithScope(ctx, dir, dir, card.ID, "", 2, "", "attempt 1")
	if err != nil {
		t.Fatal(err)
	}
	if res.Passed || res.Attempts != 1 || !strings.Contains(res.Tail, "broken build") {
		t.Fatalf("expected check gate failure on attempt 1, got %+v", res)
	}

	// Fix the check -> task completes cleanly!
	if _, err := WriteCheck(dir, "01-build"+ext, passScript); err != nil {
		t.Fatal(err)
	}
	res, err = CompleteWithScope(ctx, dir, dir, card.ID, "", 2, "", "fixed")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Passed || res.Card.Status != Done {
		t.Fatalf("expected task done after check passed, got %+v", res)
	}
}
