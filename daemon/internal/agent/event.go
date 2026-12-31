// Package agent turns what the coding agents report (hooks and statusline
// payloads, DESIGN §9) into events the session registry understands. It only
// reads payloads: nothing here talks to an agent.
package agent

import (
	"encoding/json"
	"fmt"
)

// Sources of a payload.
const (
	SourceHook       = "hook"
	SourceStatusline = "statusline"
)

type Type int

const (
	Registered  Type = iota + 1 // the agent is up and reporting
	Prompted                    // a turn started
	Waiting                     // blocked on the user (Owner, Key)
	Resolved                    // that wait is over ("" Key = any wait of Owner)
	TurnDone                    // the turn ended; Subs = subagents still running
	Interrupted                 // the user stopped the turn
	IdleNotice                  // the agent says it has been idle for a while
	Failed                      // the turn ended in an error
	AuthNeeded                  // the agent needs the user to sign in
	AuthDone                    // sign-in finished
	Activity                    // Marker grows whenever the agent makes progress
	SubStarted                  // Sub started
	SubStopped                  // Sub stopped
	Snapshot                    // full picture: State, Confirm and Subs (agy)
	Closed                      // the conversation ended
	ToolStarted                 // a command tool started (Owner, Key=tool_use_id, Detail=label)
	Busy                        // the agent itself is using some tool
)

// Event is one thing that happened. Which fields are set depends on Type.
type Event struct {
	Type    Type
	Owner   string // subagent id, "" = the agent itself
	Key     string // what is being waited for, e.g. a tool name
	Detail  string // optional short label (e.g. command description)
	Marker  float64
	State   State
	Confirm bool
	ToolUse bool // agy: currently running a tool (not generating tokens)
	Sub     Subagent
	Subs    []Subagent
	// Background is what else keeps running after the turn, in words (TurnDone).
	Background []string
}

// State is an agent's own report of what it is doing (Snapshot only).
type State int

const (
	StateUnknown State = iota
	StateIdle
	StateWorking
	StateAuth
	StateError
)

type Subagent struct {
	ID          string
	Type        string
	Description string
	Transcript  string
	Done        bool
}

// Batch is the result of parsing one payload.
type Batch struct {
	Conversation string // the agent's own conversation id
	Transcript   string
	// Switch marks payloads that may move the agent to another conversation
	// (/clear, resume). Others from an unknown conversation are ignored: they
	// come from an agent nested inside this one.
	Switch bool
	Events []Event
	Quota  []Quota // the account's subscription windows, if reported
	// Window is the size of the model's context window in tokens, from the
	// statusline; 0 when not reported.
	Window int64
	// Model and Effort the agent reports running with (statusline only).
	Model, Effort string
}

// Parse reads a payload loosely: unknown fields and events are ignored and
// missing ones tolerated. Only malformed JSON is an error.
func Parse(kind, source string, payload []byte) (Batch, error) {
	switch kind + "/" + source {
	case "claude/" + SourceHook:
		return claudeHook(payload)
	case "claude/" + SourceStatusline:
		return claudeStatusline(payload)
	case "agy/" + SourceHook:
		return agyHook(payload)
	case "agy/" + SourceStatusline:
		return agyStatusline(payload)
	}
	return Batch{}, fmt.Errorf("no %s adapter for agent %q", source, kind)
}

// fields gives tolerant access to a JSON object: a missing field or one of
// an unexpected type reads as the zero value.
type fields map[string]json.RawMessage

func parseFields(b []byte) (fields, error) {
	var f fields
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, err
	}
	return f, nil
}

func get[T any](f fields, key string) T {
	var v, zero T
	if raw, ok := f[key]; !ok || json.Unmarshal(raw, &v) != nil {
		return zero
	}
	return v
}

func (f fields) str(key string) string { return get[string](f, key) }

func (f fields) obj(key string) fields { return get[fields](f, key) }

func (f fields) list(key string) []fields { return get[[]fields](f, key) }
