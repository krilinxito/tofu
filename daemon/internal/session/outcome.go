package session

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/agent"
	"github.com/krilinxito/tofu/daemon/internal/board"
	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/files"
	"github.com/krilinxito/tofu/daemon/internal/project"
	"github.com/krilinxito/tofu/daemon/internal/store"
	"github.com/krilinxito/tofu/daemon/internal/transcript"
)

// What a task left is kept as soon as its agent finishes (ADR 0054): the
// agent's context may be cleared, or its next task start, right after.

// outcomeRetry waits for an agent that ends its turn before its last words
// are in its log.
var outcomeRetry = []time.Duration{0, 200 * time.Millisecond, 600 * time.Millisecond}

var (
	errNoHandoff       = fmt.Errorf("%w: no such task", errs.NotFound)
	errNotDone         = fmt.Errorf("%w: only a finished task of this device can be verified", errs.Conflict)
	errForbiddenVerify = fmt.Errorf("%w: only its lead or the orchestrator can verify a task", errs.Forbidden)
	errNoChecks        = fmt.Errorf("%w: this project has no checks in .tofu/checks to verify with", errs.Conflict)
	errNoConversation  = fmt.Errorf("%w: the agent had no such conversation", errs.NotFound)
)

type taskOutcome struct {
	reply  string
	files  []string
	tokens int64
	wt     *project.WorktreeInfo
	stat   string
	alerts []string
}

// follow notes which conversation a task runs in. Called with hmu held; it
// says whether something changed.
func (h *Handoff) follow(a store.Agent) bool {
	switch {
	case a.State == StateWorking || h.Conversation == "":
		if h.Conversation == a.Conversation && h.transcript == a.Transcript {
			return false
		}
		h.Conversation, h.transcript = a.Conversation, a.Transcript
		return true
	case h.Conversation == a.Conversation && h.transcript != a.Transcript:
		h.transcript = a.Transcript
		return true
	}
	return false
}

// handoffScope is the project root of a handoff's session and the folders its
// role owns.
func (r *Registry) handoffScope(ctx context.Context, h Handoff) (root, owns string) {
	x, err := r.d.Store.GetSession(ctx, h.Session)
	if err != nil {
		return "", ""
	}
	if p, err := r.d.Store.GetProject(ctx, x.ProjectID); err == nil {
		root = p.Root
	}
	if x.Team != nil {
		if m, ok := x.Team.Member(h.Role); ok {
			owns = m.Owns
		}
	}
	return root, owns
}

// workDir is where a handoff's agent works.
func (r *Registry) workDir(ctx context.Context, h Handoff, root string) string {
	if h.To != "" {
		if a, err := r.d.Store.GetAgent(ctx, h.To); err == nil && a.Cwd != "" {
			return a.Cwd
		}
	}
	return root
}

// readOutcome reads what a finished local task left. Called without r.mu.
func (r *Registry) readOutcome(ctx context.Context, h Handoff) taskOutcome {
	root, owns := r.handoffScope(ctx, h)
	var o taskOutcome
	for _, wait := range outcomeRetry {
		time.Sleep(wait)
		if o.reply, o.files = r.turnOutcome(ctx, h); o.reply != "" || h.transcript == "" {
			break
		}
	}
	o.files = r.diskChanges(h, root, o.files)
	if h.Tokens == 0 {
		o.tokens = max(0, r.agentTotalTokens(ctx, h.To)-h.startTokens)
	}
	if h.Worktree != "" && root != "" {
		if info, err := project.WorktreeStatus(ctx, root, h.Worktree); err == nil {
			o.wt = &info
		}
	}
	gate := board.CheckDiffGate(ctx, r.workDir(ctx, h, root), owns)
	o.stat = gate.Summary()
	for _, hi := range gate.HardIssues {
		o.alerts = append(o.alerts, "BLOCKER: "+hi)
	}
	o.alerts = append(o.alerts, gate.Warnings...)
	return o
}

