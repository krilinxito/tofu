package session

import (
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/agent"
	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/store"
	"github.com/krilinxito/tofu/daemon/internal/transcript"
)

// said appends one model call with `out` output tokens to a transcript.
func said(t *testing.T, path, id string, out int, at time.Time) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	fmt.Fprintf(f, `{"type":"assistant","timestamp":%q,"message":{"id":%q,"usage":{"output_tokens":%d}}}`+"\n",
		at.UTC().Format(time.RFC3339Nano), id, out)
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestBudgets(t *testing.T) {
	r, f, _, c := setup(t)
	dir := t.TempDir()
	r.d.Transcripts = transcript.Dirs{dir}
	r.d.Budget = func() store.Budget { return store.Budget{WarnPct: 1.5, StopPct: 3, SubWarnPct: 0.5} }
	idA, getA := newAgent(t, r, "claude")
	idB, getB := newAgent(t, r, "claude")
	pathA, pathB, pathSub := filepath.Join(dir, "a.jsonl"), filepath.Join(dir, "b.jsonl"), filepath.Join(dir, "a", "subagents", "agent-s1.jsonl")
	os.MkdirAll(filepath.Dir(pathSub), 0o700)
	quota := func(used float64) []agent.Quota {
		return []agent.Quota{{Pool: "claude", Window: agent.Window5h, Used: used, Resets: 1797150000}}
	}
	report := func(id, conv, path string, q []agent.Quota, es ...agent.Event) {
		t.Helper()
		c.t = c.t.Add(3 * time.Second)
		b := agent.Batch{Conversation: conv, Transcript: path, Switch: true, Events: append([]agent.Event{{Type: agent.Registered}}, es...), Quota: q}
		if err := r.Observe(ctx, id, "claude", c.t, b); err != nil {
			t.Fatal(err)
		}
	}
	report(idA, "conv-a", pathA, quota(10), agent.Event{Type: agent.Prompted},
		agent.Event{Type: agent.SubStarted, Sub: agent.Subagent{ID: "s1", Transcript: pathSub}})
	report(idB, "conv-b", pathB, nil, agent.Event{Type: agent.Prompted})
	said(t, pathA, "m1", 100, c.t)
	said(t, pathSub, "m2", 100, c.t)
	said(t, pathB, "m3", 150, c.t)
	said(t, pathB, "m3", 200, c.t) // the same call, written again with more output
	report(idB, "conv-b", pathB, quota(14))

	a, b := getA(), getB()
	if !near(a.Usage.Share5h, 2) || a.Usage.Tokens.Output != 200 || !near(b.Usage.Share5h, 2) || b.Usage.Tokens.Output != 200 {
		t.Fatalf("shares: A %+v, B %+v", a.Usage, b.Usage)
	}
	if len(a.Subagents) != 1 || a.Subagents[0].Usage == nil || !near(a.Subagents[0].Usage.Share5h, 1) {
		t.Fatalf("subagent: %+v", a.Subagents)
	}
	if a.Alert != "warn" || b.Alert != "warn" || a.Stopped || a.State != StateWorking {
		t.Fatalf("after warning: A %s %q stopped=%v, B %q", a.State, a.Alert, a.Stopped, b.Alert)
	}
	if a.Budget.StopPct != 3 || a.Budget.Custom {
		t.Fatalf("budget: %+v", a.Budget)
	}

	// Only B works on; it passes its budget: Esc once, then nothing from Tofu.
	said(t, pathB, "m4", 10, c.t)
	report(idB, "conv-b", pathB, quota(16))
	b = getB()
	if !b.Stopped || b.State != StateOverLimit || !near(b.Usage.Share5h, 4) {
		t.Fatalf("over budget: %s stopped=%v %+v", b.State, b.Stopped, b.Usage)
	}
	p, _ := f.Get(b.MuxSession)
	if n := slices.Index(p.Input, "key:Escape"); n < 0 || slices.Index(p.Input[n+1:], "key:Escape") >= 0 {
		t.Fatalf("keys sent: %v", p.Input)
	}
	if err := r.Input(ctx, b.SessionID, idB, "go on", true); !errors.Is(err, errs.Conflict) {
		t.Fatalf("input to a stopped agent: %v", err)
	}
	if err := r.Keys(ctx, b.SessionID, idB, []string{"Enter"}); !errors.Is(err, errs.Conflict) {
		t.Fatalf("Enter to a stopped agent: %v", err)
	}
	if err := r.Keys(ctx, b.SessionID, idB, []string{"Escape"}); err != nil {
		t.Fatalf("Esc to a stopped agent: %v", err)
	}
	report(idB, "conv-b", pathB, quota(16), agent.Event{Type: agent.TurnDone})
	if b = getB(); b.State != StateOverLimit {
		t.Fatalf("stopped agent's state after its turn: %s", b.State)
	}

	// A restart keeps it stopped, and it waits once raised.
	r = New(r.d)
	if b = getB(); !b.Stopped || b.State != StateOverLimit {
		t.Fatalf("stopped agent after a restart: %+v", b)
	}

	// Raising the budget lets it go on.
	ten := 10.0
	b, err := r.SetBudget(ctx, b.SessionID, idB, BudgetPatch{StopPct: &ten})
	if err != nil || b.Stopped || b.State != StateIdle || !b.Budget.Custom || b.Budget.StopPct != 10 || b.Budget.WarnPct != 1.5 {
		t.Fatalf("raised: %+v %v", b, err)
	}
	if err := r.Input(ctx, b.SessionID, idB, "go on", true); err != nil {
		t.Fatal(err)
	}
	// It stays through the agent's reports and a restart, and the agent's own
	// view (GET …/agents/{a}) shows it like the session's does.
	report(idB, "conv-b", pathB, quota(16), agent.Event{Type: agent.Prompted})
	r = New(r.d)
	if v, err := r.AgentView(ctx, b.SessionID, idB); err != nil || v.Budget.StopPct != 10 || !v.Budget.Custom {
		t.Fatalf("budget after reports and a restart: %+v %v", v.Budget, err)
	}
	// Back to the defaults: past them again.
	if b, _ = r.SetBudget(ctx, b.SessionID, idB, BudgetPatch{Default: true}); !b.Stopped || b.Budget.Custom {
		t.Fatalf("default again: %+v", b)
	}
	if _, err := r.SetBudget(ctx, b.SessionID, idB, BudgetPatch{WarnPct: new(-1.0)}); !errors.Is(err, errs.BadRequest) {
		t.Fatalf("negative budget: %v", err)
	}

	// Opening the session takes the warning back.
	if _, err := r.Seen(ctx, a.SessionID); err != nil {
		t.Fatal(err)
	}
	if a = getA(); a.Alert != "" {
		t.Fatalf("alert after seen: %q", a.Alert)
	}
}

