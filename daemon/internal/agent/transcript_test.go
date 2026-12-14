package agent

import (
	"bytes"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func brief(it Item) string {
	s := it.Kind
	if it.Error {
		s += "!"
	}
	if it.Tool != nil {
		return fmt.Sprintf("%s %s %q", s, it.Tool.Kind, it.Tool.Title)
	}
	return fmt.Sprintf("%s %.40q", s, it.Text)
}

func parseAll(t *testing.T, file, kind string, o LineOpts) (items []Item, out []string) {
	t.Helper()
	for _, l := range bytes.Split(sample(t, file), []byte("\n")) {
		for _, it := range ParseLine(kind, l, o) {
			items, out = append(items, it), append(out, brief(it))
		}
	}
	return items, out
}

func TestTranscripts(t *testing.T) {
	cwd := `C:\Users\you\code\demo`
	for _, c := range []struct {
		file, kind string
		sub        bool
		want       []string
	}{
		{"claude/transcript.jsonl", "claude", false, []string{
			`user "Run this bash command exactly: touch per"`,
			`tool run "Create empty file permtest.txt"`,
			`result "(Bash completed with no output)"`,
			"text \"I ran `touch permtest.txt`. It finished \"",
			`user "Use the Agent tool with the Explore suba"`,
			`tool agent "count lines"`,
			`result "Async agent launched successfully. (This"`,
			`text "I launched the Explore subagent with the"`,
			`note "Agent \"count lines\" finished"`,
			"text \"`notes.txt` has 2 lines. The Explore age\"",
			`user "Use the AskUserQuestion tool to ask me w"`,
			`tool ask ""`,
			`result "Your questions have been answered: \"Do y"`,
			`text "You prefer coffee."`,
			`user "Write a 600 word story about a cat made "`,
			`text "Mochi was born on a Tuesday in the back "`,
			`note "Interrupted"`,
		}},
		{"claude/transcript-subagent.jsonl", "claude", true, []string{
			`user "Count the lines of the file notes.txt in"`,
			`tool run "Count lines in notes.txt in the working directory"`,
			`result "EXISTS: C:\\Users\\you\\code\\demo\\notes.txt"`,
			`text "The file exists and has **2 lines**.\n\nCo"`,
		}},
		{"agy/transcript.jsonl", "agy", false, []string{
			`user "Run this shell command exactly: touch ag"`,
			`tool run "Run touch agyperm.txt"`,
			`result "Command exited with code 0.\n\nNo output f"`,
			"text \"Ran `touch agyperm.txt` — exited with co\"",
			`user "Launch one subagent (invoke_subagent) to"`,
			`tool agent "Line Counter"`,
			`result "Created the following subagent:\n{\n  \"con"`,
			`text "Launched a [Line Counter](conversation:/"`,
			`user "Write a 600 word story about a cat made "`,
			`text "In the steam-softened back room of Maste"`,
			`note "Interrupted"`,
		}},
		{"agy/transcript-subagent.jsonl", "agy", true, []string{
			"user \"Count the number of lines in `C:\\\\Users\\\\y\"",
			`tool read "notes.txt"`,
			`result "Showing lines 1-2 of 2\n1: alpha\r\n2: beta"`,
			`tool run "Count lines in notes.txt"`,
			`result "Command exited with code 0.\n\nCommand out"`,
			"tool other \"`C:\\\\Users\\\\you\\\\code\\\\demo\\\\notes.txt` contains exactly **2** lines (`alpha` and `beta`, 2 newline characters).\"",
			`result "Message sent to \"00000000-0000-4000-8000"`,
			`text "Done. Reported the line count (2 lines) "`,
		}},
	} {
		items, got := parseAll(t, c.file, c.kind, LineOpts{Cwd: cwd, Sub: c.sub})
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n%s", c.file, strings.Join(got, "\n"))
		}
		// Every call finds its result, and the other way round.
		calls := map[string]bool{}
		for _, it := range items {
			if it.Kind == ItemTool {
				calls[it.Ref] = true
			} else if it.Kind == ItemResult && !calls[it.Ref] {
				t.Errorf("%s: result %q without a call", c.file, it.Ref)
			}
			if it.At == 0 {
				t.Errorf("%s: %s has no time", c.file, brief(it))
			}
		}
	}
}