// capture measures a finished task and keeps it, once.
func (r *Registry) capture(ctx context.Context, h Handoff) Handoff {
	if h.State != HandDone || h.Device != "" || h.To == "" || h.captured {
		return h
	}
	ctx = context.WithoutCancel(ctx) // half a result would be kept for good
	// Who waits for the task and who saw it end both come here.
	m, _ := r.capturing.LoadOrStore(h.ID, &sync.Mutex{})
	m.(*sync.Mutex).Lock()
	defer m.(*sync.Mutex).Unlock()
	if now, ok := r.handoffByID(ctx, h.Session, h.ID); ok && now.captured {
		return now
	}
	o := r.readOutcome(ctx, h)
	return r.changeHandoff(ctx, h, func(h *Handoff) {
		if h.captured {
			return
		}
		h.captured, h.Files, h.reply = true, o.files, o.reply
		if h.Tokens == 0 {
			h.Tokens = o.tokens
		}
		if o.wt != nil {
			h.WTCommits, h.WTDirty, h.WTStat = o.wt.Commits, o.wt.Dirty, o.wt.Stat
		}
		if h.WTStat == "" {
			h.WTStat = o.stat
		}
		h.GateAlerts = o.alerts
	})
}

// refreshWorktree looks again at the worktree of a finished task: its agent
// may have committed since.
func (r *Registry) refreshWorktree(ctx context.Context, h Handoff, root string) Handoff {
	if h.State != HandDone || h.Worktree == "" || h.Device != "" || root == "" {
		return h
	}
	info, err := project.WorktreeStatus(ctx, root, h.Worktree)
	if err != nil || (h.WTCommits == info.Commits && h.WTDirty == info.Dirty && h.WTStat == info.Stat) {
		return h
	}
	return r.changeHandoff(ctx, h, func(h *Handoff) {
		h.WTCommits, h.WTDirty, h.WTStat = info.Commits, info.Dirty, info.Stat
	})
}

// turnItems are how much of a conversation is read to find a task in it.
const turnItems = 400

// turnOutcome reads what the agent answered to a task and which files it
// edited, from the conversation it was done in.
func (r *Registry) turnOutcome(ctx context.Context, h Handoff) (string, []string) {
	a, err := r.d.Store.GetAgent(ctx, h.To)
	if err != nil {
		return "", nil
	}
	var src transcript.Source
	if h.transcript != "" {
		src, err = r.pastSource(a, store.Conversation{Transcript: h.transcript})
	} else {
		src, _, err = r.source(ctx, a, "")
	}
	if err != nil || src.Path == "" {
		return "", nil
	}
	p, err := transcript.Before(src, -1, turnItems)
	if err != nil {
		return "", nil
	}
	items, whole := r.itemsOf(h, p.Items)
	var parts, touched []string
	for _, it := range items {
		switch it.Kind {
		case agent.ItemUser: // the user stepped in, or a turn before the task
			parts = parts[:0]
			if !whole {
				touched = touched[:0]
			}
		case agent.ItemText:
			parts = append(parts, it.Text)
		case agent.ItemTool:
			if it.Tool != nil && (it.Tool.Kind == "edit" || it.Tool.Kind == "write") {
				touched = addFile(touched, it.Tool.Title)
			}
		}
	}
	return clip(strings.Join(parts, "\n\n"), maxReply), touched
}

// itemsOf cuts a conversation to what belongs to a task: from its text to
// where the agent got its next one. whole is false if its start isn't there.
func (r *Registry) itemsOf(h Handoff, items []agent.Item) (_ []agent.Item, whole bool) {
	end := (h.DoneAt + 1) * 1000
	start := -1
	for i, it := range items {
		if it.Kind == agent.ItemUser && it.At <= end && hasTask(it.Text, h.Text) {
			start = i
		}
	}
	items = items[start+1:]
	r.hmu.Lock()
	var later []string
	for _, o := range r.handoffs {
		if o.To == h.To && o.ID != h.ID && o.At >= h.At {
			later = append(later, o.Text)
		}
	}
	r.hmu.Unlock()
	for i, it := range items {
		if it.Kind == agent.ItemUser && it.At >= (h.DoneAt-1)*1000 &&
			slices.ContainsFunc(later, func(t string) bool { return hasTask(it.Text, t) }) {
			return items[:i], start >= 0
		}
	}
	return items, start >= 0
}