func TestUsageSurvivesRestart(t *testing.T) {
	r, f, st, c := setup(t)
	dir := t.TempDir()
	r.d.Transcripts = transcript.Dirs{dir}
	id, get := newAgent(t, r, "claude")
	path := filepath.Join(dir, "a.jsonl")
	q := []agent.Quota{{Pool: "claude", Window: agent.Window5h, Used: 10, Resets: 1797150000}}
	report := func(r *Registry, used float64) {
		t.Helper()
		c.t = c.t.Add(3 * time.Second)
		q[0].Used = used
		if err := r.Observe(ctx, id, "claude", c.t, agent.Batch{Conversation: "conv-a", Transcript: path, Switch: true, Quota: q}); err != nil {
			t.Fatal(err)
		}
	}
	report(r, 10)
	said(t, path, "m1", 100, c.t)
	report(r, 11)
	// A new daemon knows where the window stood and what was read.
	r2 := New(Deps{Store: st, Mux: f, Commands: r.d.Commands, Now: c.now, Transcripts: transcript.Dirs{dir}})
	said(t, path, "m2", 100, c.t)
	report(r2, 12)
	if a := get(); !near(a.Usage.Share5h, 2) || a.Usage.Tokens.Output != 200 {
		t.Fatalf("after restart: %+v", a.Usage)
	}
	// Transcripts outside the agents' folders are never read.
	r2.d.Transcripts = transcript.Dirs{filepath.Join(dir, "elsewhere")}
	said(t, path, "m3", 100, c.t)
	report(r2, 13)
	if a := get(); a.Usage.Tokens.Output != 200 {
		t.Fatalf("read a transcript outside the folders: %+v", a.Usage)
	}
}

