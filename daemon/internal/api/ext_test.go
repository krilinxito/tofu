package api

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/krilinxito/tofu/daemon/internal/ext"
)

func TestExtensions(t *testing.T) {
	e := newEnv(t)
	if c := e.do(t, "GET", "/extensions", nil, nil); c != 404 {
		t.Fatalf("without a manager: %d", c)
	}
	home := filepath.Join(e.dir, "home")
	e.api.Ext = &ext.Manager{
		Home: home, BackupDir: filepath.Join(e.dir, "backups"), MarksFile: filepath.Join(e.dir, "marks.json"),
		Run:       func(context.Context, string, []string, string) (string, error) { return "[]", nil },
		Installed: func(string) bool { return true },
	}
	skill := filepath.Join(home, ".claude", "skills", "tidy")
	os.MkdirAll(skill, 0o755)
	os.WriteFile(filepath.Join(skill, "SKILL.md"), []byte("---\nname: tidy\ndescription: Tidy code\n---\n"), 0o644)

	var list struct {
		Agents []string
		Items  []ext.Item
	}
	if c := e.do(t, "GET", "/extensions", nil, &list); c != 200 || len(list.Agents) != 2 || len(list.Items) != 1 || list.Items[0].Description != "Tidy code" {
		t.Fatalf("list: %d %+v", c, list)
	}
	var ex ext.Export
	if c := e.do(t, "GET", "/extensions/claude/skill/tidy", nil, &ex); c != 200 || len(ex.Files) != 1 {
		t.Fatalf("export: %d %+v", c, ex)
	}
	// The client carries it to the other agent.
	var it ext.Item
	if c := e.do(t, "PUT", "/extensions/agy/skill/tidy", ext.Install{Export: ex}, &it); c != 200 || it.Agent != "agy" || it.Hash != list.Items[0].Hash {
		t.Fatalf("install: %d %+v", c, it)
	}
	if c := e.do(t, "PUT", "/extensions/agy/skill/tidy", ext.Install{Export: ex}, nil); c != 409 {
		t.Fatalf("again without replace: %d", c)
	}
	if c := e.do(t, "PUT", "/extensions/agy/skill/a..b", ext.Install{Export: ex}, nil); c != 400 {
		t.Fatalf("bad name: %d", c)
	}
	// Kept on this device: listed as local, never exported.
	if c := e.do(t, "PUT", "/extensions/claude/skill/tidy/local", map[string]bool{"local": true}, nil); c != 204 {
		t.Fatalf("mark: %d", c)
	}
	e.do(t, "GET", "/extensions", nil, &list)
	if len(list.Items) != 2 || !list.Items[1].Local || list.Items[1].Agent != "claude" {
		t.Fatalf("marked: %+v", list.Items)
	}
	if c := e.do(t, "GET", "/extensions/claude/skill/tidy", nil, nil); c != 403 {
		t.Fatalf("local exported: %d", c)
	}
}
