package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	agyRequest = regexp.MustCompile(`(?s)<USER_REQUEST>\n?(.*?)\n?</USER_REQUEST>`)
	agyMessage = regexp.MustCompile(`(?s)\[Message\].*?\bcontent=(.*?)\s*(?:</SYSTEM_MESSAGE>|$)`)
	agyTimes   = regexp.MustCompile(`^(?:(?:Created|Completed) At: [^\n]*\n?)+`)
)

// agyLine reads one step of agy's transcript. A step that calls n tools is
// followed by exactly n steps with their results, in order, so a call's ref
// is the index of the step that will hold its result.
func agyLine(f fields, o LineOpts) []Item {
	at, step := millis(f.str("created_at")), get[int](f, "step_index")
	content := f.str("content")
	switch f.str("type") {
	case "USER_INPUT":
		if m := agyRequest.FindStringSubmatch(content); m != nil {
			content = m[1]
		}
		it := textItem(ItemUser, content, at)
		it.attachAgy(f)
		if it.Text == "" && it.Images+it.Files == 0 {
			return nil
		}
		return []Item{it}
	case "PLANNER_RESPONSE":
		return agyResponse(f, o, step, at)
	case "GENERIC":
		isErr := f.str("status") == "ERROR"
		text := agyTimes.ReplaceAllString(content, "")
		if isErr {
			text = either(f.str("error"), text)
			if strings.Contains(text, "user denied permission") {
				text = refused
			}
		}
		it := resultItem(agyRef(step), text, isErr || f.str("status") == "CANCELED", at)
		it.attachAgy(f)
		return []Item{it}
	case "SYSTEM_MESSAGE":
		m := agyMessage.FindStringSubmatch(content)
		if m == nil {
			return nil
		}
		if o.Sub {
			return []Item{textItem(ItemUser, m[1], at)} // its task, from the parent
		}
		text, cut := clip(strings.TrimSpace(m[1]), maxResult)
		return []Item{{Kind: ItemNote, Text: text, Cut: cut, At: at}}
	case "CHECKPOINT":
		return []Item{{Kind: ItemNote, Text: "Conversation compacted", At: at}}
	case "ERROR_MESSAGE":
		it := textItem(ItemNote, either(f.str("error"), content), at)
		it.Error = true
		return []Item{it}
	}
	return nil
}

func (it *Item) attachAgy(f fields) {
	for _, m := range f.list("media") {
		it.attach(m.str("mime_type"), m)
	}
}

func agyRef(step int) string { return fmt.Sprintf("step%d", step) }

func agyResponse(f fields, o LineOpts, step int, at int64) []Item {
	var out []Item
	if it := textItem(ItemThinking, f.str("thinking"), at); it.Text != "" {
		out = append(out, it)
	}
	if it := textItem(ItemText, f.str("content"), at); it.Text != "" {
		out = append(out, it)
	}
	for i, c := range f.list("tool_calls") {
		out = append(out, Item{Kind: ItemTool, Ref: agyRef(step + 1 + i), Tool: agyTool(c.str("name"), agyArgs(c.obj("args")), o), At: at})
	}
	if f.str("status") == "CANCELED" {
		out = append(out, Item{Kind: ItemNote, Text: "Interrupted", At: at})
	}
	return out
}

// agyArgs undoes the extra JSON encoding that transcript.jsonl (unlike
// transcript_full.jsonl) puts on every argument.
func agyArgs(in fields) fields {
	out := fields{}
	for k, raw := range in {
		var s string
		if json.Unmarshal(raw, &s) != nil || !json.Valid([]byte(s)) {
			return in // at least one argument isn't encoded twice
		}
		out[k] = json.RawMessage(s)
	}
	return out
}

func agyTool(name string, in fields, o LineOpts) *Tool {
	t := &Tool{Name: name}
	path := o.rel(in.str("Path"))
	switch name {
	case "run_command":
		t.Kind, t.Title, t.Detail = "run", firstLine(either(in.str("toolSummary"), in.str("CommandLine"))), detail(in.str("CommandLine"))
	case "read_file":
		t.Kind, t.Title = "read", path
	case "write_file":
		t.Kind, t.Title, t.Edits = "write", path, []Edit{{New: detail(in.str("Content"))}}
	case "edit_file":
		t.Kind, t.Title = "edit", path
		for _, e := range in.list("Edits") {
			t.Edits = append(t.Edits, Edit{detail(e.str("Target")), detail(e.str("Replacement"))})
		}
		if len(t.Edits) == 0 {
			t.Edits = []Edit{{detail(in.str("Target")), detail(in.str("Replacement"))}}
		}
	case "search_web":
		t.Kind, t.Title = "web", in.str("query")
	case "invoke_subagent":
		t.Kind, t.Title, t.Detail = "agent", in.str("Role"), detail(in.str("Prompt"))
	case "ask_question":
		t.Kind = "ask"
		for _, q := range in.list("questions") {
			t.Questions = append(t.Questions, Question{Text: q.str("question"), Options: append([]string{}, get[[]string](q, "options")...)})
		}
	case "update_steps":
		t.Kind = "steps"
		for _, s := range in.list("steps") {
			st := s.str("status")
			if st == "done" {
				st = stepCompleted
			}
			t.Steps = append(t.Steps, Step{Title: s.str("title"), State: st})
		}
	default:
		return otherTool(name, in)
	}
	return t
}

// AgySubTranscript finds a subagent's transcript. The statusline gives no
// ids, only the order subagents were started in (the "/<n>" in Tofu's id);
// agy keeps one descriptor per subagent next to the parent's logs.
func AgySubTranscript(parent, subID string) string {
	_, idx, _ := strings.Cut(subID, "/")
	n, err := strconv.Atoi(idx)
	conv := filepath.Dir(filepath.Dir(filepath.Dir(parent))) // brain/<conversation>
	files, _ := filepath.Glob(filepath.Join(conv, ".system_generated", "subagents", "*.json"))
	if err != nil || n < 0 || n >= len(files) {
		return ""
	}
	type sub struct {
		id   string
		step int
	}
	var subs []sub
	for _, p := range files {
		b, err := os.ReadFile(p)
		if err != nil {
			return ""
		}
		f, err := parseFields(b)
		if err != nil {
			return ""
		}
		subs = append(subs, sub{f.str("conversationId"), get[int](f, "spawnStepIndex")})
	}
	slices.SortStableFunc(subs, func(a, b sub) int { return a.step - b.step })
	id := subs[n].id
	if !claudeSubID.MatchString(id) {
		return ""
	}
	return filepath.Join(filepath.Dir(conv), id, ".system_generated", "logs", "transcript_full.jsonl")
}
