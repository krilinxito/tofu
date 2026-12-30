package session

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/agent"
	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/mux"
	"github.com/krilinxito/tofu/daemon/internal/store"
	"github.com/krilinxito/tofu/daemon/internal/transcript"
)

func fastKeys(t *testing.T) {
	old := []time.Duration{enterDelay, screenPoll, screenWait, answerDelay, transcriptPoll, trustSteady}
	enterDelay, screenPoll, screenWait, answerDelay, transcriptPoll = 0, time.Millisecond, 60*time.Millisecond, time.Millisecond, time.Millisecond
	trustSteady = 20 * time.Millisecond
	t.Cleanup(func() {
		enterDelay, screenPoll, screenWait, answerDelay, transcriptPoll, trustSteady = old[0], old[1], old[2], old[3], old[4], old[5]
	})
}

// menu is a screen that behaves like the agents' dialogs: arrows move the
// cursor, Space toggles, Enter and Escape close it.
func menu(title string, multi bool, options ...string) func([]string) string {
	return func(input []string) string {
		cur, checked := 0, map[int]bool{}
		for _, in := range input {
			switch in {
			case "key:Down":
				cur = min(cur+1, len(options)-1)
			case "key:Up":
				cur = max(cur-1, 0)
			case "key:Space":
				checked[cur] = !checked[cur]
			case "key:Enter", "key:Escape":
				return "❯ \n"
			}
		}
		b := strings.Repeat("─", 60) + "\n " + title + "\n"
		for i, o := range options {
			mark, box := "  ", ""
			if i == cur {
				mark = "❯ "
			}
			if multi {
				box = map[bool]string{true: "[✔] ", false: "[ ] "}[checked[i]]
			}
			b += " " + mark + string(rune('1'+i)) + ". " + box + o + "\n"
		}
		return b + "\n enter to select · esc to cancel\n"
	}
}

func dialogSetup(t *testing.T, kind string) (*Registry, *mux.Fake, store.Agent) {
	fastKeys(t)
	r, f, _, _ := setup(t)
	_, get := newAgent(t, r, kind)
	return r, f, get()
}

func TestAnswer(t *testing.T) {
	r, f, a := dialogSetup(t, "claude")
	f.Draw(a.MuxSession, menu("Proceed?", false, "Yes", "Always", "No"))
	p, err := r.Prompt(ctx, a.SessionID, a.ID)
	if err != nil || p == nil || p.Title != "Proceed?" || len(p.Options) != 3 {
		t.Fatalf("%+v %v", p, err)
	}
	if next, err := r.Answer(ctx, a.SessionID, a.ID, Answer{ID: p.ID, Option: 2}); err != nil || next != nil {
		t.Fatalf("%+v %v", next, err)
	}
	if got := inputs(f, a); !reflect.DeepEqual(got, []string{"key:Down", "key:Down", "key:Enter"}) {
		t.Fatalf("%v", got)
	}
	// Tapping twice must not answer whatever comes next.
	if _, err := r.Answer(ctx, a.SessionID, a.ID, Answer{ID: p.ID, Option: 0}); !errors.Is(err, errs.Conflict) {
		t.Fatalf("second answer: %v", err)
	}
}

func inputs(f *mux.Fake, a store.Agent) []string {
	p, _ := f.Get(a.MuxSession)
	return p.Input
}

// The dialog is replaced by another one between the user's tap and the
// keys: nothing may be confirmed.
func TestAnswerRace(t *testing.T) {
	r, f, a := dialogSetup(t, "claude")
	first, other := menu("Run ls?", false, "Yes", "No"), menu("Delete everything?", false, "Yes", "No")
	f.Draw(a.MuxSession, func(in []string) string {
		if len(in) > 0 {
			return other(in)
		}
		return first(in)
	})
	p, _ := r.Prompt(ctx, a.SessionID, a.ID)
	if _, err := r.Answer(ctx, a.SessionID, a.ID, Answer{ID: p.ID, Option: 1}); !errors.Is(err, errs.Conflict) {
		t.Fatal(err)
	}
	for _, in := range inputs(f, a) {
		if in == "key:Enter" {
			t.Fatal("confirmed a dialog the user never saw")
		}
	}
	// Nor if the cursor doesn't get there.
	f.Draw(a.MuxSession, func([]string) string { return first(nil) })
	if _, err := r.Answer(ctx, a.SessionID, a.ID, Answer{ID: p.ID, Option: 1}); !errors.Is(err, errs.Conflict) {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(inputs(f, a), " "), "Enter") {
		t.Fatal("Enter on the wrong option")
	}
	for _, bad := range []Answer{{ID: p.ID, Option: 9}, {ID: p.ID, Option: -1}, {ID: p.ID, Submit: true}} {
		if _, err := r.Answer(ctx, a.SessionID, a.ID, bad); !errors.Is(err, errs.BadRequest) {
			t.Fatalf("%+v: %v", bad, err)
		}
	}
}

