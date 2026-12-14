package agent

import (
	"regexp"
	"slices"
	"strings"
)

// claudeLine reads one line of ~/.claude/projects/<project>/<session>.jsonl.
// Most line types are Claude's own bookkeeping and are skipped.
func claudeLine(f fields, o LineOpts) []Item {
	if get[bool](f, "isSidechain") && !o.Sub {
		return nil // old versions kept subagents in the same file
	}
	if cwd := f.str("cwd"); cwd != "" && o.Cwd == "" {
		o.Cwd = cwd
	}
	at := millis(f.str("timestamp"))
	switch f.str("type") {
	case "user":
		if get[bool](f, "isMeta") || get[bool](f, "isCompactSummary") {
			return nil
		}
		return claudeUser(f.obj("message"), at)
	case "assistant":
		return claudeAssistant(f, o, at)
	case "system":
		switch f.str("subtype") {
		case "compact_boundary":
			return []Item{{Kind: ItemNote, Text: "Conversation compacted", At: at}}
		case "local_command":
			return claudeSaid(f.str("content"), at)
		case "informational":
			if f.str("level") == "warning" {
				return []Item{textItem(ItemNote, stripANSI(f.str("content")), at)}
			}
		}
	case "attachment":
		// Something sent while Claude was working, delivered mid-turn.
		a := f.obj("attachment")
		if a.str("type") == "goal_status" {
			return goalNote(a, at)
		}
		if a.str("type") != "queued_command" || get[bool](a, "isMeta") {
			return nil
		}
		if s := a.str("prompt"); s != "" {
			return claudeSaid(s, at)
		}
		return claudeBlocks(a.list("prompt"), at)
	}
	return nil
}

// goalNote tells how a turn left the goal. Setting and clearing one are
// commands of the user's, which the transcript has as such.
func goalNote(a fields, at int64) []Item {
	g := claudeGoal(a)
	if g == nil || get[bool](a, "sentinel") {
		return nil
	}
	text := map[string]string{goalActive: "Goal not met yet", "met": "Goal achieved", "failed": "Goal couldn't be achieved"}[g.State]
	if g.Reason != "" {
		text += ": " + firstLine(g.Reason)
	}
	return []Item{{Kind: ItemNote, Text: text, At: at}}
}

func claudeUser(m fields, at int64) []Item {
	if s := m.str("content"); s != "" {
		return claudeSaid(s, at)
	}
	return claudeBlocks(m.list("content"), at)
}

// claudeBlocks handles a user message made of blocks: tool results, or text
// with images.
func claudeBlocks(blocks []fields, at int64) []Item {
	var out []Item
	var attached Item
	for _, b := range blocks {
		switch b.str("type") {
		case "text":
			out = append(out, claudeSaid(b.str("text"), at)...)
		case "image", "document":
			attached.attach(b.obj("source").str("media_type"), b.obj("source"))
		case "tool_result":
			text := claudeResultText(b)
			it := resultItem(b.str("tool_use_id"), text, get[bool](b, "is_error"), at)
			if it.Error && strings.HasPrefix(it.Text, "The user doesn't want to") {
				it.Text = refused
			}
			for _, c := range b.list("content") {
				if c.str("type") == "image" {
					it.attach(c.obj("source").str("media_type"), c.obj("source"))
				}
			}
			out = append(out, it)
		}
	}
	if attached.Images+attached.Files == 0 {
		return out
	}
	i := slices.IndexFunc(out, func(it Item) bool { return it.Kind == ItemUser })
	if i < 0 {
		i, out = len(out), append(out, Item{Kind: ItemUser, At: at})
	}
	out[i].Images, out[i].Files, out[i].pics = attached.Images, attached.Files, attached.pics
	return out
}

func claudeResultText(b fields) string {
	text := b.str("content")
	var parts []string
	for _, c := range b.list("content") {
		if c.str("type") == "text" {
			parts = append(parts, c.str("text"))
		}
	}
	if len(parts) > 0 {
		text = strings.Join(parts, "\n")
	}
	text = strings.TrimPrefix(text, "<tool_use_error>")
	return strings.TrimSuffix(text, "</tool_use_error>")
}

var (
	reminder   = regexp.MustCompile(`(?s)<system-reminder>.*?</system-reminder>`)
	pastedTag  = regexp.MustCompile(`\n?</?pasted_content[^>]*>\n?`)
	tagContent = map[string]*regexp.Regexp{}
)

func init() {
	for _, t := range []string{"command-name", "command-args", "local-command-stdout", "local-command-stderr", "bash-input", "bash-stdout", "bash-stderr", "summary"} {
		tagContent[t] = regexp.MustCompile(`(?s)<` + t + `>(.*?)</` + t + `>`)
	}
}

func tag(s, name string) string {
	if m := tagContent[name].FindStringSubmatch(s); m != nil {
		return strings.TrimSpace(stripANSI(m[1]))
	}
	return ""
}

