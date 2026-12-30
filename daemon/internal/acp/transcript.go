package acp

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/agent"
)

// TranscriptWriter translates ACP SessionUpdate events into Tofu's canonical
// append-only JSONL format (`agent.ACPRecord`) so Reader.svelte, Progress,
// usage tracking, and RelayBrief work without frontend changes (ADR 0037).
type TranscriptWriter struct {
	mu      sync.Mutex
	path    string
	cwd     string
	pool    string
	f       *os.File
	now     func() time.Time
	seq     int
	waitTC  map[string]SessionUpdate // calls announced before what they do is known
	seenTC  map[string]bool          // tool calls already emitted as ItemTool
	doneTC  map[string]bool          // tool calls already emitted as ItemResult
	bufKind string                   // "" | agent.ItemText | agent.ItemThinking
	bufMsg  string                   // messageId of current buffered chunk
	bufText strings.Builder
}

// NewTranscriptWriter opens or creates an ACP JSONL transcript file at path.
func NewTranscriptWriter(path, cwd, pool string) (*TranscriptWriter, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	return &TranscriptWriter{
		path:   path,
		cwd:    cwd,
		pool:   pool,
		f:      f,
		now:    time.Now,
		waitTC: map[string]SessionUpdate{},
		seenTC: map[string]bool{},
		doneTC: map[string]bool{},
	}, nil
}

// Path returns the JSONL file path on disk.
func (w *TranscriptWriter) Path() string { return w.path }

// SetPool updates the quota pool recorded on subsequent usage records (e.g.
// when the user hot-switches an agy session between Gemini and Claude models).
func (w *TranscriptWriter) SetPool(pool string) {
	w.mu.Lock()
	w.pool = pool
	w.mu.Unlock()
}

// WriteUser records a user prompt message at the start of a turn.
// imagePaths lists absolute paths to attached images under .tofu/attachments/
// (keeping transcripts small without multi-MB base64); files counts non-image
// attachments such as audio, documents, or embedded text files.
func (w *TranscriptWriter) WriteUser(text string, imagePaths []string, files int) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.flushLocked()
	it := agent.ClipText(agent.ItemUser, text, w.now().UnixMilli())
	it.Images = len(imagePaths)
	it.Files = files
	return w.appendLocked(agent.ACPRecord{
		TofuACP:    1,
		At:         it.At,
		Item:       &it,
		ImagePaths: imagePaths,
	})
}

// WriteNote records a system/status note (e.g. "Interrupted" or error message).
func (w *TranscriptWriter) WriteNote(text string, isErr bool) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.flushLocked()
	it := agent.ClipText(agent.ItemNote, text, w.now().UnixMilli())
	it.Error = isErr
	return w.appendLocked(agent.ACPRecord{TofuACP: 1, At: it.At, Item: &it})
}

// HandleUpdate ingests one ACP SessionUpdate notification.
func (w *TranscriptWriter) HandleUpdate(u SessionUpdate) {
	w.mu.Lock()
	defer w.mu.Unlock()
	at := w.now().UnixMilli()
	switch u.SessionUpdate {
	case "agent_thought_chunk":
		txt := u.TextContent()
		if txt == "" {
			return
		}
		if w.bufKind != "" && (w.bufKind != agent.ItemThinking || (u.MessageID != "" && w.bufMsg != "" && u.MessageID != w.bufMsg)) {
			w.flushLocked()
		}
		w.bufKind = agent.ItemThinking
		if u.MessageID != "" {
			w.bufMsg = u.MessageID
		}
		w.bufText.WriteString(txt)

	case "agent_message_chunk":
		txt := u.TextContent()
		if txt == "" {
			return
		}
		if w.bufKind != "" && (w.bufKind != agent.ItemText || (u.MessageID != "" && w.bufMsg != "" && u.MessageID != w.bufMsg)) {
			w.flushLocked()
		}
		w.bufKind = agent.ItemText
		if u.MessageID != "" {
			w.bufMsg = u.MessageID
		}
		w.bufText.WriteString(txt)

	case "tool_call":
		w.flushLocked()
		// OpenCode names a tool first and says what it is for in an update.
		if u.Status == "pending" && u.ToolCallID != "" && u.Name != "" && u.Title == u.Name {
			w.waitTC[u.ToolCallID] = u
			return
		}
		w.emitToolCallLocked(u, at)

	case "tool_call_update":
		if first, ok := w.waitTC[u.ToolCallID]; ok {
			delete(w.waitTC, u.ToolCallID)
			if len(u.RawInput) > 0 {
				first.RawInput = u.RawInput
			}
			if u.Title != "" {
				first.Title = u.Title
			}
			w.emitToolCallLocked(first, at)
		}
		if u.ToolCallID != "" && !w.seenTC[u.ToolCallID] && u.Name != "" {
			w.flushLocked()
			w.emitToolCallLocked(u, at)
		}
		st := strings.ToLower(u.Status)
		if st == "completed" || st == "failed" || st == "cancelled" || st == "canceled" {
			if u.ToolCallID != "" && w.doneTC[u.ToolCallID] {
				return
			}
			w.flushLocked()
			if u.ToolCallID != "" {
				w.doneTC[u.ToolCallID] = true
			}
			isErr := st != "completed"
			outText := extractToolOutput(u)
			if isErr && strings.Contains(strings.ToLower(outText), "denied") {
				outText = "You said no"
			}
			it := agent.ClipResult(u.ToolCallID, outText, isErr, at)
			_ = w.appendLocked(agent.ACPRecord{TofuACP: 1, At: at, Item: &it})
		}

	case "usage_update":
		w.appendUsageLocked(u.Call, at)

	case "plan":
		if len(u.Entries) == 0 {
			return
		}
		steps := make([]agent.Step, 0, len(u.Entries))
		for _, e := range u.Entries {
			st := strings.ToLower(e.Status)
			if st == "done" {
				st = "completed"
			}
			if st == "" {
				st = "pending"
			}
			steps = append(steps, agent.Step{Title: e.Content, State: st})
		}
		_ = w.appendLocked(agent.ACPRecord{TofuACP: 1, At: at, Plan: steps})
	}
}

