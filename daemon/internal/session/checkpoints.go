package session

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/project"
	"github.com/krilinxito/tofu/daemon/internal/settings"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

const (
	CheckpointTurn   = "turn"
	CheckpointBackup = "backup"
	CheckpointManual = "manual"

	checkpointTimeout      = 8 * time.Second
	maxCheckpointsPerAgent = 50
	maxCheckpointPrompt    = 4000
)

// RestoreResult reports what restoring a checkpoint changed on disk and in the
// conversation (ADR 0055).
type RestoreResult struct {
	Backup   *store.Checkpoint `json:"backup,omitempty"`
	Restored []string          `json:"restored"`
	Removed  []string          `json:"removed"`
	Cleared  bool              `json:"cleared,omitempty"`
}

// ListCheckpoints returns an agent's saved workspace checkpoints, newest first.
func (r *Registry) ListCheckpoints(ctx context.Context, sessionRef, agentRef string) ([]store.Checkpoint, error) {
	a, err := r.Agent(ctx, sessionRef, agentRef)
	if err != nil {
		return nil, err
	}
	return r.d.Store.ListCheckpoints(ctx, a.ID, maxCheckpointsPerAgent)
}

// CreateCheckpoint saves an explicit manual checkpoint of an agent's folder.
func (r *Registry) CreateCheckpoint(ctx context.Context, sessionRef, agentRef, label string) (store.Checkpoint, error) {
	a, err := r.Agent(ctx, sessionRef, agentRef)
	if err != nil {
		return store.Checkpoint{}, err
	}
	if a.Kind == "shell" {
		return store.Checkpoint{}, fmt.Errorf("%w: checkpoints are only supported for coding agents", errs.BadRequest)
	}
	cp, err := r.captureCheckpoint(ctx, a, CheckpointManual, label)
	if err == nil {
		r.publish(ctx, EventUpdated, a.SessionID)
	}
	return cp, err
}

// PreviewCheckpoint reports what restoring a checkpoint would change right now.
func (r *Registry) PreviewCheckpoint(ctx context.Context, sessionRef, agentRef, checkpointID string) (project.CheckpointPreview, error) {
	a, err := r.Agent(ctx, sessionRef, agentRef)
	if err != nil {
		return project.CheckpointPreview{}, err
	}
	cp, err := r.d.Store.GetCheckpoint(ctx, a.ID, checkpointID)
	if errors.Is(err, store.ErrNotFound) {
		return project.CheckpointPreview{}, fmt.Errorf("%w: checkpoint %s", errs.NotFound, checkpointID)
	} else if err != nil {
		return project.CheckpointPreview{}, err
	}
	x, err := r.d.Store.GetSession(ctx, a.SessionID)
	if err != nil {
		return project.CheckpointPreview{}, err
	}
	proj, err := r.d.Store.GetProject(ctx, x.ProjectID)
	if err != nil {
		return project.CheckpointPreview{}, err
	}
	pCtx, cancel := context.WithTimeout(ctx, checkpointTimeout)
	defer cancel()
	return project.PreviewCheckpoint(pCtx, proj.Root, cp.Cwd, cp.TreeSHA)
}

// RestoreCheckpoint rewinds an agent's working directory back to checkpointID.
// It refuses while any live agent is active in the same folder, saves an
// automatic backup checkpoint first so the rewind itself is undoable, and
// optionally clears the agent's context afterwards.
func (r *Registry) RestoreCheckpoint(ctx context.Context, sessionRef, agentRef, checkpointID string, clearContext bool) (RestoreResult, error) {
	var out RestoreResult
	out.Restored = []string{}
	out.Removed = []string{}

	a, err := r.Agent(ctx, sessionRef, agentRef)
	if err != nil {
		return out, err
	}
	cp, err := r.d.Store.GetCheckpoint(ctx, a.ID, checkpointID)
	if errors.Is(err, store.ErrNotFound) {
		return out, fmt.Errorf("%w: checkpoint %s", errs.NotFound, checkpointID)
	} else if err != nil {
		return out, err
	}
	if err := r.checkFolderIdleForRestore(ctx, cp.Cwd); err != nil {
		return out, err
	}
	if clearContext {
		if a.EndedAt != 0 {
			return out, fmt.Errorf("%w: agent has ended; cannot clear context", errs.Conflict)
		}
		if a.Stopped {
			return out, fmt.Errorf("%w: agent is stopped at a limit", errs.Conflict)
		}
		if a.State != StateIdle {
			return out, fmt.Errorf("%w: wait for the agent to finish before clearing context", errs.Conflict)
		}
		if !canClearAgent(a) {
			return out, fmt.Errorf("%w: this agent cannot clear its context", errs.BadRequest)
		}
	}

	x, err := r.d.Store.GetSession(ctx, a.SessionID)
	if err != nil {
		return out, err
	}
	proj, err := r.d.Store.GetProject(ctx, x.ProjectID)
	if err != nil {
		return out, err
	}

	// Capture an undo backup before modifying any files. If nothing on disk
	// differs from the target checkpoint, skip creating a redundant backup.
	pCtx, cancel := context.WithTimeout(ctx, checkpointTimeout)
	defer cancel()
	preview, err := project.PreviewCheckpoint(pCtx, proj.Root, cp.Cwd, cp.TreeSHA)
	if err != nil {
		return out, err
	}
	if len(preview.Files) > 0 {
		label := "Before rewind"
		if cp.Prompt != "" {
			label = "Before rewind to: " + clip(firstLine(cp.Prompt), 100)
		}
		bcp, berr := r.captureCheckpoint(ctx, a, CheckpointBackup, label)
		if berr != nil {
			return out, fmt.Errorf("backup before rewind: %w", berr)
		}
		out.Backup = &bcp

		rCtx, rCancel := context.WithTimeout(ctx, 2*checkpointTimeout)
		defer rCancel()
		restored, rerr := project.RestoreCheckpoint(rCtx, proj.Root, cp.Cwd, cp.TreeSHA)
		if rerr != nil {
			return out, rerr
		}
		out.Restored = restored.Restored
		out.Removed = restored.Removed
	}

	if clearContext {
		if isACP(a) {
			if err := r.clearACP(ctx, a); err != nil {
				return out, err
			}
		} else {
			if err := r.inputInternal(ctx, a.SessionID, a.ID, clearCommand, true, true); err != nil {
				return out, err
			}
		}
		out.Cleared = true
	}

	r.publish(ctx, EventUpdated, a.SessionID)
	return out, nil
}