// Shapes seen in real transcripts that the fixtures don't have.
func TestClaudeSaid(t *testing.T) {
	user := func(content string) string { return `{"type":"user","message":{"content":` + content + `}}` }
	for _, c := range []struct {
		line string
		want []string
	}{
		{user(`"\n\n<pasted_content id=\"43dd\">\nline one\nline two\n</pasted_content id=\"43dd\">\n"`), []string{`user "line one\nline two"`}},
		{user(`"<command-name>/model</command-name>\n<command-message>model</command-message>\n<command-args>opus</command-args>"`), []string{`user "/model opus"`}},
		{user(`"<local-command-stdout>Set model to \u001b[1mOpus\u001b[22m</local-command-stdout>"`), []string{`note "Set model to Opus"`}},
		{user(`"<local-command-stdout></local-command-stdout>"`), nil},
		{user(`"<bash-input>ls</bash-input>"`), []string{`user "! ls"`}},
		{user(`"<bash-stdout>a.txt</bash-stdout><bash-stderr></bash-stderr>"`), []string{`note "a.txt"`}},
		{user(`"<system-reminder>\nsecret\n</system-reminder>"`), nil},
		{user(`[{"type":"text","text":"look"},{"type":"image","source":{}}]`), []string{`user "look"`}},
		{user(`[{"type":"tool_result","tool_use_id":"t","is_error":true,"content":"The user doesn't want to proceed with this tool use. The tool use was rejected"}]`), []string{`result! "You said no"`}},
		{user(`[{"type":"tool_result","tool_use_id":"t","is_error":true,"content":"<tool_use_error>File does not exist.</tool_use_error>"}]`), []string{`result! "File does not exist."`}},
		{`{"type":"user","isMeta":true,"message":{"content":"hidden"}}`, nil},
		{`{"type":"user","isSidechain":true,"message":{"content":"hidden"}}`, nil},
		{`{"type":"attachment","attachment":{"type":"queued_command","prompt":"sigue","origin":{"kind":"human"}}}`, []string{`user "sigue"`}},
		{`{"type":"attachment","attachment":{"type":"edited_text_file","prompt":"x"}}`, nil},
		{`{"type":"assistant","isApiErrorMessage":true,"message":{"model":"<synthetic>","content":[{"type":"text","text":"API Error: Connection lost"}]}}`, []string{`note! "API Error: Connection lost"`}},
		{`{"type":"assistant","message":{"content":[{"type":"thinking","thinking":""},{"type":"tool_use","id":"t","name":"SubagentHandback","input":{"message":"Report"}}]}}`, []string{`text "Report"`}},
		{`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t","name":"mcp__x__do","input":{"query":"cats","n":3}}]}}`, []string{`tool other "cats"`}},
		{`{"type":"system","subtype":"compact_boundary"}`, []string{`note "Conversation compacted"`}},
		{`{"type":"whatever","message":7}`, nil},
		{`{"type":"user","message":{"content":{"odd":true}}}`, nil},
		{`[1,2]`, nil},
		{`{"type":`, nil},
	} {
		var got []string
		for _, it := range ParseLine("claude", []byte(c.line), LineOpts{}) {
			got = append(got, brief(it))
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s\n got %q\nwant %q", c.line, got, c.want)
		}
	}
}

func TestAgyOtherSteps(t *testing.T) {
	for _, c := range []struct {
		line string
		want []string
	}{
		{`{"type":"GENERIC","step_index":2,"status":"ERROR","error":"permission check failed: user denied permission to run command:\nls"}`, []string{`result! "You said no"`}},
		{`{"type":"PLANNER_RESPONSE","step_index":4,"thinking":"hm","content":"ok","tool_calls":[{"name":"edit_file","args":{"Path":"a.go","Target":"\"x\"","Replacement":"y"}}]}`,
			[]string{`thinking "hm"`, `text "ok"`, `tool edit "a.go"`}},
		{`{"type":"CHECKPOINT","content":"# Resuming"}`, []string{`note "Conversation compacted"`}},
		{`{"type":"ERROR_MESSAGE","error":"The stream was interrupted."}`, []string{`note! "The stream was interrupted."`}},
		{`{"type":"NEW_THING","content":"x"}`, nil},
	} {
		var got []string
		for _, it := range ParseLine("agy", []byte(c.line), LineOpts{}) {
			got = append(got, brief(it))
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s\n got %q\nwant %q", c.line, got, c.want)
		}
	}
	its := ParseLine("agy", []byte(`{"type":"PLANNER_RESPONSE","step_index":4,"tool_calls":[{"name":"edit_file","args":{"Path":"a","Target":"\"x\"","Replacement":"y"}},{"name":"read_file","args":{"Path":"b"}}]}`), LineOpts{})
	if its[0].Ref != "step5" || its[1].Ref != "step6" || its[0].Tool.Edits[0].Old != `"x"` {
		t.Errorf("%+v %+v", its[0], its[1])
	}
}

func TestClip(t *testing.T) {
	s, cut := clipMiddle(strings.Repeat("ñ", 100)+"END", 41)
	if !cut || !strings.HasSuffix(s, "END") || strings.ContainsRune(s, '\uFFFD') {
		t.Errorf("%q", s)
	}
	if s, cut := clip("añb", 2); s != "a" || !cut {
		t.Errorf("%q %v", s, cut)
	}
}