func TestAddAgentWithTaskAndWorktree(t *testing.T) {
	r, f, st, c := setup(t)
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git isn't installed")
	}
	root := filepath.Join(t.TempDir(), "repo")
	os.MkdirAll(root, 0o755)
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"commit", "-q", "--allow-empty", "-m", "first"}} {
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	st.UpsertProject(ctx, store.Project{ID: "repo", Root: root, Source: store.SourceAPI})
	v, err := r.Create(ctx, CreateOpts{Project: "repo"})
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []AddOpts{
		{Kind: "claude", Worktree: "../out"},
		{Kind: "claude", StopPct: new(-3.0)},
		{Kind: "shell", Task: "do it"},
	} {
		if _, err := r.AddAgent(ctx, v.ID, bad); !errors.Is(err, errs.BadRequest) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	a, err := r.AddAgent(ctx, v.ID, AddOpts{Kind: "claude", Task: "  write the tests\nthen stop  ", Worktree: "tests", StopPct: new(12.0)})
	if err != nil {
		t.Fatal(err)
	}
	wt := filepath.Join(root, ".tofu", "worktrees", "tests")
	if a.Cwd != wt || a.Worktree != "tests" || a.Branch != "tofu/tests" || a.Task != "write the tests\nthen stop" ||
		a.Budget.StopPct != 12 || !a.Budget.Custom {
		t.Fatalf("agent: %+v", a)
	}
	p, _ := f.Get(a.MuxSession)
	if p.Opts.Cwd != wt {
		t.Fatalf("started in %q", p.Opts.Cwd)
	}
	// Removing a worktree an agent works in is refused.
	if err := r.RemoveWorktree(ctx, "repo", "tests", true); !errors.Is(err, errs.Conflict) {
		t.Fatalf("remove while used: %v", err)
	}
	// Once it is ready, the task is typed in as the first message.
	c.t = c.t.Add(time.Second)
	if err := r.Observe(ctx, a.ID, "claude", c.t, agent.Batch{Conversation: "conv-t", Switch: true, Events: []agent.Event{{Type: agent.Registered}}}); err != nil {
		t.Fatal(err)
	}
	want := []string{"text:write the tests", "key:C-j", "text:then stop", "key:Enter"}
	deadline := time.Now().Add(5 * time.Second)
	for {
		p, _ = f.Get(a.MuxSession)
		if slices.Equal(p.Input, want) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("typed: %q", p.Input)
		}
		time.Sleep(20 * time.Millisecond)
	}
	// Only once.
	c.t = c.t.Add(time.Second)
	r.Observe(ctx, a.ID, "claude", c.t, agent.Batch{Conversation: "conv-t", Events: []agent.Event{{Type: agent.Prompted}, {Type: agent.TurnDone}}})
	time.Sleep(100 * time.Millisecond)
	if p, _ = f.Get(a.MuxSession); len(p.Input) != len(want) {
		t.Fatalf("typed again: %q", p.Input)
	}
	if _, err := r.KillAgent(ctx, v.ID, a.ID); err != nil {
		t.Fatal(err)
	}
	if err := r.RemoveWorktree(ctx, "repo", "tests", true); err != nil {
		t.Fatal(err)
	}
}

