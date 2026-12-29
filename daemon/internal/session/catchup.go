package session

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/krilinxito/tofu/daemon/internal/agent"
	"github.com/krilinxito/tofu/daemon/internal/board"
	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/project"
	"github.com/krilinxito/tofu/daemon/internal/store"
	"github.com/krilinxito/tofu/daemon/internal/transcript"
)

// TriagePatch updates a session's DB-synced Inbox triage state (ADR 0039).
type TriagePatch struct {
	Pinned       *bool  `json:"pinned,omitempty"`
	SnoozedUntil *int64 `json:"snoozed_until,omitempty"`
	Settled      *bool  `json:"settled,omitempty"`
}

// SetTriage updates pinned, snoozed_until, and/or settled on a session and
// broadcasts the update to all paired devices over /events.
func (r *Registry) SetTriage(ctx context.Context, ref string, p TriagePatch) (View, error) {
	if p.SnoozedUntil != nil && *p.SnoozedUntil < 0 {
		return View{}, fmt.Errorf("%w: snoozed_until must be >= 0", errs.BadRequest)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	x, err := r.resolveSession(ctx, ref)
	if err != nil {
		return View{}, err
	}
	changed := false
	if p.Pinned != nil && x.Pinned != *p.Pinned {
		x.Pinned = *p.Pinned
		if x.Pinned && x.Settled {
			x.Settled = false
		}
		changed = true
	}
	if p.SnoozedUntil != nil && x.SnoozedUntil != *p.SnoozedUntil {
		x.SnoozedUntil = *p.SnoozedUntil
		if x.SnoozedUntil > 0 && x.Settled {
			x.Settled = false
		}
		changed = true
	}
	if p.Settled != nil && x.Settled != *p.Settled {
		x.Settled = *p.Settled
		if x.Settled {
			x.SnoozedUntil = 0
		}
		changed = true
	}
	if changed {
		if err := r.d.Store.UpdateSession(ctx, x); err != nil {
			return View{}, err
		}
		r.publish(ctx, EventUpdated, x.ID)
	}
	return r.viewOf(ctx, x)
}

// resurfaceSessionLocked clears settled=true when new actionable activity or
// user input arrives in a settled session (ADR 0039). Caller holds r.mu.
func (r *Registry) resurfaceSessionLocked(ctx context.Context, sessionID string, clearSnooze bool) bool {
	x, err := r.d.Store.GetSession(ctx, sessionID)
	if err != nil {
		return false
	}
	changed := false
	if x.Settled {
		x.Settled = false
		changed = true
	}
	if clearSnooze && x.SnoozedUntil > 0 {
		x.SnoozedUntil = 0
		changed = true
	}
	if !changed {
		return false
	}
	if err := r.d.Store.UpdateSession(ctx, x); err != nil {
		return false
	}
	return true
}

// AutoSettleMergedWorktree marks a live session settled=true after a worktree
// merges cleanly, provided no working/needs-input agents, open handoffs, or
// open session-linked task cards remain (ADR 0039).
func (r *Registry) AutoSettleMergedWorktree(ctx context.Context, projectID, worktree string) {
	if projectID == "" || worktree == "" {
		return
	}
	r.loadHandoffs(ctx)
	r.mu.Lock()
	defer r.mu.Unlock()
	proj, _ := r.d.Store.GetProject(ctx, projectID)
	sessions, err := r.d.Store.ListSessions(ctx, projectID, false)
	if err != nil {
		return
	}
	var openCards map[string]bool
	if proj.Root != "" {
		if cards, cerr := board.List(proj.Root); cerr == nil {
			openCards = map[string]bool{}
			for _, c := range cards {
				if c.Session != "" && c.Status != "done" {
					openCards[c.Session] = true
				}
			}
		}
	}
	for _, x := range sessions {
		if x.EndedAt != 0 || x.Settled {
			continue
		}
		agents, err := r.d.Store.ListAgents(ctx, x.ID)
		if err != nil {
			continue
		}
		hs := r.handoffsOf(x.ID)
		usedWT := false
		busy := false
		for _, a := range agents {
			if a.Worktree == worktree {
				usedWT = true
			}
			if a.EndedAt == 0 && (a.State == StateWorking || a.State == StateStarting || a.State == StateNeedsInput || a.State == StateError) {
				busy = true
			}
		}
		for _, h := range hs {
			if h.Worktree == worktree {
				usedWT = true
			}
			if h.open() {
				busy = true
			}
		}
		if !usedWT || busy || openCards[x.ID] {
			continue
		}
		x.Settled = true
		x.SnoozedUntil = 0
		if err := r.d.Store.UpdateSession(ctx, x); err == nil {
			r.publish(ctx, EventUpdated, x.ID)
		}
	}
}

// CatchUpStep is one plan step reported by the deterministic catch-up summary.
type CatchUpStep struct {
	Title string `json:"title"`
	State string `json:"state"`
}

// CatchUpCheckItem is one check script's status in the catch-up summary.
type CatchUpCheckItem struct {
	Name       string `json:"name"`
	Passed     *bool  `json:"passed,omitempty"`
	ExitCode   int    `json:"exit_code,omitempty"`
	DurationMs int64  `json:"duration_ms,omitempty"`
}

// CatchUpChecks summarizes `.tofu/checks/` configuration and latest run status.
type CatchUpChecks struct {
	Configured int                `json:"configured"`
	HasRun     bool               `json:"has_run"`
	Passed     bool               `json:"passed"`
	PassedCnt  int                `json:"passed_count"`
	FailedCnt  int                `json:"failed_count"`
	At         int64              `json:"at,omitempty"`
	Checks     []CatchUpCheckItem `json:"checks"`
}

// CatchUp is a zero-token, purely deterministic summary of a session computed
// from local SQLite state, transcripts, git diff stats, and `.tofu/checks/`
// without invoking any LLM (ADR 0039, AGENTS.md Hard Rule #1).
type CatchUp struct {
	SessionID        string         `json:"session"`
	Project          string         `json:"project"`
	Title            string         `json:"title"`
	GeneratedAt      int64          `json:"generated_at"`
	UpdatedAt        int64          `json:"updated_at"`
	Goal             string         `json:"goal,omitempty"`
	LastRequest      string         `json:"last_request,omitempty"`
	LastReply        string         `json:"last_reply,omitempty"`
	Files            []string       `json:"files,omitempty"`
	GitBranch        string         `json:"git_branch,omitempty"`
	GitCommits       int            `json:"git_commits,omitempty"`
	GitDirty         int            `json:"git_dirty,omitempty"`
	GitStat          string         `json:"git_stat,omitempty"`
	PlanDone         int            `json:"plan_done,omitempty"`
	PlanTotal        int            `json:"plan_total,omitempty"`
	PlanSteps        []CatchUpStep  `json:"plan_steps,omitempty"`
	OpenHandoffs     int            `json:"open_handoffs,omitempty"`
	PendingApprovals int            `json:"pending_approvals,omitempty"`
	Checks           *CatchUpChecks `json:"checks,omitempty"`
}

const (
	catchUpMaxFiles = 20
	catchUpMaxReq   = 260
	catchUpMaxReply = 520
)

// CatchUp computes a fast, deterministic summary of a session using only local
// transcripts, git metadata, handoffs, and cached `.tofu/checks/` results.
func (r *Registry) CatchUp(ctx context.Context, ref string) (CatchUp, error) {
	r.loadHandoffs(ctx)
	r.mu.Lock()
	x, err := r.resolveSession(ctx, ref)
	if err != nil {
		r.mu.Unlock()
		return CatchUp{}, err
	}
	proj, _ := r.d.Store.GetProject(ctx, x.ProjectID)
	agents, err := r.d.Store.ListAgents(ctx, x.ID)
	if err != nil {
		r.mu.Unlock()
		return CatchUp{}, err
	}
	hs := r.handoffsOf(x.ID)
	req := r.pendingTeamRequest(x.ID)
	now := r.d.Now().Unix()
	r.mu.Unlock()

	out := CatchUp{
		SessionID:   x.ID,
		Project:     x.ProjectID,
		Title:       x.Title,
		GeneratedAt: now,
		UpdatedAt:   x.UpdatedAt,
	}

	// Count open handoffs & pending approvals, and collect handoff files.
	seenFiles := map[string]bool{}
	addFile := func(p string) {
		p = strings.TrimSpace(p)
		if p != "" && !seenFiles[p] && len(out.Files) < catchUpMaxFiles {
			seenFiles[p] = true
			out.Files = append(out.Files, p)
		}
	}
	for _, h := range hs {
		if h.open() {
			out.OpenHandoffs++
		}
		if h.State == HandApproval {
			out.PendingApprovals++
		}
		for _, f := range h.Files {
			addFile(f)
		}
	}
	if req != nil {
		out.PendingApprovals++
	}

	// Order agents so orchestrator / most recently updated non-shell agent goes first.
	ordered := slices.Clone(agents)
	slices.SortStableFunc(ordered, func(a, b store.Agent) int {
		aOrch := a.Role == store.Orchestrator
		bOrch := b.Role == store.Orchestrator
		if aOrch != bOrch {
			if aOrch {
				return -1
			}
			return 1
		}
		if (a.EndedAt == 0) != (b.EndedAt == 0) {
			if a.EndedAt == 0 {
				return -1
			}
			return 1
		}
		if a.UpdatedAt != b.UpdatedAt {
			if a.UpdatedAt > b.UpdatedAt {
				return -1
			}
			return 1
		}
		return 0
	})

	worktree := ""
	wtBranch := ""
	for _, a := range ordered {
		if a.Kind == "shell" {
			continue
		}
		if worktree == "" && a.Worktree != "" {
			worktree = a.Worktree
			wtBranch = a.Branch
		}
		if out.Goal == "" && strings.TrimSpace(a.Task) != "" {
			out.Goal = oneLineClip(a.Task, catchUpMaxReq)
		}
		src, conv, serr := r.source(ctx, a, "")
		if serr != nil || conv == "" || src.Path == "" {
			continue
		}
		if prog, perr := r.progress.Of(src); perr == nil {
			if prog.Goal != nil && strings.TrimSpace(prog.Goal.Text) != "" && out.Goal == "" {
				out.Goal = oneLineClip(prog.Goal.Text, catchUpMaxReq)
			}
			if len(prog.Steps) > 0 && len(out.PlanSteps) == 0 {
				for _, st := range prog.Steps {
					out.PlanSteps = append(out.PlanSteps, CatchUpStep{Title: st.Title, State: st.State})
					if st.State == "completed" {
						out.PlanDone++
					}
				}
				out.PlanTotal = len(prog.Steps)
			}
		}
		if page, perr := transcript.Before(src, -1, 150); perr == nil {
			var lastReq string
			var replyParts []string
			for _, it := range page.Items {
				switch it.Kind {
				case agent.ItemUser:
					if txt := strings.TrimSpace(it.Text); txt != "" {
						lastReq = txt
					}
					replyParts = replyParts[:0]
				case agent.ItemText:
					if txt := strings.TrimSpace(it.Text); txt != "" {
						replyParts = append(replyParts, txt)
					}
				case agent.ItemTool:
					if it.Tool != nil && (it.Tool.Kind == "edit" || it.Tool.Kind == "write") && it.Tool.Title != "" {
						addFile(it.Tool.Title)
					}
				}
			}
			if out.LastRequest == "" && lastReq != "" {
				out.LastRequest = oneLineClip(lastReq, catchUpMaxReq)
			}
			if out.LastReply == "" && len(replyParts) > 0 {
				out.LastReply = clip(strings.Join(replyParts, "\n\n"), catchUpMaxReply)
			}
		}
	}
	if out.Goal == "" {
		if out.LastRequest != "" {
			out.Goal = out.LastRequest
		} else if strings.TrimSpace(x.Title) != "" {
			out.Goal = strings.TrimSpace(x.Title)
		}
	}

	// Deterministic git / worktree summary if project is a git repo.
	if proj.Root != "" {
		if _, err := os.Stat(filepath.Join(proj.Root, ".git")); err == nil {
			if worktree != "" {
				if info, werr := project.WorktreeStatus(ctx, proj.Root, worktree); werr == nil {
					if wtBranch != "" {
						out.GitBranch = wtBranch
					} else {
						out.GitBranch = "tofu/" + worktree
					}
					out.GitCommits = info.Commits
					out.GitDirty = info.Dirty
					out.GitStat = info.Stat
				}
			}
			if diff, derr := project.Diff(ctx, proj.Root, worktree, ""); derr == nil {
				if out.GitBranch == "" {
					out.GitBranch = diff.Branch
				}
				var added, deleted int
				for _, f := range diff.Files {
					added += f.Added
					deleted += f.Deleted
					addFile(f.Path)
				}
				if out.GitStat == "" && len(diff.Files) > 0 {
					out.GitStat = fmt.Sprintf("%d file(s), +%d -%d", len(diff.Files), added, deleted)
				}
				if out.GitDirty == 0 && len(diff.Files) > 0 {
					out.GitDirty = len(diff.Files)
				}
			}
		}

		// Latest `.tofu/checks/` pass/fail status (0-token, non-blocking).
		if configured, cerr := board.ListChecks(proj.Root); cerr == nil && len(configured) > 0 {
			chk := &CatchUpChecks{Configured: len(configured), Checks: []CatchUpCheckItem{}}
			if latest, ok := board.LatestChecks(proj.Root); ok {
				chk.HasRun = true
				chk.Passed = latest.Passed
				chk.At = latest.At
				for _, c := range latest.Checks {
					p := c.Passed
					if p {
						chk.PassedCnt++
					} else {
						chk.FailedCnt++
					}
					chk.Checks = append(chk.Checks, CatchUpCheckItem{
						Name:       c.Name,
						Passed:     &p,
						ExitCode:   c.ExitCode,
						DurationMs: c.DurationMs,
					})
				}
			} else {
				for _, c := range configured {
					chk.Checks = append(chk.Checks, CatchUpCheckItem{Name: c.Name})
				}
			}
			out.Checks = chk
		}
	}

	return out, nil
}

func oneLineClip(s string, maxLen int) string {
	s = strings.Join(strings.Fields(s), " ")
	return clip(s, maxLen)
}
