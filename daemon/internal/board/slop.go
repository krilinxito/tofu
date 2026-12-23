package board

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"path"
	"strconv"
	"strings"
	"time"
)

const (
	slopMaxFiles = 20
	slopMaxAdded = 900
)

// DiffGateReport is the deterministic mechanical scope & anti-slop check run
// against real git changes before completing a task or handoff (Lauren Tan
// "Code over Prose" / ADR 0033).
type DiffGateReport struct {
	Files      []string `json:"files,omitempty"`
	Added      int      `json:"added,omitempty"`
	Deleted    int      `json:"deleted,omitempty"`
	OutOfScope []string `json:"out_of_scope,omitempty"`
	HardIssues []string `json:"hard_issues,omitempty"`
	Warnings   []string `json:"warnings,omitempty"`
}

// Summary returns a crisp one-line stat like "3 files (+42/-11)".
func (r DiffGateReport) Summary() string {
	if len(r.Files) == 0 {
		return ""
	}
	noun := "files"
	if len(r.Files) == 1 {
		noun = "file"
	}
	return fmt.Sprintf("%d %s (+%d/-%d)", len(r.Files), noun, r.Added, r.Deleted)
}

// CheckDiffGate inspects real git changes in cwd against optional role `owns`
// path prefixes and deterministic anti-slop rules on newly added lines only.
// Non-git directories return an empty clean report without error.
func CheckDiffGate(ctx context.Context, cwd, owns string) DiffGateReport {
	if strings.TrimSpace(cwd) == "" {
		return DiffGateReport{}
	}
	tctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()

	if _, ok := runGit(tctx, cwd, "rev-parse", "--is-inside-work-tree"); !ok {
		return DiffGateReport{}
	}

	// Prefer uncommitted working-tree changes against HEAD; if clean on a tofu/*
	// worktree branch, inspect the latest commit(s) vs base so committed worktree
	// tasks are checked just as strictly.
	numstat, _ := runGit(tctx, cwd, "diff", "HEAD", "--numstat")
	patch, _ := runGit(tctx, cwd, "diff", "HEAD", "-U0")
	untracked, _ := runGit(tctx, cwd, "ls-files", "--others", "--exclude-standard")

	if strings.TrimSpace(numstat) == "" && strings.TrimSpace(untracked) == "" {
		branch, ok := runGit(tctx, cwd, "rev-parse", "--abbrev-ref", "HEAD")
		branch = strings.TrimSpace(branch)
		if ok && strings.HasPrefix(branch, "tofu/") {
			baseRef := "HEAD~1"
			if mb, ok := runGit(tctx, cwd, "merge-base", "HEAD", "main"); ok && strings.TrimSpace(mb) != "" {
				baseRef = strings.TrimSpace(mb)
			} else if mb, ok := runGit(tctx, cwd, "merge-base", "HEAD", "master"); ok && strings.TrimSpace(mb) != "" {
				baseRef = strings.TrimSpace(mb)
			}
			numstat, _ = runGit(tctx, cwd, "diff", baseRef+"..HEAD", "--numstat")
			patch, _ = runGit(tctx, cwd, "diff", baseRef+"..HEAD", "-U0")
		}
	}

	return AnalyzeDiff(numstat, untracked, patch, owns)
}

