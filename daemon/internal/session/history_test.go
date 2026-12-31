package session

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/agent"
	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/mux"
	"github.com/krilinxito/tofu/daemon/internal/store"
	"github.com/krilinxito/tofu/daemon/internal/transcript"
)

const workerBrief = "You are the worker in a team in Tofu.\n\n---\nYour first task:"

// duo is an orchestrator and a worker that has a transcript folder.
func duo(t *testing.T, change func(*store.Member)) (r *Registry, f *mux.Fake, c *clock, dir string, o store.Agent, key string) {
	t.Helper()
	fastKeys(t)
	r, f, _, c = setup(t)
	dir = t.TempDir()
	r.d.Transcripts = transcript.Dirs{dir}
	m := store.Member{Role: "worker", Kind: "claude", Brief: workerBrief}
	if change != nil {
		change(&m)
	}
	v, err := r.Create(ctx, CreateOpts{Project: "proj", Task: "Ship it", Team: &store.Team{ClaudeAuto: true,
		Members: []store.Member{{Role: "orchestrator", Kind: "claude"}, m}}})
	if err != nil {
		t.Fatal(err)
	}
	o = v.Agents[0]
	return r, f, c, dir, o, keyOf(t, f, o)
}

// say writes lines of a Claude conversation: "user: text" or "text".
func say(t *testing.T, path string, at time.Time, lines ...string) {
	t.Helper()
	w, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	for _, l := range lines {
		rec := map[string]any{"type": "assistant", "timestamp": at.UTC().Format(time.RFC3339Nano),
			"message": map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "text", "text": l}}}}
		if text, ok := strings.CutPrefix(l, "user: "); ok {
			rec["type"], rec["message"] = "user", map[string]any{"role": "user", "content": text}
		}
		b, _ := json.Marshal(rec)
		w.Write(append(b, '\n'))
	}
}

func report(t *testing.T, r *Registry, c *clock, a store.Agent, conv, path string, types ...agent.Type) {
	t.Helper()
	for _, typ := range types {
		c.t = c.t.Add(time.Second)
		b := agent.Batch{Conversation: conv, Transcript: path, Switch: true, Events: []agent.Event{{Type: typ}}}
		if err := r.Observe(ctx, a.ID, a.Kind, c.t, b); err != nil {
			t.Fatal(err)
		}
	}
}

func typedSoFar(f *mux.Fake, a store.Agent) string {
	p, _ := f.Get(a.MuxSession)
	return strings.ReplaceAll(strings.Join(p.Input, "\n"), "\nkey:C-j\n", "\n")
}