// EndTurn flushes any buffered assistant text/thinking and appends final turn
// usage tokens to the transcript for usage accounting.
func (w *TranscriptWriter) EndTurn(usage *TurnUsage, stopReason string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.flushLocked()
	at := w.now().UnixMilli()
	clear(w.waitTC) // announced, never run
	if stopReason == "cancelled" || stopReason == "canceled" {
		it := agent.Item{Kind: agent.ItemNote, Text: "Interrupted", At: at}
		_ = w.appendLocked(agent.ACPRecord{TofuACP: 1, At: at, Item: &it})
	}
	w.appendUsageLocked(usage, at)
}

func (w *TranscriptWriter) appendUsageLocked(usage *TurnUsage, at int64) {
	if usage != nil && (usage.InputTokens+usage.OutputTokens+usage.CachedReadTokens+usage.CachedWriteTokens) > 0 {
		w.seq++
		_ = w.appendLocked(agent.ACPRecord{
			TofuACP: 1,
			At:      at,
			Usage: &agent.ACPUsage{
				ID:         fmt.Sprintf("turn-%d-%d", w.seq, at),
				Pool:       w.pool,
				Input:      usage.InputTokens,
				Output:     usage.OutputTokens,
				CacheRead:  usage.CachedReadTokens,
				CacheWrite: usage.CachedWriteTokens,
			},
		})
	}
}

// Close flushes and closes the underlying JSONL file.
func (w *TranscriptWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.flushLocked()
	if w.f == nil {
		return nil
	}
	err := w.f.Close()
	w.f = nil
	return err
}

func (w *TranscriptWriter) emitToolCallLocked(u SessionUpdate, at int64) {
	if u.ToolCallID != "" {
		if w.seenTC[u.ToolCallID] {
			return
		}
		w.seenTC[u.ToolCallID] = true
	}
	input := u.RawInput
	if len(input) == 0 {
		input = u.Args
	}
	tool := agent.FormatACPTool(u.Name, u.Kind, u.Title, input, agent.LineOpts{Cwd: w.cwd})
	it := agent.Item{Kind: agent.ItemTool, Ref: u.ToolCallID, Tool: tool, At: at}
	_ = w.appendLocked(agent.ACPRecord{TofuACP: 1, At: at, Item: &it})
}

func (w *TranscriptWriter) flushLocked() {
	if w.bufKind == "" || w.bufText.Len() == 0 {
		w.bufKind, w.bufMsg = "", ""
		w.bufText.Reset()
		return
	}
	txt := strings.TrimSpace(w.bufText.String())
	kind := w.bufKind
	w.bufKind, w.bufMsg = "", ""
	w.bufText.Reset()
	if txt == "" {
		return
	}
	it := agent.ClipText(kind, txt, w.now().UnixMilli())
	_ = w.appendLocked(agent.ACPRecord{TofuACP: 1, At: it.At, Item: &it})
}

func (w *TranscriptWriter) appendLocked(rec agent.ACPRecord) error {
	if w.f == nil {
		return nil
	}
	b, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	_, err = w.f.Write(b)
	return err
}

func extractToolOutput(u SessionUpdate) string {
	var parts []string
	for _, it := range u.ToolContentItems() {
		if it.Content != nil && it.Content.Text != "" {
			parts = append(parts, it.Content.Text)
		} else if it.Text != "" {
			parts = append(parts, it.Text)
		}
	}
	if len(parts) > 0 {
		return strings.Join(parts, "\n")
	}
	if u.RawOutput != nil {
		if s, ok := u.RawOutput["output"].(string); ok && s != "" {
			return s
		}
		if s, ok := u.RawOutput["error"].(string); ok && s != "" {
			return s
		}
		if b, err := json.Marshal(u.RawOutput); err == nil {
			return string(b)
		}
	}
	return ""
}