// hasTask says whether a message is (or ends with) a task. Agents may change
// the spacing.
func hasTask(said, task string) bool {
	said, task = strings.Join(strings.Fields(said), " "), strings.Join(strings.Fields(task), " ")
	return task != "" && strings.HasSuffix(said, task)
}

func addFile(to []string, p string) []string {
	if p == "" || len(to) >= maxTouchedFile || slices.Contains(to, p) {
		return to
	}
	return append(to, p)
}

// diskChanges adds what changed on disk since a task started, so what scripts
// made counts too (3D or game assets in projects without git).
func (r *Registry) diskChanges(h Handoff, root string, touched []string) []string {
	if h.startSnap.Empty() || root == "" {
		return touched
	}
	for _, ch := range files.DiffSnapshot(h.startSnap, files.TakeSnapshot(root)) {
		if ch.Kind != "dir" {
			touched = addFile(touched, ch.Path)
		}
	}
	return touched
}

// changeHandoff changes a handoff that is still in memory, saves and shows
// it. It returns the new one. Called without r.mu.
func (r *Registry) changeHandoff(ctx context.Context, h Handoff, f func(*Handoff)) Handoff {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, o := range r.handoffs {
		if o.ID != h.ID {
			continue
		}
		r.hset(func() { f(o) })
		r.saveHandoff(ctx, *o)
		r.publish(ctx, EventUpdated, o.Session)
		return *o
	}
	f(&h)
	return h
}

// --- what was checked ---

// What Handoff.Verified says. A finished turn is only that: "" means nobody
// checked the work.
const (
	VerifyPassed = "passed"
	VerifyFailed = "failed"
)

const maxVerifyNote = 2_000

// NoteCheck records that an agent's own checks ran (a card's verification or
// the project's checks) on the task it is doing.
func (r *Registry) NoteCheck(ctx context.Context, agentID string, passed bool, by, note string) {
	r.loadHandoffs(ctx)
	r.hmu.Lock()
	var on []Handoff
	for _, h := range r.handoffs {
		if h.To == agentID && h.State == HandWorking {
			on = append(on, *h)
		}
	}
	r.hmu.Unlock()
	for _, h := range on {
		r.changeHandoff(ctx, h, func(h *Handoff) { h.setVerified(passed, by, note) })
	}
}

func (h *Handoff) setVerified(passed bool, by, note string) {
	h.Verified, h.VerifiedBy, h.VerifyNote = VerifyFailed, by, clip(strings.TrimSpace(note), maxVerifyNote)
	if passed {
		h.Verified, h.VerifyNote = VerifyPassed, ""
	}
}

// VerifyHandoff runs the project's checks (.tofu/checks) where a finished task
// was done, for the user.
func (r *Registry) VerifyHandoff(ctx context.Context, sessionRef, id string) (Handoff, error) {
	x, err := r.resolveSession(ctx, sessionRef)
	if err != nil {
		return Handoff{}, err
	}
	return r.verifyHandoff(ctx, x, id)
}

// VerifyMember is the same for the lead that handed the task out, or the
// orchestrator.
func (r *Registry) VerifyMember(ctx context.Context, agentID, key, id string) (Handoff, error) {
	from, x, err := r.teamCaller(ctx, agentID, key)
	if err != nil {
		return Handoff{}, err
	}
	if h, ok := r.handoffByID(ctx, x.ID, id); ok && from.Role != store.Orchestrator && h.By != from.Role {
		return h, errForbiddenVerify
	}
	return r.verifyHandoff(ctx, x, id)
}

func (r *Registry) handoffByID(ctx context.Context, session, id string) (Handoff, bool) {
	r.loadHandoffs(ctx)
	r.hmu.Lock()
	defer r.hmu.Unlock()
	i := slices.IndexFunc(r.handoffs, func(h *Handoff) bool { return h.ID == id && h.Session == session })
	if i < 0 {
		return Handoff{}, false
	}
	return *r.handoffs[i], true
}