func (r *Registry) checkFolderIdleForRestore(ctx context.Context, cwd string) error {
	live, err := r.d.Store.ListLiveAgents(ctx)
	if err != nil {
		return err
	}
	target := filepath.Clean(cwd)
	for _, other := range live {
		if other.Kind == "shell" {
			continue
		}
		if !sameCleanPath(other.Cwd, target) {
			continue
		}
		if other.State == StateWorking || other.State == StateStarting || other.State == StateNeedsInput {
			return fmt.Errorf("%w: stop working agents in this folder before restoring files", errs.Conflict)
		}
	}
	return nil
}

func sameCleanPath(a, b string) bool {
	ca, cb := filepath.Clean(a), filepath.Clean(b)
	if filepath.Separator == '\\' {
		return strings.EqualFold(ca, cb)
	}
	return ca == cb
}

func canClearAgent(a store.Agent) bool {
	if a.Kind == "shell" {
		return false
	}
	if a.Runtime == settings.RuntimeACP {
		return true
	}
	return a.Kind == "claude" || a.Kind == "agy"
}

// captureTurnCheckpoint records a pre-turn git snapshot for a coding agent.
// Failures are logged and ignored so messaging is never blocked by git errors
// or non-git folders.
func (r *Registry) captureTurnCheckpoint(ctx context.Context, a store.Agent, rawPrompt string) {
	trimmed := strings.TrimSpace(rawPrompt)
	if a.Kind == "shell" || trimmed == "" || slashCommand.MatchString(trimmed) {
		return
	}
	if _, err := r.captureCheckpoint(ctx, a, CheckpointTurn, trimmed); err != nil {
		if !errors.Is(err, errs.Conflict) {
			slog.Warn("turn checkpoint skipped", "agent", a.ID, "err", err)
		}
	}
}

func (r *Registry) captureCheckpoint(ctx context.Context, a store.Agent, kind, prompt string) (store.Checkpoint, error) {
	x, err := r.d.Store.GetSession(ctx, a.SessionID)
	if err != nil {
		return store.Checkpoint{}, err
	}
	proj, err := r.d.Store.GetProject(ctx, x.ProjectID)
	if err != nil {
		return store.Checkpoint{}, err
	}
	if _, err := os.Stat(filepath.Join(proj.Root, ".git")); err != nil {
		return store.Checkpoint{}, fmt.Errorf("%w: not a git repository", errs.Conflict)
	}
	now := r.d.Now()
	id := NewULID(now)
	cCtx, cancel := context.WithTimeout(ctx, checkpointTimeout)
	defer cancel()
	snap, err := project.CreateCheckpoint(cCtx, proj.Root, a.Cwd, id)
	if err != nil {
		return store.Checkpoint{}, err
	}
	cp := store.Checkpoint{
		ID:           id,
		SessionID:    a.SessionID,
		AgentID:      a.ID,
		Conversation: a.Conversation,
		Cwd:          a.Cwd,
		Worktree:     a.Worktree,
		Ref:          snap.Ref,
		CommitSHA:    snap.CommitSHA,
		TreeSHA:      snap.TreeSHA,
		HeadSHA:      snap.HeadSHA,
		Prompt:       clip(strings.TrimSpace(prompt), maxCheckpointPrompt),
		Kind:         kind,
		CreatedAt:    now.Unix(),
	}
	if err := r.d.Store.InsertCheckpoint(ctx, cp); err != nil {
		_ = project.DeleteCheckpointRef(cCtx, proj.Root, a.Cwd, snap.Ref)
		return store.Checkpoint{}, err
	}
	if pruned, err := r.d.Store.TrimCheckpoints(ctx, a.ID, maxCheckpointsPerAgent); err == nil {
		for _, old := range pruned {
			_ = project.DeleteCheckpointRef(cCtx, proj.Root, old.Cwd, old.Ref)
		}
	}
	return cp, nil
}

// cleanupSessionCheckpoints removes hidden git refs created for a session when
// the session is deleted from history.
func (r *Registry) cleanupSessionCheckpoints(ctx context.Context, x store.Session) {
	cps, err := r.d.Store.ListSessionCheckpoints(ctx, x.ID)
	if err != nil || len(cps) == 0 {
		return
	}
	proj, err := r.d.Store.GetProject(ctx, x.ProjectID)
	if err != nil {
		return
	}
	cCtx, cancel := context.WithTimeout(ctx, checkpointTimeout)
	defer cancel()
	for _, cp := range cps {
		_ = project.DeleteCheckpointRef(cCtx, proj.Root, cp.Cwd, cp.Ref)
	}
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}
