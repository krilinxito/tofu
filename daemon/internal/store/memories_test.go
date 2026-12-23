package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestMemoriesFTSAndMailbox(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "tofu.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if err := st.UpsertProject(ctx, Project{ID: "game", Name: "My Game", Root: "/tmp/game", Source: "api"}); err != nil {
		t.Fatal(err)
	}
	if err := st.AddMemory(ctx, Memory{
		ID: "m-1", ProjectID: "game", Topic: "design", Title: "Player jump physics",
		Body: "Gravity 980, coyote time 120ms, jump buffer 100ms.", Author: "designer", CreatedAt: 10, UpdatedAt: 10,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.AddMemory(ctx, Memory{
		ID: "m-2", ProjectID: "game", Topic: "asset", Title: "Sprite sheet grid",
		Body: "All character sprites use 32x32 px tiles under assets/sprites/.", Author: "designer", CreatedAt: 20, UpdatedAt: 20,
	}); err != nil {
		t.Fatal(err)
	}

	hits, err := st.SearchMemories(ctx, "game", "coyote jump", "", 10)
	if err != nil || len(hits) != 1 || hits[0].ID != "m-1" {
		t.Fatalf("FTS search: %+v %v", hits, err)
	}
	// Engram v2 topic_key upsert + GetMemory by key + revision bump (no duplicate rows).
	rev1, err := st.UpsertMemory(ctx, Memory{
		ID: "m-auth-1", ProjectID: "game", Topic: "arch", Key: "Auth / JWT Strategy",
		Title: "Auth v1", Body: "Bearer token in memory.", Author: "lead", CreatedAt: 30, UpdatedAt: 30,
	})
	if err != nil || rev1.Key != "auth/jwt-strategy" || rev1.Revisions != 1 {
		t.Fatalf("upsert v1: %+v %v", rev1, err)
	}
	rev2, err := st.UpsertMemory(ctx, Memory{
		ID: "m-auth-2", ProjectID: "game", Topic: "arch", Key: "auth/jwt-strategy",
		Title: "Auth v2", Body: "Rotated bearer token + owner check.", Author: "lead", CreatedAt: 40, UpdatedAt: 40,
	})
	if err != nil || rev2.ID != "m-auth-1" || rev2.Revisions != 2 || rev2.Title != "Auth v2" {
		t.Fatalf("upsert v2 should update in place: %+v %v", rev2, err)
	}
	byKey, err := st.GetMemory(ctx, "game", "auth/jwt-strategy")
	if err != nil || byKey.ID != "m-auth-1" || byKey.Revisions != 2 {
		t.Fatalf("GetMemory by key: %+v %v", byKey, err)
	}

	byTopic, err := st.ListMemories(ctx, "game", "asset", 10)
	if err != nil || len(byTopic) != 1 || byTopic[0].ID != "m-2" {
		t.Fatalf("topic filter: %+v %v", byTopic, err)
	}
	if err := st.DeleteMemory(ctx, "game", "m-1"); err != nil {
		t.Fatal(err)
	}
	hits, err = st.SearchMemories(ctx, "game", "coyote", "", 10)
	if err != nil || len(hits) != 0 {
		t.Fatalf("after delete: %+v %v", hits, err)
	}

	// Async team mailbox + FactoryConfig persistence on sessions.
	s := Session{
		ID: "s-1", ProjectID: "game", Title: "Night Factory", CreatedAt: 1, UpdatedAt: 1,
		Factory: &FactoryConfig{Enabled: true, VerifyCmd: "pnpm test", MaxAttempts: 3, QuietNight: true, ClaudeCapPct: 65, AgyCapPct: 80},
	}
	if err := st.InsertSession(ctx, s); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetSession(ctx, "s-1")
	if err != nil || got.Factory == nil || !got.Factory.QuietNight || got.Factory.VerifyCmd != "pnpm test" {
		t.Fatalf("factory roundtrip: %+v %v", got.Factory, err)
	}
	if err := st.AddTeamMessage(ctx, TeamMessage{ID: "msg-1", Session: "s-1", From: "designer", To: "coder", Body: "Changed jump height to 4.5 tiles", At: 100}); err != nil {
		t.Fatal(err)
	}
	if err := st.AddTeamMessage(ctx, TeamMessage{ID: "msg-2", Session: "s-1", From: "designer", To: "all", Body: "Freeze UI theme tokens", At: 101}); err != nil {
		t.Fatal(err)
	}
	unread, err := st.ListTeamMessages(ctx, "s-1", "coder", true, 20)
	if err != nil || len(unread) != 2 {
		t.Fatalf("unread mailbox: %+v %v", unread, err)
	}
	if err := st.MarkTeamMessagesRead(ctx, "s-1", []string{"msg-1"}, 200); err != nil {
		t.Fatal(err)
	}
	unread, err = st.ListTeamMessages(ctx, "s-1", "coder", true, 20)
	if err != nil || len(unread) != 1 || unread[0].ID != "msg-2" {
		t.Fatalf("after ack: %+v %v", unread, err)
	}
}