func needsBrief(t *testing.T, r *Registry, id string) bool {
	t.Helper()
	a, err := r.d.Store.GetAgent(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return a.NeedsBrief
}

func TestRoleIsToldAgainAfterClear(t *testing.T) {
	r, f, c, dir, o, key := duo(t, nil)
	h, err := r.Ask(ctx, o.ID, key, "worker", "Task one")
	if err != nil {
		t.Fatal(err)
	}
	w, _ := r.d.Store.GetAgent(ctx, h.To)
	one, two := filepath.Join(dir, "one.jsonl"), filepath.Join(dir, "two.jsonl")
	report(t, r, c, w, "one", one, agent.Registered)
	typed(t, f, w, "Task one")
	report(t, r, c, w, "one", one, agent.Prompted, agent.TurnDone)
	if needsBrief(t, r, w.ID) {
		t.Fatal("it was just told its role")
	}
	before := strings.Count(typedSoFar(f, w), "You are the worker")

	// The user clears it, then writes to it: its role goes first, once.
	if err := r.Input(ctx, w.SessionID, w.ID, "/clear", true); err != nil {
		t.Fatal(err)
	}
	report(t, r, c, w, "two", two, agent.Registered)
	if !needsBrief(t, r, w.ID) {
		t.Fatal("its role was not marked as lost")
	}
	if err := r.Input(ctx, w.SessionID, w.ID, "/model opus", true); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(typedSoFar(f, w), "You are the worker"); n != before || !needsBrief(t, r, w.ID) {
		t.Fatalf("a command must go alone: %d", n)
	}
	for _, text := range []string{"Now fix the tests", "And the docs"} {
		if err := r.Input(ctx, w.SessionID, w.ID, text, true); err != nil {
			t.Fatal(err)
		}
	}
	if n := strings.Count(typedSoFar(f, w), "You are the worker"); n != before+1 || needsBrief(t, r, w.ID) {
		t.Fatalf("told %d times\n%s", n-before, typedSoFar(f, w))
	}

	// The orchestrator gets its goal back.
	report(t, r, c, o, "o1", filepath.Join(dir, "o1.jsonl"), agent.Registered)
	typed(t, f, o, "Ship it")
	report(t, r, c, o, "o2", filepath.Join(dir, "o2.jsonl"), agent.Registered)
	if err := r.Input(ctx, o.SessionID, o.ID, "go on", true); err != nil {
		t.Fatal(err)
	}
	if got := typedSoFar(f, o); !strings.Contains(got, "[Role: orchestrator") || strings.Count(got, "Ship it") != 2 || !strings.Contains(got, "- worker: claude") {
		t.Fatalf("orchestrator: %s", got)
	}
}

func TestOrchestratorIdentity(t *testing.T) {
	setup := "You are the orchestrator of a team in Tofu. Keep going.\n\nYour team:"
	got := orchestratorIdentity(&store.Team{}, "Build a shop\n\n---\n"+setup)
	if !strings.HasPrefix(got, "[Role: orchestrator |") || strings.Count(got, "Build a shop") != 1 || !strings.Contains(got, setup) || !strings.HasSuffix(got, "\n"+taskMarker) || strings.Contains(got, "shop\n\n---") {
		t.Fatal(got)
	}
	if slashCommand.MatchString("/home/x is broken") || !slashCommand.MatchString("/compact") || !slashCommand.MatchString("! ls") {
		t.Fatal("slash commands")
	}
}

func TestContinueKeepsTheContext(t *testing.T) {
	r, f, c, dir, o, key := duo(t, func(m *store.Member) { m.Fresh = true })
	if _, err := r.AskWithOpts(ctx, o.ID, key, AskOpts{To: "worker", Text: "x", Fresh: true, Continue: true}); !errors.Is(err, errs.BadRequest) {
		t.Fatalf("both: %v", err)
	}
	h, err := r.Ask(ctx, o.ID, key, "worker", "Task one")
	if err != nil || !h.Fresh {
		t.Fatalf("%+v %v", h, err)
	}
	w, _ := r.d.Store.GetAgent(ctx, h.To)
	path := filepath.Join(dir, "one.jsonl")
	report(t, r, c, w, "one", path, agent.Registered)
	typed(t, f, w, "Task one")
	report(t, r, c, w, "one", path, agent.Prompted, agent.TurnDone)
	h, err = r.AskWithOpts(ctx, o.ID, key, AskOpts{To: "worker", Text: "Correct it", Continue: true})
	if err != nil || h.Fresh || !h.Continue || h.To != w.ID {
		t.Fatalf("%+v %v", h, err)
	}
	typed(t, f, w, "Correct it")
	if strings.Contains(typedSoFar(f, w), "/clear") {
		t.Fatal("it was cleared")
	}
}

func TestTaskResultOutlivesTheContext(t *testing.T) {
	r, f, c, dir, o, key := duo(t, nil)
	h1, err := r.Ask(ctx, o.ID, key, "worker", "Task one")
	if err != nil {
		t.Fatal(err)
	}
	w, _ := r.d.Store.GetAgent(ctx, h1.To)
	one, two := filepath.Join(dir, "one.jsonl"), filepath.Join(dir, "two.jsonl")
	report(t, r, c, w, "one", one, agent.Registered)
	typed(t, f, w, "Task one")
	say(t, one, c.t, "user: "+workerBrief+"\n\nTask one", "First answer")
	report(t, r, c, w, "one", one, agent.Prompted, agent.TurnDone)
	// It is given another task in the same conversation at once.
	h2, err := r.Ask(ctx, o.ID, key, "worker", "Task two")
	if err != nil {
		t.Fatal(err)
	}
	typed(t, f, w, "Task two")
	say(t, one, c.t.Add(5*time.Second), "user: Task two", "Second answer")
	report(t, r, c, w, "one", one, agent.Prompted, agent.TurnDone)
	// Then its context is cleared, and the user talks about something else.
	report(t, r, c, w, "two", two, agent.Registered)
	say(t, two, c.t, "user: Something else", "Other answer")

	for id, want := range map[string]string{h1.ID: "First answer", h2.ID: "Second answer"} {
		if _, reply, err := r.Wait(ctx, o.ID, key, id, time.Second); err != nil || reply != want {
			t.Fatalf("%s: %q %v, want %q", id, reply, err, want)
		}
	}
	// A new daemon knows it too.
	r2 := New(Deps{Store: r.d.Store, Mux: f, Commands: r.d.Commands, Now: c.now, Transcripts: r.d.Transcripts})
	hist, err := r2.History(ctx, w.SessionID, w.ID)
	if err != nil || len(hist.Tasks) != 2 || hist.Tasks[0].Reply != "Second answer" || hist.Tasks[1].Reply != "First answer" || hist.Tasks[1].Conversation != "one" {
		t.Fatalf("%+v %v", hist.Tasks, err)
	}
	if len(hist.Conversations) != 2 || hist.Conversations[1].ID != "one" || hist.Conversations[1].Title != "Task one" || hist.Conversations[0].Title != "Something else" {
		t.Fatalf("%+v", hist.Conversations)
	}
	b, _ := json.Marshal(hist)
	if strings.Contains(string(b), "jsonl") {
		t.Fatalf("paths must stay in the daemon: %s", b)
	}
	if all, err := r2.History(ctx, w.SessionID, ""); err != nil || len(all.Tasks) != 2 {
		t.Fatalf("%+v %v", all, err)
	}

	// The old conversation can still be read, and only the agent's own.
	q := TranscriptQuery{Past: "one", Before: -1, After: -1}
	p, err := r.Transcript(ctx, w.SessionID, w.ID, q)
	if err != nil || p.Conversation != "one" || len(p.Items) != 4 {
		t.Fatalf("%+v %v", p, err)
	}
	for _, bad := range []string{"nope", one, `..\one`} {
		q.Past = bad
		if _, err := r.Transcript(ctx, w.SessionID, w.ID, q); !errors.Is(err, errs.NotFound) {
			t.Fatalf("%q: %v", bad, err)
		}
	}
	if _, err := r.Transcript(ctx, o.SessionID, o.ID, TranscriptQuery{Past: "one", Before: -1, After: -1}); !errors.Is(err, errs.NotFound) {
		t.Fatalf("another agent's: %v", err)
	}
	// A stored path outside the transcript folders is never opened.
	r.d.Transcripts = transcript.Dirs{t.TempDir()}
	if _, err := r.Transcript(ctx, w.SessionID, w.ID, TranscriptQuery{Past: "one", Before: -1, After: -1}); !errors.Is(err, errs.Forbidden) {
		t.Fatalf("outside: %v", err)
	}
}

func TestChecksAreNotedOnTheTask(t *testing.T) {
	r, f, c, dir, o, key := duo(t, nil)
	h, _ := r.Ask(ctx, o.ID, key, "worker", "Task one")
	w, _ := r.d.Store.GetAgent(ctx, h.To)
	path := filepath.Join(dir, "one.jsonl")
	report(t, r, c, w, "one", path, agent.Registered)
	typed(t, f, w, "Task one")
	report(t, r, c, w, "one", path, agent.Prompted)
	r.NoteCheck(ctx, w.ID, false, "go test", "boom")
	if got, _ := r.handoffByID(ctx, h.Session, h.ID); got.Verified != VerifyFailed || got.VerifyNote != "boom" {
		t.Fatalf("%+v", got)
	}
	r.NoteCheck(ctx, w.ID, true, "go test", "")
	report(t, r, c, w, "one", path, agent.TurnDone)
	if got, _ := r.handoffByID(ctx, h.Session, h.ID); got.State != HandDone || got.Verified != VerifyPassed || got.VerifyNote != "" {
		t.Fatalf("%+v", got)
	}
	// The project has no checks: that is never called verified.
	if _, err := r.VerifyMember(ctx, o.ID, key, h.ID); err == nil {
		t.Fatal("nothing to verify with")
	}
	if _, err := r.VerifyMember(ctx, w.ID, keyOf(t, f, w), h.ID); !errors.Is(err, errs.Forbidden) {
		t.Fatalf("by its own worker: %v", err)
	}
}

func TestQuietAgent(t *testing.T) {
	r, _, c, dir, o, _ := duo(t, nil)
	path := filepath.Join(dir, "o.jsonl")
	report(t, r, c, o, "o", path, agent.Registered, agent.Prompted)
	look := func(d time.Duration) int64 {
		t.Helper()
		for end := c.t.Add(d); c.t.Before(end); {
			c.t = c.t.Add(30 * time.Second)
			if err := r.Reconcile(ctx); err != nil {
				t.Fatal(err)
			}
		}
		return agentOf(t, r, o.SessionID, o.ID).QuietSince
	}
	if s := look(9 * time.Minute); s != 0 {
		t.Fatalf("too early: %d", s)
	}
	if s := look(3 * time.Minute); s == 0 {
		t.Fatal("not noticed")
	}
	// Its log grows: it is alive.
	say(t, path, c.t, "still here")
	os.Chtimes(path, c.t, c.t)
	if s := look(time.Minute); s != 0 {
		t.Fatal("still quiet")
	}
	// A long command isn't suspicious for longer.
	r.waitingCmd.Store(o.ID, "npm test")
	if s := look(20 * time.Minute); s != 0 {
		t.Fatal("a command may be quiet")
	}
	r.waitingCmd.Delete(o.ID)
	// Neither is the computer sleeping.
	report(t, r, c, o, "o", path, agent.Prompted)
	c.t = c.t.Add(8 * time.Hour)
	if s := look(5 * time.Minute); s != 0 {
		t.Fatal("it was asleep")
	}
	if s := look(6 * time.Minute); s == 0 {
		t.Fatal("not noticed after waking up")
	}
	report(t, r, c, o, "o", path, agent.TurnDone)
	if s := look(time.Minute); s != 0 {
		t.Fatal("it is done")
	}
}

func TestMergeQueue(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node not installed")
	}
	r, _, _, _, _, _ := duo(t, nil)
	repo := t.TempDir()
	t.Cleanup(func() {
		filepath.WalkDir(repo, func(p string, _ fs.DirEntry, err error) error {
			if err == nil {
				os.Chmod(p, 0o777)
			}
			return nil
		})
	})
	git := func(dir string, args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	put := func(dir, name, text string) {
		t.Helper()
		os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755)
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git(repo, "init", "-q", "-b", "main")
	git(repo, "config", "user.name", "t")
	git(repo, "config", "user.email", "t@example.com")
	put(repo, ".gitignore", ".tofu/worktrees/\n")
	// Passes with a.txt or b.txt, not with both.
	put(repo, ".tofu/checks/both.mjs", "import fs from 'fs'\nif (fs.existsSync('a.txt') && fs.existsSync('b.txt')) { console.log('a and b clash'); process.exit(1) }\n")
	git(repo, "add", "-A")
	git(repo, "commit", "-qm", "start")
	proj := store.Project{ID: "repo", Root: repo, VCS: "git", Source: store.SourceAPI}
	if err := r.d.Store.UpsertProject(ctx, proj); err != nil {
		t.Fatal(err)
	}
	dirs := map[string]string{}
	for _, n := range []string{"a", "b", "c"} {
		dirs[n] = filepath.Join(repo, ".tofu", "worktrees", n)
		git(repo, "worktree", "add", "-q", "-b", "tofu/"+n, dirs[n])
		put(dirs[n], n+".txt", n)
		git(dirs[n], "add", "-A")
		git(dirs[n], "commit", "-qm", n)
	}

	// All at once: they take turns, and b only fails together with a (or
	// the other way round).
	var wg sync.WaitGroup
	res := map[string]error{}
	var mu sync.Mutex
	for n := range dirs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := r.QueueMerge(ctx, "repo", n, MergeOpts{})
			mu.Lock()
			res[n] = err
			mu.Unlock()
		}()
	}
	wg.Wait()
	if res["c"] != nil || (res["a"] == nil) == (res["b"] == nil) {
		t.Fatalf("%v", res)
	}
	lost := "a"
	if res["b"] != nil {
		lost = "b"
	}
	if !errors.Is(res[lost], errs.Conflict) || !strings.Contains(res[lost].Error(), "a and b clash") {
		t.Fatalf("%v", res[lost])
	}
	if _, err := os.Stat(filepath.Join(repo, lost+".txt")); err == nil {
		t.Fatal("main was touched")
	}
	if len(r.mergesOf("repo")) != 0 || git(repo, "status", "--porcelain") != "" {
		t.Fatal("something was left behind")
	}
	// The user may insist.
	if _, err := r.QueueMerge(ctx, "repo", lost, MergeOpts{SkipChecks: true}); err != nil {
		t.Fatal(err)
	}

	// A conflict stays out of main and out of the worktree's files.
	git(repo, "rm", "-q", "a.txt")
	put(repo, "c.txt", "main's")
	git(repo, "add", "-A")
	git(repo, "commit", "-qm", "main moves")
	put(dirs["c"], "c.txt", "c's own")
	git(dirs["c"], "commit", "-qam", "c moves")
	head := git(repo, "rev-parse", "HEAD")
	if _, err := r.QueueMerge(ctx, "repo", "c", MergeOpts{}); !errors.Is(err, errs.Conflict) || !strings.Contains(err.Error(), "conflicts with main") {
		t.Fatalf("%v", err)
	}
	if git(repo, "rev-parse", "HEAD") != head || git(dirs["c"], "status", "--porcelain") != "" {
		t.Fatal("the conflict was left behind")
	}
	// Uncommitted work isn't checked as if it were merged.
	put(dirs["c"], "c.txt", "half done")
	if _, err := r.QueueMerge(ctx, "repo", "c", MergeOpts{}); !errors.Is(err, errs.Conflict) || !strings.Contains(err.Error(), "uncommitted") {
		t.Fatalf("%v", err)
	}
	if _, err := r.QueueMerge(ctx, "repo", "../x", MergeOpts{}); !errors.Is(err, errs.BadRequest) {
		t.Fatalf("%v", err)
	}
}

func TestMergeQueueGivesUpItsPlace(t *testing.T) {
	r, _, _, _ := setup(t)
	first, err := r.enterQueue(ctx, "proj", "one")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.enterQueue(ctx, "proj", "one"); !errors.Is(err, errs.Conflict) {
		t.Fatalf("twice: %v", err)
	}
	gone, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { _, err := r.enterQueue(gone, "proj", "two"); done <- err }()
	for len(r.mergesOf("proj")) < 2 {
		time.Sleep(time.Millisecond)
	}
	cancel()
	if err := <-done; err == nil {
		t.Fatal("it didn't stop waiting")
	}
	r.leaveQueue(ctx, "proj", first)
	if _, err := r.enterQueue(ctx, "proj", "three"); err != nil {
		t.Fatal(err)
	}
}
