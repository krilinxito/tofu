package agent

import "fmt"

// agyHook handles SessionStart, the only agy event Tofu registers (§9.3).
func agyHook(b []byte) (Batch, error) {
	f, err := parseFields(b)
	if err != nil {
		return Batch{}, err
	}
	conv, root := f.str("conversationId"), f.str("rootConversationId")
	if f.str("hookEventName") != "SessionStart" || (root != "" && root != conv) {
		return Batch{}, nil // agy subagents fire SessionStart too
	}
	return Batch{
		Conversation: conv, Transcript: f.str("transcriptPath"), Switch: true,
		Events: []Event{{Type: Registered}},
	}, nil
}

// agyStatusline maps the statusline, which agy runs on every state change.
// Its transcript_path is ignored: agy 1.5.30 reports a folder that doesn't
// exist (the SessionStart hook has the right one). pending_input_count counts
// messages the user has queued, so it doesn't mean agy needs the user.
func agyStatusline(b []byte) (Batch, error) {
	f, err := parseFields(b)
	if err != nil {
		return Batch{}, err
	}
	conv := f.str("conversation_id")
	e := Event{Type: Snapshot, Confirm: get[bool](f, "tool_confirmation_pending")}
	switch f.str("agent_state") {
	case "idle":
		e.State = StateIdle
	case "tool_use":
		e.State, e.ToolUse = StateWorking, true
	case "working", "reviewing":
		e.State = StateWorking
	case "authenticating":
		e.State = StateAuth
	case "error":
		e.State = StateError
	}
	for i, s := range f.list("subagents") {
		// agy gives no ids; the list only grows within a conversation.
		e.Subs = append(e.Subs, Subagent{
			ID: fmt.Sprintf("%s/%d", conv, i), Type: s.str("name"), Description: s.str("role"),
			Done: s.str("status") != "running",
		})
	}
	return Batch{Conversation: conv, Switch: true, Events: []Event{e}, Quota: agyQuota(f), Window: contextWindow(f),
		Model: f.obj("model").str("display_name"), Effort: f.obj("model").str("effort")}, nil
}
