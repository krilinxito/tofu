package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/board"
	"github.com/krilinxito/tofu/daemon/internal/session"
	"github.com/krilinxito/tofu/daemon/internal/store"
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
	err := serveMCP(strings.NewReader(in), &out, func(name string, raw json.RawMessage, _ string) (string, bool) {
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
	for _, want := range []string{"workspace_info", "team_compose", "mem_search", "mem_get", "mem_save", "spec_read", "spec_write", "team_diff", "team_merge", "task_ready", "task_claim", "task_done", "task_block", "team_msg", "team_status", "team_ask", "team_wait", "team_note", "team_role"} {
		if !strings.Contains(lines[1], `"`+want+`"`) {
			t.Fatalf("tools/list missing %s: %s", want, lines[1])
		}
	}
	// Keep tools/list compact (~1200 tokens, 4950 chars JSON).
	if len(lines[1]) > 4950 {
		t.Fatalf("tools/list too verbose (%d chars)", len(lines[1]))
	}
	if !strings.Contains(lines[2], `Jump physics`) || !strings.Contains(lines[2], `"isError":false`) {
		t.Fatalf("tools/call: %s", lines[2])
	}
	if !strings.Contains(lines[3], `-32601`) {
		t.Fatalf("unknown method: %s", lines[3])
	}
}

// Two conversations on one server: a call that waits doesn't hold the other's.
func TestServeMCPShared(t *testing.T) {
	line := func(id, name, conv string) string {
		return `{"jsonrpc":"2.0","id":` + id + `,"method":"tools/call","params":{"name":"` + name + `","arguments":{},"_meta":{"ai.opencode/sessionID":"` + conv + `"}}}` + "\n"
	}
	released := make(chan struct{})
	var out bytes.Buffer
	err := serveMCP(strings.NewReader(line("1", "wait", "ses_a")+line("2", "free", "ses_b")), &out, func(name string, _ json.RawMessage, conv string) (string, bool) {
		if name == "free" {
			close(released)
			return "from " + conv, false
		}
		select {
		case <-released:
			return "from " + conv, false
		case <-time.After(5 * time.Second):
			return "held", true
		}
	})
	if err != nil || strings.Contains(out.String(), "held") || !strings.Contains(out.String(), "from ses_a") || !strings.Contains(out.String(), "from ses_b") {
		t.Fatalf("%v\n%s", err, out.String())
	}
}

func TestMCPTeamTools(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == "GET" && r.URL.Path == "/internal/team":
			_ = json.NewEncoder(w).Encode(session.TeamView{
				Me: "orchestrator",
				Team: store.Team{Members: []store.Member{
					{Role: "orchestrator", Kind: "claude"},
					{Role: "coder", Kind: "agy", Owns: "src/"},
				}},
				Notes: []store.TeamNote{{ID: "n-1", By: "orchestrator", Text: "Use SQLite FTS5"}},
			})
		case r.Method == "POST" && r.URL.Path == "/internal/team/ask":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["to"] != "coder" || body["fresh"] != true {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(session.Handoff{
				ID: "h-1", Role: "coder", State: session.HandWorking, Fresh: true, Worktree: "feat-1", Branch: "tofu/feat-1",
			})
		case r.Method == "GET" && r.URL.Path == "/internal/team/wait":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Handoff": session.Handoff{ID: "h-1", Role: "coder", State: session.HandDone, Files: []string{"src/app.ts"}},
				"Reply":   "Implemented cleanly.",
			})
		case r.Method == "POST" && r.URL.Path == "/internal/team/note":
			_ = json.NewEncoder(w).Encode(map[string]string{"id": "n-2", "by": "orchestrator", "text": "API frozen"})
		case r.Method == "DELETE" && r.URL.Path == "/internal/team/note/n-2":
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	tc := teamClient{base: srv.URL, id: "a1", key: "k1"}

	out, isErr := execMCPTool(tc, "team_status", json.RawMessage(`{}`))
	if isErr || !strings.Contains(out, "coder") || !strings.Contains(out, "SQLite FTS5") {
		t.Fatalf("team_status: err=%v out=%q", isErr, out)
	}

	out, isErr = execMCPTool(tc, "team_ask", json.RawMessage(`{"to":"coder","text":"Build shader","fresh":true,"worktree":"feat-1"}`))
	if isErr || !strings.Contains(out, "h-1") || !strings.Contains(out, "tofu/feat-1") {
		t.Fatalf("team_ask: err=%v out=%q", isErr, out)
	}

	out, isErr = execMCPTool(tc, "team_wait", json.RawMessage(`{"ids":["h-1"],"timeout":30}`))
	if isErr || !strings.Contains(out, "Implemented cleanly.") || !strings.Contains(out, "src/app.ts") {
		t.Fatalf("team_wait: err=%v out=%q", isErr, out)
	}

	out, isErr = execMCPTool(tc, "team_note", json.RawMessage(`{"text":"API frozen"}`))
	if isErr || !strings.Contains(out, "n-2: pinned by orchestrator") {
		t.Fatalf("team_note add: err=%v out=%q", isErr, out)
	}

	out, isErr = execMCPTool(tc, "team_note", json.RawMessage(`{"remove_id":"n-2"}`))
	if isErr || !strings.Contains(out, "Removed note n-2.") {
		t.Fatalf("team_note rm: err=%v out=%q", isErr, out)
	}
}

