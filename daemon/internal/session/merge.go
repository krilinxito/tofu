package session

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/krilinxito/tofu/daemon/internal/board"
	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/project"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

// The merge queue (ADR 0054): one worktree at a time goes into a project's
// main checkout, and the checks run on the two together. Two branches that
// pass on their own can still break each other.

// What a merge is doing.
const (
	MergeWaiting  = "waiting"
	MergeUpdating = "updating" // main goes into its branch
	MergeChecking = "checking"
	MergeMerging  = "merging"
)

// maxUpdates is how often a merge starts over because main moved meanwhile.
const maxUpdates = 3

// MergeJob is a worktree on its way into the main checkout.
type MergeJob struct {
	Worktree string `json:"worktree"`
	State    string `json:"state"`
	At       int64  `json:"at"`

	turn chan struct{} // closed when it is first in line
}

// MergeOpts says how to merge a worktree.
type MergeOpts struct {
	Remove     bool // the worktree, afterwards
	SkipChecks bool
}

// enterQueue waits until a worktree is first in its project's line.
func (r *Registry) enterQueue(ctx context.Context, projectID, wt string) (*MergeJob, error) {
	j := &MergeJob{Worktree: wt, State: MergeWaiting, At: r.d.Now().Unix(), turn: make(chan struct{})}
	r.mergeMu.Lock()
	line := r.merges[projectID]
	if slices.ContainsFunc(line, func(o *MergeJob) bool { return o.Worktree == wt }) {
		r.mergeMu.Unlock()
		return nil, fmt.Errorf("%w: worktree %s is already being merged", errs.Conflict, wt)
	}
	if len(line) == 0 {
		close(j.turn)
	}
	r.merges[projectID] = append(line, j)
	r.mergeMu.Unlock()
	r.publishProject(ctx, projectID)
	select {
	case <-j.turn:
		return j, nil
	case <-ctx.Done():
		r.leaveQueue(ctx, projectID, j)
		return nil, ctx.Err()
	}
}

func (r *Registry) leaveQueue(ctx context.Context, projectID string, j *MergeJob) {
	r.mergeMu.Lock()
	line := r.merges[projectID]
	if i := slices.Index(line, j); i >= 0 {
		line = slices.Delete(line, i, i+1)
		if i == 0 && len(line) > 0 {
			close(line[0].turn)
		}
	}
	if len(line) == 0 {
		delete(r.merges, projectID)
	} else {
		r.merges[projectID] = line
	}
	r.mergeMu.Unlock()
	r.publishProject(context.WithoutCancel(ctx), projectID)
}

func (r *Registry) mergeStep(ctx context.Context, projectID string, j *MergeJob, state string) {
	r.mergeMu.Lock()
	j.State = state
	r.mergeMu.Unlock()
	r.publishProject(ctx, projectID)
}

// mergesOf lists a project's queue, the one being merged first.
func (r *Registry) mergesOf(projectID string) []MergeJob {
	r.mergeMu.Lock()
	defer r.mergeMu.Unlock()
	var out []MergeJob
	for _, j := range r.merges[projectID] {
		out = append(out, MergeJob{Worktree: j.Worktree, State: j.State, At: j.At})
	}
	return out
}

// publishProject tells about every live session of a project.
func (r *Registry) publishProject(ctx context.Context, projectID string) {
	xs, err := r.d.Store.ListSessions(ctx, projectID, false)
	if err != nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range xs {
		if x.EndedAt == 0 {
			r.publish(ctx, EventUpdated, x.ID)
		}
	}
}

// MergeWorktree brings a worktree's branch into the project's main checkout
// once it is its turn. Unless told not to, it first merges main into the
// branch, inside its worktree, and runs the project's checks on the result:
// a conflict or a failure stays there and main isn't touched.
func (r *Registry) MergeWorktree(ctx context.Context, proj store.Project, wt string, o MergeOpts) (project.MergeResult, error) {
	var none project.MergeResult
	dir, err := project.WorktreePath(proj.Root, wt)
	if err != nil {
		return none, err
	}
	j, err := r.enterQueue(ctx, proj.ID, wt)
	if err != nil {
		return none, err
	}
	defer r.leaveQueue(ctx, proj.ID, j)

	checked := 0
	if !o.SkipChecks {
		if checked, err = r.checkTogether(ctx, proj, wt, dir, j); err != nil {
			return none, err
		}
	}
	r.mergeStep(ctx, proj.ID, j, MergeMerging)
	if o.Remove {
		// Release idle OpenCode ACP handles on Windows before removing the worktree folder.
		r.releaseIdleACPDriver("opencode")
	}
	// Someone who stops waiting must not leave main half merged.
	res, err := project.MergeWorktree(context.WithoutCancel(ctx), proj.Root, wt, o.Remove)
	if err != nil {
		return res, err
	}
	r.noteMerged(ctx, proj.ID, wt, checked > 0)
	r.AutoSettleMergedWorktree(ctx, proj.ID, wt)
	return res, nil
}