// claudeSaid maps the text of a user message. Claude also uses these for
// slash commands, background task reports and its own markers.
func claudeSaid(s string, at int64) []Item {
	s = strings.TrimSpace(reminder.ReplaceAllString(s, ""))
	note := func(text string) []Item {
		if text == "" {
			return nil
		}
		text, cut := clipMiddle(text, maxResult)
		return []Item{{Kind: ItemNote, Text: text, Cut: cut, At: at}}
	}
	switch {
	case s == "":
		return nil
	case strings.HasPrefix(s, "[Request interrupted by user"):
		return note("Interrupted")
	case strings.HasPrefix(s, "<command-name>") || strings.HasPrefix(s, "<command-message>"):
		return []Item{textItem(ItemUser, tag(s, "command-name")+" "+tag(s, "command-args"), at)}
	case strings.HasPrefix(s, "<local-command-caveat>"):
		return nil
	case strings.HasPrefix(s, "<local-command-std"):
		return note(strings.TrimSpace(tag(s, "local-command-stdout") + "\n" + tag(s, "local-command-stderr")))
	case strings.HasPrefix(s, "<bash-input>"):
		return []Item{textItem(ItemUser, "! "+tag(s, "bash-input"), at)}
	case strings.HasPrefix(s, "<bash-std"):
		return note(strings.TrimSpace(tag(s, "bash-stdout") + "\n" + tag(s, "bash-stderr")))
	case strings.HasPrefix(s, "<task-notification>"):
		return note(tag(s, "summary"))
	case strings.HasPrefix(s, "<agent-message"):
		return nil // a subagent's report: its own transcript has it
	}
	return []Item{textItem(ItemUser, pastedTag.ReplaceAllString(s, "\n"), at)}
}

func claudeAssistant(f fields, o LineOpts, at int64) []Item {
	m := f.obj("message")
	if get[bool](f, "isApiErrorMessage") {
		var out []Item
		for _, b := range m.list("content") {
			it := textItem(ItemNote, b.str("text"), at)
			it.Error = true
			out = append(out, it)
		}
		return out
	}
	if m.str("model") == "<synthetic>" {
		return nil
	}
	var out []Item
	for _, b := range m.list("content") {
		switch b.str("type") {
		case "text":
			if it := textItem(ItemText, b.str("text"), at); it.Text != "" {
				out = append(out, it)
			}
		case "thinking":
			if it := textItem(ItemThinking, b.str("thinking"), at); it.Text != "" {
				out = append(out, it)
			}
		case "tool_use":
			name, in := b.str("name"), b.obj("input")
			if name == "SubagentHandback" { // how a subagent delivers its report
				out = append(out, textItem(ItemText, in.str("message"), at))
				continue
			}
			out = append(out, Item{Kind: ItemTool, Ref: b.str("id"), Tool: claudeTool(name, in, o), At: at})
		}
	}
	return out
}

func claudeTool(name string, in fields, o LineOpts) *Tool {
	t := &Tool{Name: name}
	path := o.rel(in.str("file_path"))
	switch name {
	case "Bash", "PowerShell", "Monitor":
		t.Kind, t.Title, t.Detail = "run", firstLine(either(in.str("description"), in.str("command"))), detail(in.str("command"))
	case "Read":
		t.Kind, t.Title = "read", path
	case "Write":
		t.Kind, t.Title, t.Edits = "write", path, []Edit{{New: detail(in.str("content"))}}
	case "Edit":
		t.Kind, t.Title, t.Edits = "edit", path, []Edit{{detail(in.str("old_string")), detail(in.str("new_string"))}}
	case "MultiEdit":
		t.Kind, t.Title = "edit", path
		for _, e := range in.list("edits") {
			t.Edits = append(t.Edits, Edit{detail(e.str("old_string")), detail(e.str("new_string"))})
		}
	case "NotebookEdit":
		t.Kind, t.Title, t.Edits = "edit", o.rel(in.str("notebook_path")), []Edit{{New: detail(in.str("new_source"))}}
	case "Grep", "Glob":
		t.Kind, t.Title = "search", in.str("pattern")
		if p := o.rel(in.str("path")); p != "" && p != "." {
			t.Title += " in " + p
		}
	case "ToolSearch": // Claude loading its own tools
		t.Kind, t.Title = "internal", in.str("query")
	case "WebSearch":
		t.Kind, t.Title = "web", in.str("query")
	case "WebFetch":
		t.Kind, t.Title = "web", in.str("url")
	case "Agent", "Task":
		t.Kind, t.Title, t.Detail = "agent", in.str("description"), detail(in.str("prompt"))
	case "AskUserQuestion":
		t.Kind = "ask"
		for _, q := range in.list("questions") {
			x := Question{Text: q.str("question"), Options: []string{}}
			for _, op := range q.list("options") {
				x.Options = append(x.Options, op.str("label"))
			}
			t.Questions = append(t.Questions, x)
		}
	case "ExitPlanMode":
		t.Kind, t.Title, t.Detail = "plan", "Plan", in.str("plan")
	case "TodoWrite":
		t.Kind = "steps"
		for _, s := range in.list("todos") {
			t.Steps = append(t.Steps, Step{Title: s.str("content"), State: s.str("status")})
		}
	case "TaskCreate", "TaskUpdate", "TaskList", "TaskGet":
		t.Kind, t.Title = "steps", in.str("subject")
	case "Skill":
		t.Kind, t.Title, t.Detail = "other", in.str("skill"), in.str("args")
	default:
		return otherTool(name, in)
	}
	return t
}

func either(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