func TestMCPRoleTools(t *testing.T) {
	var saved board.RoleFile
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == "GET" && r.URL.Path == "/internal/roles":
			_ = json.NewEncoder(w).Encode(map[string]any{"roles": []board.RoleFile{
				{Slug: "arquitecto", Kind: "claude", Model: "opus", Effort: "high", Mode: "auto", Note: "System architect"},
			}})
		case r.Method == "PUT" && r.URL.Path == "/internal/roles/arquitecto":
			_ = json.NewDecoder(r.Body).Decode(&saved)
			saved.Slug = "arquitecto"
			_ = json.NewEncoder(w).Encode(saved)
		case r.Method == "GET" && r.URL.Path == "/internal/roles/arquitecto":
			_ = json.NewEncoder(w).Encode(saved)
		case r.Method == "DELETE" && r.URL.Path == "/internal/roles/arquitecto":
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	tc := teamClient{base: srv.URL, id: "a1", key: "k1"}

	out, isErr := execMCPTool(tc, "team_role", json.RawMessage(`{"slug":"@arquitecto","kind":"claude","model":"opus","effort":"high","mode":"auto","note":"System architect","body":"Design cleanly."}`))
	if isErr || !strings.Contains(out, "Saved role @arquitecto") || saved.Effort != "high" || saved.Mode != "auto" {
		t.Fatalf("team_role save: err=%v out=%q saved=%+v", isErr, out, saved)
	}

	out, isErr = execMCPTool(tc, "team_role", json.RawMessage(`{}`))
	if isErr || !strings.Contains(out, "@arquitecto") || !strings.Contains(out, "opus high auto") {
		t.Fatalf("team_role list: err=%v out=%q", isErr, out)
	}

	out, isErr = execMCPTool(tc, "team_role", json.RawMessage(`{"slug":"arquitecto"}`))
	if isErr || !strings.Contains(out, "Design cleanly.") {
		t.Fatalf("team_role get: err=%v out=%q", isErr, out)
	}

	out, isErr = execMCPTool(tc, "team_role", json.RawMessage(`{"slug":"arquitecto","delete":true}`))
	if isErr || !strings.Contains(out, "Deleted role @arquitecto") {
		t.Fatalf("team_role delete: err=%v out=%q", isErr, out)
	}
}

