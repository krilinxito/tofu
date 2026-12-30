package board

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/gitenv"
)

const (
	slopMaxFiles         = 20
	slopMaxAdded         = 900
	maxUntrackedScan     = 50
	maxUntrackedFileSize = 256 * 1024
	scopeIssue           = "Scope violation:"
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

	// On tofu/* worktree branches, diff directly from the branch's merge-base
	// against the live working tree so BOTH committed worktree commits AND
	// uncommitted edits are checked together without skipping either.
	baseRef, own := "HEAD", false
	if branch, ok := runGit(tctx, cwd, "rev-parse", "--abbrev-ref", "HEAD"); ok {
		if own = strings.HasPrefix(strings.TrimSpace(branch), "tofu/"); own {
			baseRef = worktreeBase(tctx, cwd)
		}
	}

	numstat, _ := runGit(tctx, cwd, "diff", baseRef, "--numstat")
	patch, _ := runGit(tctx, cwd, "diff", baseRef, "-U0")
	untracked, _ := runGit(tctx, cwd, "ls-files", "--others", "--exclude-standard")

	// Also synthesize patch lines and line counts for untracked text files so
	// newly created files cannot bypass merge-conflict, anti-slop, or size gates.
	extraNumstat, extraPatch := synthesizeUntracked(cwd, untracked)
	if extraNumstat != "" {
		numstat = numstat + "\n" + extraNumstat
	}
	if extraPatch != "" {
		patch = patch + "\n" + extraPatch
	}

	rep := AnalyzeDiff(numstat, untracked, patch, owns)
	if !own {
		rep.warnScope()
	}
	return rep
}

// worktreeBase is the commit a tofu/* branch started from: the closest
// merge-base with what the main checkout is on (worktrees are made from it,
// and it need not be main), main or master.
func worktreeBase(ctx context.Context, cwd string) string {
	refs := []string{"main", "master"}
	if out, ok := runGit(ctx, cwd, "worktree", "list", "--porcelain"); ok {
		// The first entry is always the main checkout.
		first, _, _ := strings.Cut(strings.ReplaceAll(out, "\r\n", "\n"), "\n\n")
		for _, line := range strings.Split(first, "\n") {
			if sha, ok := strings.CutPrefix(line, "HEAD "); ok {
				refs = append(refs, strings.TrimSpace(sha))
			}
		}
	}
	base, fewest := "", 0
	for _, ref := range refs {
		mb, ok := runGit(ctx, cwd, "merge-base", "HEAD", ref)
		if mb = strings.TrimSpace(mb); !ok || mb == "" {
			continue
		}
		count, _ := runGit(ctx, cwd, "rev-list", "--count", mb+"..HEAD")
		n, err := strconv.Atoi(strings.TrimSpace(count))
		if err == nil && (base == "" || n < fewest) {
			base, fewest = mb, n
		}
	}
	if base != "" {
		return base
	}
	if _, ok := runGit(ctx, cwd, "rev-parse", "--verify", "HEAD~1"); ok {
		return "HEAD~1"
	}
	return "HEAD"
}

// warnScope turns a scope violation into a warning. In a checkout shared with
// other roles and the user, git can't tell who changed a file, so it must not
// block a role for someone else's work.
func (r *DiffGateReport) warnScope() {
	if len(r.OutOfScope) == 0 {
		return
	}
	r.HardIssues = slices.DeleteFunc(r.HardIssues, func(s string) bool { return strings.HasPrefix(s, scopeIssue) })
	r.Warnings = append(r.Warnings, fmt.Sprintf("Shared checkout has %d changed file(s) outside owns, maybe from someone else: %s",
		len(r.OutOfScope), strings.Join(capSlice(r.OutOfScope, 6), ", ")))
}