// Work outside Tofu takes its part of a rise, and its readings move the
// windows, so Tofu's agents aren't charged for it (DESIGN §18).
func TestOutsideWork(t *testing.T) {
	r, _, _, c := setup(t)
	dir := t.TempDir()
	r.d.Transcripts = transcript.Dirs{dir}
	id, get := newAgent(t, r, "claude")
	mine, theirs := filepath.Join(dir, "mine.jsonl"), filepath.Join(dir, "theirs.jsonl")
	quota := func(used float64) []agent.Quota {
		return []agent.Quota{{Pool: "claude", Window: agent.Window5h, Used: used, Resets: 1797150000}}
	}
	outside := func(used float64) {
		t.Helper()
		c.t = c.t.Add(3 * time.Second)
		if err := r.ObserveOutside(ctx, "claude", agent.Batch{Transcript: theirs, Quota: quota(used)}); err != nil {
			t.Fatal(err)
		}
	}
	mineReport := func(used float64) {
		t.Helper()
		c.t = c.t.Add(3 * time.Second)
		b := agent.Batch{Conversation: "c1", Transcript: mine, Switch: true, Events: []agent.Event{{Type: agent.Registered}, {Type: agent.Prompted}}, Quota: quota(used)}
		if err := r.Observe(ctx, id, "claude", c.t, b); err != nil {
			t.Fatal(err)
		}
	}
	said(t, theirs, "old", 5000, c.t.Add(-time.Hour)) // before Tofu knew the window: not counted
	outside(50)
	mineReport(50)

	// Both work as much; the outside session reports the rise.
	said(t, mine, "m1", 100, c.t)
	said(t, theirs, "t1", 100, c.t)
	outside(54)
	if u := get().Usage; !near(u.Share5h, 2) {
		t.Fatalf("share with outside work: %+v", u)
	}
	// Only the outside session works: its rise is all its own.
	said(t, theirs, "t2", 100, c.t)
	outside(58)
	mineReport(58)
	if u := get().Usage; !near(u.Share5h, 2) {
		t.Fatalf("charged for outside work: %+v", u)
	}
	// A transcript outside the agents' folders is never read.
	bad := filepath.Join(t.TempDir(), "x.jsonl")
	said(t, bad, "x", 100, c.t)
	c.t = c.t.Add(3 * time.Second)
	r.ObserveOutside(ctx, "claude", agent.Batch{Transcript: bad, Quota: quota(58)})
	if _, ok := r.outside[bad]; ok {
		t.Fatal("followed a transcript outside the agents' folders")
	}
}

// How full each context window is: the agent's from its last call and the
// size its statusline reported; a subagent's against the same size, guessed.
func TestContext(t *testing.T) {
	r, _, st, c := setup(t)
	id, get := newAgent(t, r, "claude")
	if a := get(); a.Context != nil {
		t.Fatalf("no call yet: %+v", a.Context)
	}
	st.PutUsage(ctx, store.Usage{AgentID: id, Last: agent.Tokens{Input: 10, CacheRead: 40_000, CacheWrite: 1_990, Output: 500}})
	if x := get().Context; x == nil || x.Used != 42_000 || x.Size != 200_000 || !x.Guessed {
		t.Fatalf("usual window: %+v", x)
	}
	r.Observe(ctx, id, "claude", c.t, agent.Batch{Conversation: "0f9b0a52-31f5-4e0c-9b62-000000000001", Window: 1_000_000,
		Events: []agent.Event{{Type: agent.Registered}}})
	if x := get().Context; x.Size != 1_000_000 || x.Guessed {
		t.Fatalf("reported window: %+v", x)
	}
	st.PutSubagent(ctx, store.Subagent{AgentID: id, ID: "s1", Type: "Explore", State: StateWorking, StartedAt: c.t.Unix()})
	st.PutUsage(ctx, store.Usage{AgentID: id, Owner: "s1", Last: agent.Tokens{Input: 5, CacheRead: 9_995}})
	a := get()
	if len(a.Subagents) != 1 || a.Subagents[0].Context == nil {
		t.Fatalf("%+v", a.Subagents)
	}
	if x := a.Subagents[0].Context; x.Used != 10_000 || x.Size != 1_000_000 || !x.Guessed {
		t.Fatalf("subagent: %+v", x)
	}
	// An agy agent that never reported its window, past the usual size.
	id2, get2 := newAgent(t, r, "agy")
	st.PutUsage(ctx, store.Usage{AgentID: id2, Last: agent.Tokens{Input: 1_500_000}})
	if x := get2().Context; x.Size != 1_500_000 || !x.Guessed {
		t.Fatalf("bigger than usual: %+v", x)
	}
}