// checkTogether updates a branch with main and runs the checks on it. It
// returns how many ran.
func (r *Registry) checkTogether(ctx context.Context, proj store.Project, wt, dir string, j *MergeJob) (int, error) {
	list, err := board.ListChecks(proj.Root)
	if err != nil || len(list) == 0 {
		return 0, err // nothing to run: git alone says whether it fits
	}
	if err := project.CleanMain(ctx, proj.Root); err != nil {
		return 0, err // it would be refused after the checks anyway
	}
	if info, err := project.WorktreeStatus(ctx, proj.Root, wt); err != nil {
		return 0, err
	} else if info.Dirty > 0 { // the checks would see what isn't merged
		return 0, fmt.Errorf("%w: worktree %s has %d uncommitted file(s); commit them before merging", errs.Conflict, wt, info.Dirty)
	}
	for range maxUpdates {
		base, behind, err := project.BehindMain(ctx, proj.Root, wt)
		if err != nil {
			return 0, err
		}
		if behind {
			if who := r.workingIn(ctx, proj.ID, wt); who != "" {
				return 0, fmt.Errorf("%w: main has moved on and agent %s is still working in worktree %s; merge when it is done", errs.Conflict, Short(who), wt)
			}
			r.mergeStep(ctx, proj.ID, j, MergeUpdating)
			if err := project.UpdateWorktree(ctx, proj.Root, wt, base); err != nil {
				return 0, err
			}
		}
		r.mergeStep(ctx, proj.ID, j, MergeChecking)
		rep, err := board.RunChecks(ctx, proj.Root, dir, "")
		if err != nil {
			return 0, err
		}
		if !rep.Passed {
			_, tail := rep.FailureSummary()
			r.noteChecked(ctx, proj.ID, wt, false, tail)
			return 0, fmt.Errorf("%w: merge blocked by .tofu/checks/ in worktree %s, tested together with main (fix or pass --skip-checks):\n%s", errs.Conflict, wt, tail)
		}
		if now, _, err := project.BehindMain(ctx, proj.Root, wt); err != nil {
			return 0, err
		} else if now == base {
			return len(rep.Checks), nil
		}
	}
	return 0, fmt.Errorf("%w: main kept changing while worktree %s was being checked; try again", errs.Conflict, wt)
}

// workingIn finds an agent that is busy in a worktree.
func (r *Registry) workingIn(ctx context.Context, projectID, wt string) string {
	live, err := r.d.Store.ListLiveAgents(ctx)
	if err != nil {
		return ""
	}
	for _, a := range live {
		if a.Worktree != wt || (a.State != StateWorking && a.State != StateNeedsInput) {
			continue
		}
		if x, err := r.d.Store.GetSession(ctx, a.SessionID); err == nil && x.ProjectID == projectID {
			return a.ID
		}
	}
	return ""
}

// worktreeTasks are the finished tasks of a worktree that aren't in main yet.
func (r *Registry) worktreeTasks(ctx context.Context, projectID, wt string) []Handoff {
	r.loadHandoffs(ctx)
	r.hmu.Lock()
	var all []Handoff
	for _, h := range r.handoffs {
		if h.Worktree == wt && h.Device == "" && h.State == HandDone && h.MergedAt == 0 {
			all = append(all, *h)
		}
	}
	r.hmu.Unlock()
	return slices.DeleteFunc(all, func(h Handoff) bool {
		x, err := r.d.Store.GetSession(ctx, h.Session)
		return err != nil || x.ProjectID != projectID
	})
}

func (r *Registry) noteChecked(ctx context.Context, projectID, wt string, passed bool, note string) {
	for _, h := range r.worktreeTasks(ctx, projectID, wt) {
		r.changeHandoff(ctx, h, func(h *Handoff) { h.setVerified(passed, "checks before merging", note) })
	}
}

func (r *Registry) noteMerged(ctx context.Context, projectID, wt string, checked bool) {
	ctx = context.WithoutCancel(ctx)
	if checked {
		r.noteChecked(ctx, projectID, wt, true, "")
	}
	now := r.d.Now().Unix()
	for _, h := range r.worktreeTasks(ctx, projectID, wt) {
		r.changeHandoff(ctx, h, func(h *Handoff) { h.MergedAt = now })
	}
}

// QueueMerge is a merge the user asked for (DiffViewer).
func (r *Registry) QueueMerge(ctx context.Context, projectID, wt string, o MergeOpts) (project.MergeResult, error) {
	proj, err := r.d.Store.GetProject(ctx, projectID)
	if err != nil {
		return project.MergeResult{}, err
	}
	return r.MergeWorktree(ctx, proj, strings.TrimSpace(wt), o)
}
