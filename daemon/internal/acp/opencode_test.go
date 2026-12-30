package acp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/krilinxito/tofu/daemon/internal/agent"
)

// OpenCode announces a tool before it says what it will do with it: the chat
// must show the file or command, once (ADR 0051).
func TestOpenCodeSample(t *testing.T) {
	raw, err := os.ReadFile("../../../docs/samples/acp/opencode_turn.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "t.jsonl")
	tw, err := NewTranscriptWriter(path, `C:\code\proj`, "opencode")
	if err != nil {
		t.Fatal(err)
	}
	defer tw.Close()
	var cost *Cost
	for line := range strings.SplitSeq(strings.TrimSpace(string(raw)), "\n") {
		var msg rpcMessage
		var n SessionUpdateNotification
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			t.Fatal(err)
		}
		if msg.Method != "session/update" {
			continue
		}
		if err := json.Unmarshal(msg.Params, &n); err != nil {
			t.Fatal(err)
		}
		if n.Update.Cost != nil {
			cost = n.Update.Cost
		}
		tw.HandleUpdate(n.Update)
	}
	tw.EndTurn(nil, "end_turn")
	if cost == nil || cost.Currency != "USD" {
		t.Fatalf("cost %+v", cost)
	}
	out, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		var rec agent.ACPRecord
		if json.Unmarshal([]byte(line), &rec) == nil && rec.Item != nil && rec.Item.Tool != nil {
			got = append(got, rec.Item.Tool.Kind+" "+rec.Item.Tool.Title)
		}
	}
	if len(got) != 3 || got[0] != "write hello.txt" || got[1] != "run ls" || !strings.HasPrefix(got[2], "other return {") {
		t.Fatalf("%q", got)
	}
}
