package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/krilinxito/tofu/daemon/internal/agent"
	"github.com/krilinxito/tofu/daemon/internal/session"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

func TestParseAskArgs(t *testing.T) {
	// Flags before or after role, plus inline text.
	p, err := parseAskArgs([]string{"--fresh", "--worktree", "feat-1", "worker", "Update", "README"}, nil)
	if err != nil || p.To != "worker" || p.Text != "Update README" || !p.Fresh || p.Worktree != "feat-1" {
		t.Fatalf("flags before: %+v %v", p, err)
	}
	p2, err := parseAskArgs([]string{"worker", "--fresh", "--worktree=feat-2", "Fix", "bug"}, nil)
	if err != nil || p2.To != "worker" || p2.Text != "Fix bug" || !p2.Fresh || p2.Worktree != "feat-2" {
		t.Fatalf("flags after: %+v %v", p2, err)
	}
	// Task from stdin via --file -.
	p3, err := parseAskArgs([]string{"worker", "--file", "-"}, strings.NewReader("  Spec from stdin \n"))
	if err != nil || p3.To != "worker" || p3.Text != "Spec from stdin" {
		t.Fatalf("stdin: %+v %v", p3, err)
	}
	// Task from a file path.
	f := filepath.Join(t.TempDir(), "task.md")
	os.WriteFile(f, []byte("Read internal/api/team.go\n"), 0o644)
	p4, err := parseAskArgs([]string{"--file=" + f, "worker"}, nil)
	if err != nil || p4.To != "worker" || p4.Text != "Read internal/api/team.go" {
		t.Fatalf("file: %+v %v", p4, err)
	}
	// Both --file and inline text is rejected.
	if _, err := parseAskArgs([]string{"worker", "--file", f, "extra"}, nil); err == nil {
		t.Fatal("expected error when both --file and inline text are passed")
	}
}

func TestParseWaitArgs(t *testing.T) {
	w, err := parseWaitArgs([]string{"h-1", "h-2", "--any", "--timeout", "120", "--full"})
	if err != nil || len(w.ids) != 2 || !w.anyDone || !w.full || w.secs != 120 {
		t.Fatalf("%+v %v", w, err)
	}
	w2, err := parseWaitArgs([]string{"--timeout=999", "h-1"})
	if err != nil || w2.secs != 540 {
		t.Fatalf("cap timeout: %+v %v", w2, err)
	}
	if _, err := parseWaitArgs([]string{"--any"}); err == nil {
		t.Fatal("expected error with no handoff ids")
	}
}

func TestPrintTeamAndWaitOutput(t *testing.T) {
	v := session.TeamView{
		Me: "orchestrator",
		Team: store.Team{Members: []store.Member{
			{Role: "orchestrator", Kind: "claude", Model: "opus"},
			{Role: "worker", Kind: "agy", Model: "gemini-4-neon-medium", Max: 2, Worktree: true, Owns: "src/ui/", Fresh: true, Note: "Builds"},
		}},
		Notes: []store.TeamNote{{ID: "n-1", By: "modeler", Text: "sword.obj: scale 0.5"}},
		Agents: []store.Agent{{
			ID: "01ABCDEF123456", Role: "worker", Kind: "agy", State: session.StateIdle,
			Worktree: "worker-123456", Branch: "tofu/worker-123456",
			Context: &store.Context{Used: 50_000, Size: 200_000},
			Usage:   store.Use{Tokens: agent.Tokens{Input: 40_000, Output: 10_000}},
		}},
		Handoffs: []session.Handoff{{
			ID: "h-abc", Role: "worker", State: session.HandDone, At: 100, DoneAt: 165,
			Tokens: 18_000, Branch: "tofu/worker-123456",
			Files: []string{"a.go", "b.go", "c.go", "d.go"},
			Text:  "Implement feature",
		}},
	}
	var buf bytes.Buffer
	printTeam(&buf, v)
	out := buf.String()
	for _, want := range []string{"[owns: src/ui/, worktree, fresh] Builds", "Shared board (notes)", "sword.obj: scale 0.5", "ctx 25% (50k/200k)", "50k tok", "branch:tofu/worker-123456", "1m5s", "18k tok", "files: a.go, b.go, c.go (+1)"} {
		if !strings.Contains(out, want) {
			t.Errorf("printTeam missing %q in:\n%s", want, out)
		}
	}

	// printWait includes files changed and truncates long replies unless --full.
	buf.Reset()
	longReply := strings.Repeat("x", defaultWaitReply+500)
	printWait(&buf, v.Handoffs[0], longReply, false)
	wOut := buf.String()
	if !strings.Contains(wOut, "Files changed: a.go, b.go, c.go, d.go") || !strings.Contains(wOut, "--full") {
		t.Fatalf("truncated wait output unexpected:\n%s", wOut[:min(400, len(wOut))])
	}
	buf.Reset()
	printWait(&buf, v.Handoffs[0], longReply, true)
	if strings.Contains(buf.String(), "--full") || !strings.Contains(buf.String(), longReply) {
		t.Fatal("expected full untruncated reply with full=true")
	}

	// Reason-aware wait output + dirty worktree warning.
	buf.Reset()
	dirtyH := v.Handoffs[0]
	dirtyH.WTDirty, dirtyH.WTStat, dirtyH.WTCommits = 2, "+12 -3", 1
	printWait(&buf, dirtyH, "Done", false)
	if !strings.Contains(buf.String(), "2 uncommitted") || !strings.Contains(buf.String(), "+12 -3") {
		t.Fatalf("expected dirty worktree warning:\n%s", buf.String())
	}
	for reason, want := range map[string]string{
		session.ReasonBudget:   "stopped by a limit",
		session.ReasonAuth:     "sign in",
		session.ReasonQuestion: "asking the user",
	} {
		buf.Reset()
		printWait(&buf, session.Handoff{ID: "h-1", Role: "worker", State: session.HandNeeds, Reason: reason}, "", false)
		if !strings.Contains(buf.String(), want) {
			t.Errorf("reason %q: got %q, want %q", reason, buf.String(), want)
		}
	}
	buf.Reset()
	printWait(&buf, session.Handoff{ID: "h-2", Role: "worker", State: session.HandCanceled}, "", false)
	if !strings.Contains(buf.String(), "canceled") {
		t.Fatalf("canceled output: %q", buf.String())
	}
}

func TestParseMergeArgs(t *testing.T) {
	tgt, rm, skip, err := parseMergeArgs([]string{"h-abc", "--remove"})
	if err != nil || tgt != "h-abc" || !rm || skip {
		t.Fatalf("%q %v %v %v", tgt, rm, skip, err)
	}
	tgt2, rm2, skip2, err := parseMergeArgs([]string{"--remove", "--skip-checks", "feat-1"})
	if err != nil || tgt2 != "feat-1" || !rm2 || !skip2 {
		t.Fatalf("%q %v %v %v", tgt2, rm2, skip2, err)
	}
	if _, _, _, err := parseMergeArgs([]string{"--remove"}); err == nil {
		t.Fatal("expected error with no target")
	}
}