// AnalyzeDiff runs pure deterministic scope + anti-slop analysis over git
// numstat, untracked file list, and unified diff (-U0) text.
func AnalyzeDiff(numstat, untracked, patch, owns string) DiffGateReport {
	var rep DiffGateReport
	seen := map[string]bool{}
	addFile := func(f string) {
		f = strings.TrimPrefix(strings.ReplaceAll(strings.TrimSpace(f), `\`, "/"), "./")
		if f == "" || seen[f] {
			return
		}
		seen[f] = true
		rep.Files = append(rep.Files, f)
	}

	for _, line := range strings.Split(strings.ReplaceAll(numstat, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) != 3 {
			continue
		}
		if a, err := strconv.Atoi(parts[0]); err == nil {
			rep.Added += a
		}
		if d, err := strconv.Atoi(parts[1]); err == nil {
			rep.Deleted += d
		}
		addFile(parts[2])
	}
	for _, line := range strings.Split(strings.ReplaceAll(untracked, "\r\n", "\n"), "\n") {
		addFile(line)
	}

	// 1. Mechanical `owns` scope enforcement (skip internal .tofu/ metadata).
	prefixes := parseOwns(owns)
	if len(prefixes) > 0 {
		for _, f := range rep.Files {
			if strings.HasPrefix(f, ".tofu/") {
				continue
			}
			if !matchesAnyPrefix(f, prefixes) {
				rep.OutOfScope = append(rep.OutOfScope, f)
			}
		}
		if len(rep.OutOfScope) > 0 {
			rep.HardIssues = append(rep.HardIssues,
				fmt.Sprintf("Scope violation: touched %d file(s) outside owns (%s): %s",
					len(rep.OutOfScope), strings.TrimSpace(owns), strings.Join(capSlice(rep.OutOfScope, 6), ", ")))
		}
	}

	// 2. Mechanical anti-slop scan strictly on newly added (+) lines.
	var curFile string
	var conflictFiles []string
	var debugHits []string
	var todoHits []string
	seenConflict := map[string]bool{}
	seenDebug := map[string]bool{}
	seenTodo := map[string]bool{}

	for _, line := range strings.Split(strings.ReplaceAll(patch, "\r\n", "\n"), "\n") {
		if strings.HasPrefix(line, "+++ b/") {
			curFile = strings.TrimPrefix(line, "+++ b/")
			continue
		}
		if !strings.HasPrefix(line, "+") || strings.HasPrefix(line, "+++") {
			continue
		}
		added := line[1:]
		trimmed := strings.TrimSpace(added)
		if trimmed == "" {
			continue
		}
		if isMetaOrDoc(curFile) {
			continue
		}
		// Unresolved merge conflict markers are always a hard failure.
		if strings.HasPrefix(trimmed, "<<<<<<<") || strings.HasPrefix(trimmed, ">>>>>>>") {
			if !seenConflict[curFile] {
				seenConflict[curFile] = true
				conflictFiles = append(conflictFiles, curFile)
			}
			continue
		}
		if isTestFile(curFile) {
			continue
		}
		if containsDebugLeftover(trimmed) && !seenDebug[curFile] {
			seenDebug[curFile] = true
			debugHits = append(debugHits, curFile)
		}
		if containsTodoSlop(trimmed) && !seenTodo[curFile] {
			seenTodo[curFile] = true
			todoHits = append(todoHits, curFile)
		}
	}

	if len(conflictFiles) > 0 {
		rep.HardIssues = append(rep.HardIssues,
			"Merge conflict markers left in: "+strings.Join(capSlice(conflictFiles, 6), ", "))
	}
	if len(debugHits) > 0 {
		rep.Warnings = append(rep.Warnings,
			"Debug statements added in: "+strings.Join(capSlice(debugHits, 5), ", "))
	}
	if len(todoHits) > 0 {
		rep.Warnings = append(rep.Warnings,
			"New TODO/FIXME placeholders in: "+strings.Join(capSlice(todoHits, 5), ", "))
	}
	if len(rep.Files) > slopMaxFiles || rep.Added > slopMaxAdded {
		rep.Warnings = append(rep.Warnings,
			fmt.Sprintf("Large diff (%s) — verify scope stays minimal and split unrelated refactors", rep.Summary()))
	}
	return rep
}

func parseOwns(owns string) []string {
	raw := strings.FieldsFunc(owns, func(r rune) bool { return r == ',' || r == ';' || r == ' ' || r == '\t' })
	var out []string
	for _, p := range raw {
		p = strings.TrimPrefix(strings.ReplaceAll(strings.TrimSpace(p), `\`, "/"), "./")
		p = strings.TrimPrefix(p, "/")
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func matchesAnyPrefix(file string, prefixes []string) bool {
	fLow := strings.ToLower(file)
	for _, pref := range prefixes {
		pLow := strings.ToLower(pref)
		if fLow == pLow || strings.HasPrefix(fLow, pLow) {
			return true
		}
		if !strings.HasSuffix(pLow, "/") && strings.HasPrefix(fLow, pLow+"/") {
			return true
		}
	}
	return false
}

func isMetaOrDoc(f string) bool {
	low := strings.ToLower(f)
	ext := path.Ext(low)
	return strings.HasPrefix(low, ".tofu/") || ext == ".md" || ext == ".txt" || ext == ".json" || ext == ".lock"
}

func isTestFile(f string) bool {
	low := strings.ToLower(f)
	base := path.Base(low)
	return strings.HasSuffix(base, "_test.go") ||
		strings.Contains(base, ".test.") ||
		strings.Contains(base, ".spec.") ||
		strings.Contains(low, "/__tests__/")
}

func containsDebugLeftover(trimmed string) bool {
	if strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "*") {
		return false
	}
	return strings.Contains(trimmed, "console.log(") ||
		trimmed == "debugger" || strings.HasPrefix(trimmed, "debugger;") ||
		strings.Contains(trimmed, `fmt.Println("DEBUG`) ||
		strings.Contains(trimmed, `print("DEBUG`)
}

func containsTodoSlop(trimmed string) bool {
	return strings.Contains(trimmed, "TODO:") || strings.Contains(trimmed, "FIXME:") || strings.Contains(trimmed, "XXX:")
}

func capSlice(xs []string, n int) []string {
	if len(xs) <= n {
		return xs
	}
	return append(append([]string{}, xs[:n]...), fmt.Sprintf("+%d more", len(xs)-n))
}

func runGit(ctx context.Context, cwd string, args ...string) (string, bool) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = cwd
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return "", false
	}
	return out.String(), true
}
