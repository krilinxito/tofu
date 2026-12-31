package agent

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

func sample(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "samples", filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func types(b Batch) []Type {
	var ts []Type
	for _, e := range b.Events {
		ts = append(ts, e.Type)
	}
	return ts
}

func TestFixtures(t *testing.T) {
	for _, c := range []struct {
		file, kind, source string
		want               []Type
	}{
		{"claude/SessionStart.json", "claude", SourceHook, []Type{Registered}},
		{"claude/UserPromptSubmit.json", "claude", SourceHook, []Type{Prompted}},
		{"claude/PermissionRequest.json", "claude", SourceHook, []Type{Waiting}},
		{"claude/PostToolUse.json", "claude", SourceHook, []Type{Resolved}},
		{"claude/PreToolUse.json", "claude", SourceHook, []Type{Busy, ToolStarted}},
		{"claude/Notification.json", "claude", SourceHook, []Type{Waiting}},
		{"claude/Stop.json", "claude", SourceHook, []Type{TurnDone}},
		{"claude/Interrupt.json", "claude", SourceHook, []Type{Interrupted}},
		{"claude/SubagentStart.json", "claude", SourceHook, []Type{SubStarted}},
		{"claude/SubagentStop-subagent.json", "claude", SourceHook, []Type{SubStopped}},
		{"claude/SessionEnd.json", "claude", SourceHook, []Type{Closed}},
		{"claude/statusline.json", "claude", SourceStatusline, []Type{Registered, Activity}},
		{"agy/SessionStart.json", "agy", SourceHook, []Type{Registered}},
		{"agy/SessionStart-subagent.json", "agy", SourceHook, nil},
		{"agy/statusline-idle.json", "agy", SourceStatusline, []Type{Snapshot}},
	} {
		b, err := Parse(c.kind, c.source, sample(t, c.file))
		if err != nil || !reflect.DeepEqual(types(b), c.want) {
			t.Errorf("%s: %v %v, want %v", c.file, types(b), err, c.want)
		}
		if len(c.want) > 0 && c.file != "agy/statusline-idle.json" && b.Conversation == "" {
			t.Errorf("%s: no conversation id", c.file)
		}
	}
}

// What Claude leaves running is told apart from its subagents.
func TestClaudeBackground(t *testing.T) {
	b, err := Parse("claude", SourceHook, []byte(`{"hook_event_name":"Stop","session_id":"x","background_tasks":[
		{"id":"b1","type":"shell","status":"running","description":"Run the tests","command":"npm test"},
		{"id":"b2","type":"shell","status":"running","command":"npm run dev\nsecond line"},
		{"id":"b3","type":"shell","status":"completed","command":"ls"},
		{"id":"b4","type":"monitor","status":"running"},
		{"id":"s1","type":"subagent","status":"running","agent_type":"Explore"}]}`))
	if err != nil || len(b.Events) != 1 {
		t.Fatal(b, err)
	}
	e := b.Events[0]
	if want := []string{"Run the tests", "npm run dev", "monitor"}; !reflect.DeepEqual(e.Background, want) || len(e.Subs) != 1 {
		t.Fatalf("%q, want %q; %+v", e.Background, want, e.Subs)
	}
	if b, _ = Parse("claude", SourceHook, sample(t, "claude/PreToolUse-subagent.json")); slices.Contains(types(b), Busy) {
		t.Fatal("a subagent's tool isn't its agent's")
	}
}

func TestClaudeDetails(t *testing.T) {
	b, _ := Parse("claude", SourceHook, sample(t, "claude/PermissionRequest-subagent.json"))
	if e := b.Events[0]; e.Owner != "aa21c05d276bc2e10" || e.Key != "PowerShell" {
		t.Errorf("%+v", e)
	}
	b, _ = Parse("claude", SourceHook, sample(t, "claude/Stop-background.json"))
	if s := b.Events[0].Subs; len(s) != 1 || s[0].Type != "Explore" || s[0].Description != "count lines" || s[0].Transcript == "" {
		t.Errorf("%+v", s)
	}
	b, _ = Parse("claude", SourceStatusline, sample(t, "claude/statusline.json"))
	if b.Events[1].Marker != 2249 || b.Window != 1_000_000 || b.Model != "Haiku 5.5" || b.Effort != "medium" {
		t.Errorf("%+v %d", b.Events, b.Window)
	}
	for _, odd := range []string{`{}`, `{"context_window":{"context_window_size":"big"}}`, `{"context_window":{"context_window_size":-5}}`} {
		if b, _ := Parse("claude", SourceStatusline, []byte(odd)); b.Window != 0 {
			t.Errorf("%s: %d", odd, b.Window)
		}
	}
	// Built from the docs; not captured from a real run.
	b, _ = Parse("claude", SourceHook, []byte(`{"hook_event_name":"StopFailure","session_id":"x","error":"rate_limit"}`))
	if b.Events[0].Type != Failed {
		t.Errorf("%+v", b.Events)
	}
	b, _ = Parse("claude", SourceHook, []byte(`{"hook_event_name":"StopFailure","session_id":"x","error":"authentication_failed"}`))
	if b.Events[0].Type != AuthNeeded {
		t.Errorf("%+v", b.Events)
	}
	b, _ = Parse("claude", SourceHook, []byte(`{"hook_event_name":"SessionStart","session_id":"y","source":"clear"}`))
	if !b.Switch || len(b.Events) != 1 {
		t.Errorf("%+v", b)
	}
	b, _ = Parse("claude", SourceHook, []byte(`{"hook_event_name":"SessionStart","session_id":"y","source":"compact"}`))
	if len(b.Events) != 0 {
		t.Errorf("compact must not change the state: %+v", b)
	}
}

func TestClaudeSubDescription(t *testing.T) {
	dir := t.TempDir()
	parent := filepath.Join(dir, "conv.jsonl")
	os.MkdirAll(filepath.Join(dir, "conv", "subagents"), 0o755)
	os.WriteFile(filepath.Join(dir, "conv", "subagents", "agent-a1.meta.json"), sample(t, "claude/subagent.meta.json"), 0o644)
	if s := claudeSub(parent, "a1", "Explore", ""); s.Description != "count lines" {
		t.Errorf("%+v", s)
	}
	if s := claudeSub(parent, `..\..\x`, "Explore", ""); s.Transcript != "" || s.Description != "" {
		t.Errorf("bad id must not become a path: %+v", s)
	}
}

func TestAgyDetails(t *testing.T) {
	b, _ := Parse("agy", SourceStatusline, sample(t, "agy/statusline-tool_use-confirm.json"))
	if e := b.Events[0]; !e.Confirm || e.State != StateWorking || !e.ToolUse {
		t.Errorf("%+v", e)
	}
	b, _ = Parse("agy", SourceStatusline, sample(t, "agy/statusline-working-subagent.json"))
	if s := b.Events[0].Subs; len(s) != 1 || s[0].Type != "research" || s[0].Done || s[0].ID == "" {
		t.Errorf("%+v", s)
	}
	if b.Window != 1_048_576 || b.Model != "Gemini 4 Carbon (Low)" || b.Effort != "low" {
		t.Errorf("window %d, model %q %q", b.Window, b.Model, b.Effort)
	}
	b, _ = Parse("agy", SourceStatusline, []byte(`{"agent_state":"idle","pending_input_count":2}`))
	if e := b.Events[0]; e.Confirm || e.State != StateIdle {
		t.Errorf("queued messages don't need the user: %+v", e)
	}
}

// Bad or surprising input must never panic.
func TestLoose(t *testing.T) {
	for _, kind := range []string{"claude", "agy"} {
		for _, src := range []string{SourceHook, SourceStatusline} {
			for _, in := range []string{
				`{}`, `null`, `{"hook_event_name":7,"agent_id":[1],"cost":"x"}`, `{"hook_event_name":"Nope"}`,
				`{"hook_event_name":"Stop","background_tasks":"x"}`, `{"hook_event_name":"Stop","background_tasks":[1,null]}`,
				`{"agent_state":{},"subagents":[null,{"name":1}]}`,
			} {
				if _, err := Parse(kind, src, []byte(in)); err != nil {
					t.Errorf("%s/%s %s: %v", kind, src, in, err)
				}
			}
			if _, err := Parse(kind, src, []byte(`{"a":`)); err == nil {
				t.Errorf("%s/%s accepted broken JSON", kind, src)
			}
		}
	}
	if _, err := Parse("shell", SourceHook, []byte(`{}`)); err == nil {
		t.Error("shell has no adapter")
	}
}
