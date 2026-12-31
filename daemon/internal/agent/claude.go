package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// ClaudeEvents are the hook events Tofu registers (ADR 0007). All of them
// except Interrupt and SessionEnd are registered async, so Claude ignores
// whatever the hook prints; Interrupt and SessionEnd have no decision output.
var ClaudeEvents = []string{
	"SessionStart", "UserPromptSubmit", "PreToolUse", "PermissionRequest", "PostToolUse", "PostToolUseFailure",
	"Notification", "Stop", "StopFailure", "Interrupt", "SubagentStart", "SubagentStop", "SessionEnd",
}

func claudeHook(b []byte) (Batch, error) {
	f, err := parseFields(b)
	if err != nil {
		return Batch{}, err
	}
	out := Batch{Conversation: f.str("session_id"), Transcript: f.str("transcript_path")}
	owner := f.str("agent_id")
	add := func(e Event) { out.Events = append(out.Events, e) }

	switch f.str("hook_event_name") {
	case "SessionStart":
		// "compact" happens in the middle of a turn and changes nothing.
		src := f.str("source")
		out.Switch = src != "" && src != "startup"
		if src != "compact" {
			add(Event{Type: Registered})
		}
	case "UserPromptSubmit":
		add(Event{Type: Prompted})
	case "PreToolUse":
		if owner == "" {
			add(Event{Type: Busy})
		}
		if name := f.str("tool_name"); name == "Bash" || name == "PowerShell" || name == "Monitor" {
			in := f.obj("tool_input")
			label := taskLabel(in.str("description"), in.str("command"))
			add(Event{Type: ToolStarted, Owner: owner, Key: f.str("tool_use_id"), Detail: label})
		}
	case "PermissionRequest":
		add(Event{Type: Waiting, Owner: owner, Key: f.str("tool_name")})
	case "PostToolUse", "PostToolUseFailure":
		add(Event{Type: Resolved, Owner: owner, Key: f.str("tool_name")})
	case "Notification":
		if e, ok := claudeNotification(f.str("notification_type")); ok {
			add(e)
		}
	case "Stop":
		e := Event{Type: TurnDone}
		for _, t := range f.list("background_tasks") {
			switch {
			case t.str("status") != "running" || t.str("id") == "":
			case t.str("type") == "subagent":
				e.Subs = append(e.Subs, claudeSub(out.Transcript, t.str("id"), t.str("agent_type"), t.str("description")))
			default: // a shell command, mostly
				label := taskLabel(t.str("description"), t.str("command"))
				if label == "" {
					label = either(t.str("type"), "task")
				}
				e.Background = append(e.Background, label)
			}
		}
		add(e)
	case "StopFailure":
		switch f.str("error") {
		case "authentication_failed", "oauth_org_not_allowed", "cloud_credential_error":
			add(Event{Type: AuthNeeded})
		default:
			add(Event{Type: Failed})
		}
	case "Interrupt":
		add(Event{Type: Interrupted})
	case "SubagentStart":
		if owner != "" {
			add(Event{Type: SubStarted, Sub: claudeSub(out.Transcript, owner, f.str("agent_type"), "")})
		}
	case "SubagentStop":
		// Claude also runs internal helpers after each turn that report a stop
		// with an empty type and never a start; the registry ignores unknown ids.
		if owner != "" {
			s := claudeSub(out.Transcript, owner, f.str("agent_type"), "")
			if p := f.str("agent_transcript_path"); p != "" {
				s.Transcript = p
			}
			s.Done = true
			add(Event{Type: SubStopped, Owner: owner, Sub: s})
		}
	case "SessionEnd":
		add(Event{Type: Closed})
	}
	return out, nil
}

// taskLabel names a command by its description, or by itself without one.
func taskLabel(desc, command string) string {
	r := []rune(firstLine(either(desc, command)))
	return string(r[:min(len(r), 80)])
}

func claudeNotification(kind string) (Event, bool) {
	switch kind {
	case "permission_prompt", "elicitation_dialog", "elicitation_url_dialog", "agent_needs_input":
		// Arrives ~6 s after the prompt; PermissionRequest usually got here first.
		return Event{Type: Waiting}, true
	case "elicitation_complete", "elicitation_response":
		return Event{Type: Resolved}, true
	case "idle_prompt":
		return Event{Type: IdleNotice}, true
	case "auth_success":
		return Event{Type: AuthDone}, true
	case "auth_storage_failure":
		return Event{Type: AuthNeeded}, true
	}
	return Event{}, false
}

func claudeStatusline(b []byte) (Batch, error) {
	f, err := parseFields(b)
	if err != nil {
		return Batch{}, err
	}
	return Batch{
		Conversation: f.str("session_id"), Transcript: f.str("transcript_path"),
		Events: []Event{{Type: Registered}, {Type: Activity, Marker: get[float64](f.obj("cost"), "total_api_duration_ms")}},
		Quota:  claudeQuota(f),
		Window: contextWindow(f),
		Model:  f.obj("model").str("display_name"), Effort: f.obj("effort").str("level"),
	}, nil
}

// contextWindow reads context_window.context_window_size, which both
// agents' statuslines carry (0 if missing or odd).
func contextWindow(f fields) int64 {
	n := get[float64](f.obj("context_window"), "context_window_size")
	if n < 1000 || n > 1e8 {
		return 0
	}
	return int64(n)
}

var claudeSubID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// claudeSub fills in a subagent's transcript path and, from the .meta.json
// next to it, the task description Claude gave it.
func claudeSub(parent, id, typ, desc string) Subagent {
	s := Subagent{ID: id, Type: typ, Description: desc}
	base, ok := strings.CutSuffix(parent, ".jsonl")
	if !ok || !claudeSubID.MatchString(id) {
		return s
	}
	s.Transcript = filepath.Join(base, "subagents", "agent-"+id+".jsonl")
	if s.Description == "" {
		s.Description = ClaudeSubDescription(s.Transcript)
	}
	return s
}

// ClaudeSubDescription reads a subagent's task from the .meta.json next to
// its transcript ("" if it isn't there).
func ClaudeSubDescription(transcript string) string {
	base, ok := strings.CutSuffix(transcript, ".jsonl")
	if !ok {
		return ""
	}
	b, err := os.ReadFile(base + ".meta.json")
	if err != nil {
		return ""
	}
	var m struct{ Description string }
	json.Unmarshal(b, &m)
	return m.Description
}