func TestFiveHourResetUnlocksStoppedAgent(t *testing.T) {
	r, _, _, c := setup(t)
	dir := t.TempDir()
	r.d.Transcripts = transcript.Dirs{dir}
	r.d.Budget = func() store.Budget { return store.Budget{WarnPct: 20, StopPct: 30} }
	id, get := newAgent(t, r, "claude")
	path := filepath.Join(dir, "a.jsonl")
	reset1 := c.t.Add(2 * time.Hour).Unix()
	report := func(used float64, resets int64, es ...agent.Event) {
		t.Helper()
		c.t = c.t.Add(3 * time.Second)
		q := []agent.Quota{{Pool: "claude", Window: agent.Window5h, Used: used, Resets: resets}}
		b := agent.Batch{Conversation: "conv-a", Transcript: path, Switch: true, Events: append([]agent.Event{{Type: agent.Registered}}, es...), Quota: q}
		if err := r.Observe(ctx, id, "claude", c.t, b); err != nil {
			t.Fatal(err)
		}
	}
	report(0, reset1, agent.Event{Type: agent.Prompted})
	said(t, path, "m1", 500, c.t)
	report(97, reset1)
	a := get()
	if !a.Stopped || a.State != StateOverLimit || !near(a.Usage.Share5h, 97) {
		t.Fatalf("before reset: state=%s stopped=%v share=%v", a.State, a.Stopped, a.Usage.Share5h)
	}
	// Turn ends while stopped.
	report(97, reset1, agent.Event{Type: agent.TurnDone})

	// 5-hour window expires: Reconcile (or Usage) resets share_5h and unlocks the agent
	// even before the agent emits another statusline report.
	c.t = time.Unix(reset1, 0).Add(time.Minute)
	if err := r.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	a = get()
	if a.Stopped || a.State != StateIdle || !near(a.Usage.Share5h, 0) {
		t.Fatalf("after 5h expiry: state=%s stopped=%v share=%v", a.State, a.Stopped, a.Usage.Share5h)
	}
	// Late repeat of the old window's 97% must be ignored.
	report(97, reset1)
	if a = get(); a.Stopped || !near(a.Usage.Share5h, 0) {
		t.Fatalf("after stale repeat: stopped=%v share=%v", a.Stopped, a.Usage.Share5h)
	}
	// Input works again without raising the budget.
	if err := r.Input(ctx, a.SessionID, id, "continue", true); err != nil {
		t.Fatalf("input after reset: %v", err)
	}
	// New work in the new 5h window counts from 0%.
	reset2 := c.t.Add(5 * time.Hour).Unix()
	said(t, path, "m2", 100, c.t)
	report(4, reset2, agent.Event{Type: agent.Prompted})
	if a = get(); a.Stopped || !near(a.Usage.Share5h, 4) {
		t.Fatalf("new window work: stopped=%v share=%v", a.Stopped, a.Usage.Share5h)
	}
}

func TestWaitingCmdAndTurnTokens(t *testing.T) {
	r, _, _, c := setup(t)
	dir := t.TempDir()
	r.d.Transcripts = transcript.Dirs{dir}
	id, get := newAgent(t, r, "claude")
	path := filepath.Join(dir, "a.jsonl")

	obs := func(es ...agent.Event) {
		t.Helper()
		c.t = c.t.Add(3 * time.Second)
		if err := r.Observe(ctx, id, "claude", c.t, agent.Batch{Conversation: "c1", Transcript: path, Switch: true, Events: es}); err != nil {
			t.Fatal(err)
		}
	}
	// Turn 1: spend 100 tokens, then finish.
	obs(agent.Event{Type: agent.Registered}, agent.Event{Type: agent.Prompted})
	said(t, path, "m1", 100, c.t)
	obs(agent.Event{Type: agent.Activity, Marker: 1})
	if a := get(); a.TurnTokens == nil || a.TurnTokens.Output != 100 || a.WaitingCmd != "" {
		t.Fatalf("turn 1: turn=%+v cmd=%q", a.TurnTokens, a.WaitingCmd)
	}
	obs(agent.Event{Type: agent.TurnDone})
	if a := get(); a.TurnTokens != nil || a.WaitingCmd != "" {
		t.Fatalf("idle: turn=%+v cmd=%q", a.TurnTokens, a.WaitingCmd)
	}

	// Turn 2: turn tokens start from 0 (delta), and running a command sets WaitingCmd.
	obs(agent.Event{Type: agent.Prompted})
	said(t, path, "m2", 40, c.t)
	obs(agent.Event{Type: agent.ToolStarted, Key: "t1", Detail: "go test ./..."})
	if a := get(); a.State != StateWorking || a.WaitingCmd != "go test ./..." || a.TurnTokens == nil || a.TurnTokens.Output != 40 {
		t.Fatalf("running cmd: state=%s cmd=%q turn=%+v", a.State, a.WaitingCmd, a.TurnTokens)
	}
	// Once the tool finishes, WaitingCmd clears.
	obs(agent.Event{Type: agent.Resolved, Key: "t1"})
	if a := get(); a.WaitingCmd != "" {
		t.Fatalf("after tool: cmd=%q", a.WaitingCmd)
	}
}