func TestAnswerCheckboxesAndText(t *testing.T) {
	r, f, a := dialogSetup(t, "claude")
	f.Draw(a.MuxSession, menu("Which?", true, "Apple", "Pear"))
	p, _ := r.Prompt(ctx, a.SessionID, a.ID)
	if p.Submit != "select" {
		t.Fatalf("submit %q", p.Submit)
	}
	next, err := r.Answer(ctx, a.SessionID, a.ID, Answer{ID: p.ID, Option: 1})
	if err != nil || next == nil || !next.Options[1].Checked || next.ID == p.ID {
		t.Fatalf("%+v %v", next, err)
	}
	if next, err = r.Answer(ctx, a.SessionID, a.ID, Answer{ID: next.ID, Submit: true}); err != nil || next != nil {
		t.Fatalf("%+v %v", next, err)
	}
	if got := inputs(f, a); !reflect.DeepEqual(got, []string{"key:Down", "key:Space", "key:Up", "key:Enter"}) {
		t.Fatalf("%v", got)
	}

	for kind, want := range map[string][]string{
		"claude": {"key:Down", "text:green tea", "key:Enter"},
		"agy":    {"key:Down", "key:Enter", "text:green tea", "key:Enter"},
	} {
		r, f, a := dialogSetup(t, kind)
		f.Draw(a.MuxSession, menu("Drink?", false, "Tea", "Type something else"))
		p, _ := r.Prompt(ctx, a.SessionID, a.ID)
		if _, err := r.Answer(ctx, a.SessionID, a.ID, Answer{ID: p.ID, Option: 1}); !errors.Is(err, errs.BadRequest) {
			t.Fatalf("empty text: %v", err)
		}
		if _, err := r.Answer(ctx, a.SessionID, a.ID, Answer{ID: p.ID, Option: 1, Text: " green\ntea "}); err != nil {
			t.Fatal(err)
		}
		if got := inputs(f, a); !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: %v", kind, got)
		}
	}
}

func TestMessage(t *testing.T) {
	r, f, a := dialogSetup(t, "claude")
	long := strings.Repeat("ñ", typeChunk/2) + "abc"
	if err := r.Input(ctx, a.SessionID, a.ID, "one\r\n\n"+long+"\nsee @notes.txt", true); err != nil {
		t.Fatal(err)
	}
	want := []string{"text:one", "key:C-j", "key:C-j", "text:" + strings.Repeat("ñ", typeChunk/2), "text:abc", "key:C-j", "text:see @notes.txt ", "key:Enter"}
	if got := inputs(f, a); !reflect.DeepEqual(got, want) {
		t.Fatalf("%q", got)
	}
	// A dialog would take the text as an answer.
	f.Draw(a.MuxSession, func([]string) string { return menu("Proceed?", false, "Yes", "No")(nil) })
	if err := r.Input(ctx, a.SessionID, a.ID, "1", true); !errors.Is(err, errs.Conflict) {
		t.Fatalf("message into a dialog: %v", err)
	}
	for _, bad := range []string{"a\x1b[A", "a\x03", strings.Repeat("x", maxMessage+1)} {
		if err := r.Input(ctx, a.SessionID, a.ID, bad, true); !errors.Is(err, errs.BadRequest) {
			t.Fatalf("%.10q: %v", bad, err)
		}
	}
	if got := inputs(f, a); len(got) != len(want) {
		t.Fatalf("typed something: %q", got[len(want):])
	}
}

// Agents report nothing before the user trusts the folder.
func TestStartupDialog(t *testing.T) {
	r, f, _, c := setup(t)
	_, get := newAgent(t, r, "claude")
	a := get()
	tick := func(want string) {
		t.Helper()
		if err := r.Reconcile(ctx); err != nil {
			t.Fatal(err)
		}
		if got := get().State; got != want {
			t.Fatalf("state %s, want %s", got, want)
		}
	}
	tick(StateStarting)
	f.Draw(a.MuxSession, menu("Trust this folder?", false, "No, exit", "Yes"))
	tick(StateNeedsInput)
	c.t = c.t.Add(time.Hour) // still waiting
	tick(StateNeedsInput)
	f.Draw(a.MuxSession, func([]string) string { return "welcome" })
	tick(StateStarting)
	r.Observe(ctx, a.ID, "claude", c.t, agent.Batch{Conversation: "c1", Events: []agent.Event{{Type: agent.Registered}}})
	tick(StateIdle)
}