func synthesizeUntracked(cwd, untracked string) (string, string) {
	var ns, patch strings.Builder
	scanned := 0
	for _, raw := range strings.Split(strings.ReplaceAll(untracked, "\r\n", "\n"), "\n") {
		rel := strings.TrimPrefix(strings.ReplaceAll(strings.TrimSpace(raw), `\`, "/"), "./")
		if rel == "" || strings.HasPrefix(rel, ".tofu/") {
			continue
		}
		if scanned >= maxUntrackedScan {
			break
		}
		full := filepath.Join(cwd, filepath.FromSlash(rel))
		st, err := os.Lstat(full)
		if err != nil || st.IsDir() || st.Mode()&os.ModeSymlink != 0 || st.Size() > maxUntrackedFileSize {
			continue
		}
		data, err := os.ReadFile(full)
		if err != nil || bytes.IndexByte(data, 0) >= 0 {
			continue // skip binary files
		}
		scanned++
		lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
		if len(lines) > 0 && lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
		fmt.Fprintf(&ns, "%d\t0\t%s\n", len(lines), rel)
		fmt.Fprintf(&patch, "+++ b/%s\n", rel)
		for _, ln := range lines {
			patch.WriteByte('+')
			patch.WriteString(ln)
			patch.WriteByte('\n')
		}
	}
	return ns.String(), patch.String()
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
		for _, p := range expandNumstatPath(parts[2]) {
			addFile(p)
		}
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
				fmt.Sprintf(scopeIssue+" touched %d file(s) outside owns (%s): %s",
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

// expandNumstatPath unpacks git --numstat rename formats such as
// "dir/{old.go => new.go}" or "old/a.go => new/b.go" into clean paths.
func expandNumstatPath(raw string) []string {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, " => ") {
		return []string{raw}
	}
	if l := strings.IndexByte(raw, '{'); l >= 0 {
		if r := strings.IndexByte(raw[l:], '}'); r > 0 {
			r += l
			inner := raw[l+1 : r]
			if a, b, ok := strings.Cut(inner, " => "); ok {
				prefix, suffix := raw[:l], raw[r+1:]
				return []string{
					strings.ReplaceAll(prefix+a+suffix, "//", "/"),
					strings.ReplaceAll(prefix+b+suffix, "//", "/"),
				}
			}
		}
	}
	if a, b, ok := strings.Cut(raw, " => "); ok {
		return []string{strings.TrimSpace(a), strings.TrimSpace(b)}
	}
	return []string{raw}
}

func matchesAnyPrefix(file string, prefixes []string) bool {
	fLow := strings.ToLower(strings.TrimPrefix(file, "./"))
	for _, pref := range prefixes {
		pLow := strings.ToLower(strings.TrimPrefix(pref, "./"))
		if strings.ContainsAny(pLow, "*?[") {
			if matchGlob(pLow, fLow) {
				return true
			}
			continue
		}
		clean := strings.TrimRight(pLow, "/")
		if clean == "" {
			return true
		}
		if fLow == clean || strings.HasPrefix(fLow, clean+"/") {
			return true
		}
	}
	return false
}

// matchGlob supports standard path.Match globs plus recursive "**" segments
// (e.g. "src/**", "daemon/**/*.go", "web/*.ts").
func matchGlob(pattern, name string) bool {
	if !strings.Contains(pattern, "**") {
		ok, _ := path.Match(pattern, name)
		return ok
	}
	pSegs := strings.Split(pattern, "/")
	nSegs := strings.Split(name, "/")
	var rec func(pi, ni int) bool
	rec = func(pi, ni int) bool {
		for pi < len(pSegs) {
			if pSegs[pi] == "**" {
				for pi+1 < len(pSegs) && pSegs[pi+1] == "**" {
					pi++
				}
				if pi == len(pSegs)-1 {
					return true
				}
				for skip := ni; skip <= len(nSegs); skip++ {
					if rec(pi+1, skip) {
						return true
					}
				}
				return false
			}
			if ni >= len(nSegs) {
				return false
			}
			ok, _ := path.Match(pSegs[pi], nSegs[ni])
			if !ok {
				return false
			}
			pi++
			ni++
		}
		return ni == len(nSegs)
	}
	return rec(0, 0)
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
	cmd.Env = gitenv.Env()
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return "", false
	}
	return out.String(), true
}