func TestWeeklyBudgetsAndUnstop(t *testing.T) {
	r, _, _, c := setup(t)
	dir := t.TempDir()
	r.d.Transcripts = transcript.Dirs{dir}
	r.d.Budget = func() store.Budget {
		return store.Budget{WarnPct: 50, StopPct: 80, WeekWarnPct: 4, WeekStopPct: 8}
	}
	id, get := newAgent(t, r, "claude")
	path := filepath.Join(dir, "w.jsonl")
	reset5h := c.t.Add(3 * time.Hour).Unix()
	resetWeek := c.t.Add(4 * 24 * time.Hour).Unix()

	report := func(used5h, usedWeek float64, es ...agent.Event) {
		t.Helper()
		c.t = c.t.Add(3 * time.Second)
		q := []agent.Quota{
			{Pool: "claude", Window: agent.Window5h, Used: used5h, Resets: reset5h},
			{Pool: "claude", Window: agent.WindowWeek, Used: usedWeek, Resets: resetWeek},
		}
		b := agent.Batch{Conversation: "conv-w", Transcript: path, Switch: true, Events: append([]agent.Event{{Type: agent.Registered}}, es...), Quota: q}
		if err := r.Observe(ctx, id, "claude", c.t, b); err != nil {
			t.Fatal(err)
		}
	}

	report(10, 20, agent.Event{Type: agent.Prompted})
	// Cross weekly warn (4%) while well under 5h warn (50%).
	said(t, path, "m1", 100, c.t)
	report(15, 25)
	a := get()
	if a.Alert != "warn" || a.Stopped || !near(a.Usage.ShareWeek, 5) {
		t.Fatalf("after weekly warn: alert=%q stopped=%v usage=%+v", a.Alert, a.Stopped, a.Usage)
	}

	// Cross weekly stop (8%) while still well under 5h stop (80%).
	said(t, path, "m2", 100, c.t)
	report(20, 30)
	a = get()
	if !a.Stopped || a.State != StateOverLimit || !near(a.Usage.ShareWeek, 10) {
		t.Fatalf("after weekly stop: state=%s stopped=%v usage=%+v", a.State, a.Stopped, a.Usage)
	}

	// Raising only 5h stop does NOT unlock because weekly stop is still exceeded.
	ninety := 90.0
	if b, err := r.SetBudget(ctx, a.SessionID, id, BudgetPatch{StopPct: &ninety}); err != nil || !b.Stopped {
		t.Fatalf("raising 5h only must keep weekly-stopped agent stopped: stopped=%v err=%v", b.Stopped, err)
	}

	// Raising weekly stop past 10% unlocks the agent.
	twenty := 20.0
	b, err := r.SetBudget(ctx, a.SessionID, id, BudgetPatch{WeekStopPct: &twenty})
	if err != nil || b.Stopped || b.Budget.WeekStopPct != 20 || !b.Budget.Custom {
		t.Fatalf("raising weekly stop must unlock: stopped=%v budget=%+v err=%v", b.Stopped, b.Budget, err)
	}
	if err := r.Input(ctx, a.SessionID, id, "keep going", true); err != nil {
		t.Fatalf("input after raising weekly stop: %v", err)
	}
}