func TestMCPWorkspaceInfoAndTeamCompose(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == "GET" && r.URL.Path == "/internal/workspace":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"mode":    "solo",
				"project": "tofu",
				"device":  "pc",
				"is_git":  true,
				"self":    map[string]any{"id": "a1", "kind": "claude", "model": "opus"},
				"installed_agents": []map[string]any{
					{"kind": "claude", "models": []string{"opus", "sonnet"}},
				},
				"skills": []string{"tofu", "unslop-ui"},
				"note":   "You only run as your own CLI (claude).",
			})
		case r.Method == "POST" && r.URL.Path == "/internal/team/compose":
			var body struct {
				Name  string                `json:"name"`
				Roles []session.ComposeRole `json:"roles"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if len(body.Roles) != 1 || body.Roles[0].Role != "frontend" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(session.StartTeamResult{
				State:     session.TeamReqApproved,
				Blueprint: "Web Squad",
				Team: store.Team{Members: []store.Member{
					{Role: store.Orchestrator, Kind: "claude"},
					{Role: "frontend", Kind: "claude", Model: "sonnet"},
				}},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	tc := teamClient{base: srv.URL, id: "a1", key: "k1"}

	out, isErr := execMCPTool(tc, "workspace_info", json.RawMessage(`{}`))
	if isErr || !strings.Contains(out, `"installed_agents"`) || !strings.Contains(out, "unslop-ui") || !strings.Contains(out, "You only run as your own CLI") {
		t.Fatalf("workspace_info: err=%v out=%q", isErr, out)
	}

	out, isErr = execMCPTool(tc, "team_compose", json.RawMessage(`{"name":"Web Squad","reason":"UI polish","roles":[{"role":"frontend","kind":"claude","model":"sonnet","skills":["unslop-ui"],"instructions":"Keep it minimal."}]}`))
	if isErr || !strings.Contains(out, "Team approved and active (Web Squad)") || !strings.Contains(out, "frontend (claude sonnet)") {
		t.Fatalf("team_compose: err=%v out=%q", isErr, out)
	}
}

// Agents over ACP have only these tools: no `tofu` in their shell (ADR 0049).
func TestMCPSpecDiffMergeAndMessages(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.URL.String()+" "+strings.TrimSpace(string(b)))
		switch r.URL.Path {
		case "/internal/specs/slug":
			_, _ = w.Write([]byte(`{"slug":"slug","title":"Slug","status":"done"}`))
		case "/internal/team/diff":
			_, _ = w.Write([]byte(`{"branch":"tofu/x","base":"main","files":[{"path":"a.js","status":"A","added":3}],"diff":"+++ a.js"}`))
		case "/internal/team/merge":
			_, _ = w.Write([]byte(`{"branch":"tofu/x","into":"main","summary":"1 file changed"}`))
		case "/internal/team/msg":
			_, _ = w.Write([]byte(`{"id":"msg-1","to":"coder"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	tc := teamClient{base: srv.URL, id: "a1", key: "k1"}
	for _, c := range []struct{ tool, args, out, sent string }{
		{"spec_write", `{"slug":"slug","status":"done"}`, "(done)", `PUT /internal/specs/slug {"body":"","status":"done","title":""}`},
		{"team_diff", `{"target":"x"}`, "a.js (+3 -0)", "GET /internal/team/diff?target=x "},
		{"team_diff", `{"target":"x","full":true}`, "+++ a.js", "GET /internal/team/diff?target=x "},
		{"team_merge", `{"target":"x"}`, "Merged tofu/x into main.", `POST /internal/team/merge {"remove":false,"target":"x"}`},
		{"team_msg", `{"to":"coder","text":"40"}`, "Sent msg-1", `POST /internal/team/msg {"body":"40","to":"coder"}`},
	} {
		got = nil
		out, isErr := execMCPTool(tc, c.tool, json.RawMessage(c.args))
		if isErr || !strings.Contains(out, c.out) || len(got) != 1 || got[0] != c.sent {
			t.Errorf("%s %s: err=%v out=%q sent=%q", c.tool, c.args, isErr, out, got)
		}
	}
	got = nil
	if out, isErr := execMCPTool(tc, "team_msg", json.RawMessage(`{"to":"coder","message":"40"}`)); !isErr || len(got) != 0 {
		t.Errorf("a message without a body must fail, not read the inbox: %q %q", out, got)
	}
}