// agy reports "using a tool" while it asks a question with ask_question.
func TestAgyQuestion(t *testing.T) {
	r, f, _, c := setup(t)
	_, get := newAgent(t, r, "agy")
	a := get()
	report := func(s agent.State) {
		c.t = c.t.Add(time.Second)
		r.Observe(ctx, a.ID, "agy", c.t, agent.Batch{Conversation: "c1", Switch: true, Events: []agent.Event{{Type: agent.Snapshot, State: s}}})
		r.Reconcile(ctx)
	}
	var got []string
	step := func(s agent.State) { report(s); got = append(got, get().State) }
	step(agent.StateWorking)
	f.Draw(a.MuxSession, menu("Tea?", false, "Yes", "No"))
	step(agent.StateWorking)
	r.Observe(ctx, a.ID, "agy", c.t.Add(time.Millisecond), agent.Batch{Conversation: "c1", Events: []agent.Event{{Type: agent.Snapshot, State: agent.StateWorking}}})
	got = append(got, get().State) // another report doesn't hide the question
	f.Draw(a.MuxSession, func([]string) string { return "thinking" })
	step(agent.StateWorking)
	step(agent.StateIdle)
	if want := []string{StateWorking, StateNeedsInput, StateNeedsInput, StateWorking, StateIdle}; !reflect.DeepEqual(got, want) || !get().Attention {
		t.Fatalf("%v", got)
	}

	fastKeys(t)
	r.Input(ctx, a.SessionID, a.ID, "“sí” — ya…", true)
	if got := inputs(f, a); got[0] != `text:"sí" - ya...` {
		t.Fatalf("%q", got)
	}
}

func TestResume(t *testing.T) {
	r, f, st, c := setup(t)
	_, get := newAgent(t, r, "claude")
	a := get()
	resume := func() error { _, err := r.Resume(ctx, a.SessionID, a.ID); return err }
	if err := resume(); !errors.Is(err, errs.Conflict) {
		t.Fatalf("running agent: %v", err)
	}
	conv := "0f9b0a52-31f5-4e0c-9b62-000000000001"
	r.Observe(ctx, a.ID, "claude", c.t, agent.Batch{Conversation: conv, Transcript: `C:\t.jsonl`, Events: []agent.Event{{Type: agent.Prompted}}})
	r.KillAgent(ctx, a.SessionID, a.ID)
	if a = get(); !a.Resumable || a.EndedAt == 0 {
		t.Fatalf("%+v", a)
	}
	if err := resume(); err != nil {
		t.Fatal(err)
	}
	b := get()
	p, ok := f.Get(a.MuxSession)
	if !ok || p.Opts.Command != "claude"+claudeAllowed("")+" --resume "+conv || p.Opts.Env["TOFU_AGENT_ID"] != a.ID || p.Opts.Cwd != a.Cwd {
		t.Fatalf("%+v", p.Opts)
	}
	if b.ID != a.ID || b.EndedAt != 0 || b.State != StateStarting || b.Resumable || b.Conversation != conv {
		t.Fatalf("%+v", b)
	}
	if v, _ := r.Get(ctx, a.SessionID); v.EndedAt != 0 {
		t.Fatal("the session must be live again")
	}
	if err := r.Reconcile(ctx); err != nil || get().EndedAt != 0 {
		t.Fatal("reconcile ended a resumed agent", err)
	}

	// The conversation is open elsewhere.
	r.KillAgent(ctx, a.SessionID, a.ID)
	id2, _ := newAgent(t, r, "claude")
	r.Observe(ctx, id2, "claude", c.t, agent.Batch{Conversation: conv, Transcript: "x", Events: []agent.Event{{Type: agent.Registered}}})
	if err := resume(); !errors.Is(err, errs.Conflict) {
		t.Fatalf("already open: %v", err)
	}

	// Ids reach a command line, so odd ones are refused.
	for _, bad := range []string{"", "x; rm -rf ~", "--dangerous-flag", "$(id)-0000"} {
		x, _ := st.GetAgent(ctx, a.ID)
		x.Conversation = bad
		st.UpdateAgent(ctx, x)
		if err := resume(); !errors.Is(err, errs.Conflict) || get().Resumable {
			t.Fatalf("%q: %v", bad, err)
		}
	}
}