func (r *Registry) verifyHandoff(ctx context.Context, x store.Session, id string) (Handoff, error) {
	h, ok := r.handoffByID(ctx, x.ID, id)
	switch {
	case !ok:
		return h, errNoHandoff
	case h.State != HandDone || h.Device != "":
		return h, errNotDone
	}
	proj, err := r.d.Store.GetProject(ctx, x.ProjectID)
	if err != nil {
		return h, err
	}
	dir := r.workDir(ctx, h, proj.Root)
	if h.Worktree != "" {
		if dir, err = project.WorktreePath(proj.Root, h.Worktree); err != nil {
			return h, err
		}
	}
	rep, err := board.RunChecks(ctx, proj.Root, dir, "")
	if err != nil {
		return h, err
	}
	if len(rep.Checks) == 0 {
		return h, errNoChecks
	}
	_, tail := rep.FailureSummary()
	return r.changeHandoff(ctx, h, func(h *Handoff) { h.setVerified(rep.Passed, "project checks", tail) }), nil
}

// --- history ---

const (
	maxHistory      = 200
	maxHistoryReply = 8_000
	titleBytes      = 200
)

// Done is a task as the history shows it.
type Done struct {
	Handoff
	Reply string `json:"reply,omitempty"`
	Cut   bool   `json:"reply_cut,omitempty"`
}

// History is what was done in a session, or by one of its agents: it outlives
// the agents' contexts.
type History struct {
	Tasks []Done `json:"tasks"`
	// Conversations of the agent, newest first; the first may still go on.
	Conversations []store.Conversation `json:"conversations"`
}

func (r *Registry) History(ctx context.Context, sessionRef, agentRef string) (History, error) {
	out := History{Tasks: []Done{}, Conversations: []store.Conversation{}}
	x, err := r.resolveSession(ctx, sessionRef)
	if err != nil {
		return out, err
	}
	id := ""
	if agentRef != "" {
		a, err := r.Agent(ctx, x.ID, agentRef)
		if err != nil {
			return out, err
		}
		id = a.ID
		if out.Conversations, err = r.d.Store.Conversations(ctx, a.ID, maxHistory); err != nil {
			return out, err
		}
		for i := range out.Conversations {
			c := &out.Conversations[i]
			if c.Title == "" {
				if c.Title = r.titleOf(a, *c); c.Title != "" {
					_ = r.d.Store.TitleConversation(ctx, a.ID, c.ID, c.Title)
				}
			}
		}
	}
	recs, err := r.d.Store.HandoffHistory(ctx, x.ID, id, maxHistory)
	if err != nil {
		return out, err
	}
	for _, rec := range recs {
		h := handoffFromRecord(rec)
		d := Done{Handoff: h, Reply: h.reply}
		if d.Reply == "" {
			d.Reply = h.RemoteReply
		}
		d.RemoteReply = ""
		if len(d.Reply) > maxHistoryReply {
			d.Reply, d.Cut = clip(d.Reply, maxHistoryReply), true
		}
		out.Tasks = append(out.Tasks, d)
	}
	return out, nil
}

// titleOf is how the user's first message in a conversation starts, without
// the role that may come before it.
func (r *Registry) titleOf(a store.Agent, c store.Conversation) string {
	src, err := r.pastSource(a, c)
	if err != nil {
		return ""
	}
	text, err := transcript.FirstMessage(src)
	if err != nil {
		return ""
	}
	for _, mark := range []string{taskMarker, "---\nYour first task:"} {
		if i := strings.Index(text, mark); i >= 0 {
			text = text[i+len(mark):]
		}
	}
	for line := range strings.Lines(text) {
		if line = strings.TrimSpace(strings.TrimLeft(line, "#>*- \t")); line != "" {
			return clip(line, titleBytes)
		}
	}
	return ""
}

// pastSource is the log of a conversation the agent had.
func (r *Registry) pastSource(a store.Agent, c store.Conversation) (transcript.Source, error) {
	src := transcript.Source{Path: c.Transcript, Kind: a.Kind, Opts: agent.LineOpts{Cwd: a.Cwd}}
	return src, r.d.Transcripts.Check(src.Path)
}

// pastConversation finds a conversation of an agent by its id.
func (r *Registry) pastConversation(ctx context.Context, a store.Agent, id string) (transcript.Source, error) {
	c, err := r.d.Store.ConversationOf(ctx, a.ID, id)
	if errors.Is(err, store.ErrNotFound) {
		return transcript.Source{}, errNoConversation
	} else if err != nil {
		return transcript.Source{}, err
	}
	return r.pastSource(a, c)
}
