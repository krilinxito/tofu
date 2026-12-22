package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestServeMCPProtocol(t *testing.T) {
	in := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"mem_search","arguments":{"query":"jump"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"unknown/method"}`,
	}, "\n") + "\n"

	var out bytes.Buffer
	err := serveMCP(strings.NewReader(in), &out, func(name string, raw json.RawMessage) (string, bool) {
		if name == "mem_search" {
			return "[m-1] (design) Jump physics", false
		}
		return "unexpected", true
	})
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 4 { // notification produces no response
		t.Fatalf("expected 4 responses, got %d:\n%s", len(lines), out.String())
	}
	if !strings.Contains(lines[0], `"protocolVersion"`) {
		t.Fatalf("init: %s", lines[0])
	}
	if !strings.Contains(lines[1], `"mem_search"`) || !strings.Contains(lines[1], `"task_done"`) || !strings.Contains(lines[1], `"team_msg"`) {
		t.Fatalf("tools/list: %s", lines[1])
	}
	if !strings.Contains(lines[2], `Jump physics`) || !strings.Contains(lines[2], `"isError":false`) {
		t.Fatalf("tools/call: %s", lines[2])
	}
	if !strings.Contains(lines[3], `-32601`) {
		t.Fatalf("unknown method: %s", lines[3])
	}
}