func TestTranscriptQueries(t *testing.T) {
	fastKeys(t)
	r, _, st, c := setup(t)
	dir := t.TempDir()
	r.d.Transcripts = transcript.Dirs{dir}
	_, get := newAgent(t, r, "claude")
	a := get()
	read := func(q TranscriptQuery) TranscriptPage {
		t.Helper()
		p, err := r.Transcript(ctx, a.SessionID, a.ID, q)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	line := func(s string) string { return `{"type":"user","message":{"content":"` + s + `"}}` + "\n" }
	write := func(name, s string) string {
		p := filepath.Join(dir, name)
		f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		f.WriteString(s)
		return p
	}
	link := func(conv, path string) {
		r.Observe(ctx, a.ID, "claude", c.t, agent.Batch{Conversation: conv, Transcript: path, Switch: true, Events: []agent.Event{{Type: agent.Registered}}})
	}

	if p := read(TranscriptQuery{Before: -1, After: -1}); p.Conversation != "" || p.Items == nil || len(p.Items) != 0 {
		t.Fatalf("no conversation yet: %+v", p)
	}
	link("c1", filepath.Join(dir, "one.jsonl")) // reported before it exists
	if p := read(TranscriptQuery{Before: -1, After: 0}); p.Conversation != "" {
		t.Fatalf("no file yet: %+v", p)
	}
	write("one.jsonl", line("a")+line("b"))
	p := read(TranscriptQuery{Before: -1, After: -1})
	if p.Conversation != "c1" || len(p.Items) != 2 || p.Start != 0 || p.Reset {
		t.Fatalf("%+v", p)
	}

	// A long poll ends when something is written, not before.
	go func() { time.Sleep(30 * time.Millisecond); write("one.jsonl", `{"type":"mode"}`+"\n"+line("c")) }()
	q := TranscriptQuery{Conversation: "c1", Before: -1, After: p.End, Wait: 10 * time.Second}
	if p = read(q); len(p.Items) != 1 || p.Items[0].Text != "c" || p.Reset {
		t.Fatalf("%+v", p)
	}
	q.After, q.Wait = p.End, 5*time.Millisecond
	if p = read(q); len(p.Items) != 0 || p.End != q.After {
		t.Fatalf("%+v", p)
	}

	// /clear: another conversation, so the client starts over.
	link("c2", write("two.jsonl", line("new")))
	if p = read(q); !p.Reset || p.Conversation != "c2" || len(p.Items) != 1 || p.Items[0].Text != "new" {
		t.Fatalf("%+v", p)
	}

	// Subagents have their own file.
	st.PutSubagent(ctx, store.Subagent{AgentID: a.ID, ID: "s1", State: StateWorking, Transcript: write("sub.jsonl", `{"isSidechain":true,`+line("task")[1:])})
	if p = read(TranscriptQuery{Sub: "s1", Before: -1, After: -1}); len(p.Items) != 1 || p.Conversation != "s1" {
		t.Fatalf("%+v", p)
	}
	if _, err := r.Transcript(ctx, a.SessionID, a.ID, TranscriptQuery{Sub: "nope", Before: -1, After: -1}); !errors.Is(err, errs.NotFound) {
		t.Fatal(err)
	}

	// A report can't make Tofu read another file.
	outside := filepath.Join(t.TempDir(), "x.jsonl")
	os.WriteFile(outside, []byte(line("secret")), 0o600)
	link("c3", outside)
	if _, err := r.Transcript(ctx, a.SessionID, a.ID, TranscriptQuery{Before: -1, After: -1}); !errors.Is(err, errs.Forbidden) {
		t.Fatal(err)
	}
}

func TestAgySubTranscript(t *testing.T) {
	brain := t.TempDir()
	conv := "00000000-0000-4000-8000-000000000008"
	dir := filepath.Join(brain, conv, ".system_generated")
	os.MkdirAll(filepath.Join(dir, "subagents"), 0o755)
	for id, step := range map[string]string{"aaaa": "45", "bbbb": "6"} { // the folder isn't in order
		os.WriteFile(filepath.Join(dir, "subagents", id+".json"), []byte(`{"conversationId":"`+id+`","spawnStepIndex":`+step+`}`), 0o600)
	}
	parent := filepath.Join(dir, "logs", "transcript_full.jsonl")
	want := filepath.Join(brain, "bbbb", ".system_generated", "logs", "transcript_full.jsonl")
	if got := agent.AgySubTranscript(parent, conv+"/0"); got != want {
		t.Errorf("%s", got)
	}
	for _, id := range []string{conv + "/2", conv + "/-1", conv, ""} {
		if got := agent.AgySubTranscript(parent, id); got != "" {
			t.Errorf("%q: %s", id, got)
		}
	}
}
