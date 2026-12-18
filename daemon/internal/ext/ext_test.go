package ext

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/krilinxito/tofu/daemon/internal/errs"
)

var ctx = context.Background()

// fake stands in for the agents' commands: never the user's real ones.
type fake struct {
	calls []string
	stdin []string
	out   map[string]string // by "name arg0 arg1"
}

func (f *fake) run(_ context.Context, name string, args []string, stdin string) (string, error) {
	f.calls = append(f.calls, name+" "+strings.Join(args, " "))
	f.stdin = append(f.stdin, stdin)
	key := name + " " + strings.Join(args[:min(2, len(args))], " ")
	if strings.HasPrefix(key, "claude plugin marketplace") {
		key = "claude plugin marketplace " + args[2]
	}
	return f.out[key], nil
}

// only lists the calls of one command.
func (f *fake) only(prefix string) []string {
	var out []string
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			out = append(out, c)
		}
	}
	return out
}

func sample(t *testing.T, rel string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "samples", filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func write(t *testing.T, p, body string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func newManager(t *testing.T) (*Manager, *fake) {
	f := &fake{out: map[string]string{
		"claude plugin list":             string(sample(t, "claude/plugin-list.json")),
		"claude plugin marketplace list": string(sample(t, "claude/marketplace-list.json")),
	}}
	return &Manager{Home: t.TempDir(), BackupDir: t.TempDir(), Run: f.run, Installed: func(string) bool { return true }}, f
}

const skillMD = "---\nname: tidy\ndescription:\n  Keeps code tidy.\n  Use it often.\n---\nBody\n"

func TestList(t *testing.T) {
	m, _ := newManager(t)
	write(t, filepath.Join(m.Home, ".claude", "skills", "tidy", "SKILL.md"), skillMD)
	write(t, filepath.Join(m.Home, ".claude", "skills", "tidy", "rules", "a.md"), "a")
	write(t, filepath.Join(m.Home, ".claude", "skills", "synced", "bucket1", "widgets", "SKILL.md"), "x")
	write(t, filepath.Join(m.Home, ".claude", "skills", ".hidden", "SKILL.md"), "x")
	write(t, filepath.Join(m.Home, ".claude.json"), string(sample(t, "claude/claude-json-mcp.json")))
	write(t, filepath.Join(m.Home, ".gemini", "config", "mcp_config.json"), string(sample(t, "agy/mcp_config.json")))
	write(t, filepath.Join(m.Home, ".gemini", "config", "skills", "tidy", "SKILL.md"), skillMD)

	items, err := m.List(ctx, map[string]bool{"claude/mcp/web": true})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Item{}
	for _, i := range items {
		got[i.Key()] = i
	}
	want := []string{"agy/mcp/demo", "agy/mcp/web", "agy/skill/tidy", "claude/mcp/demo", "claude/mcp/web",
		"claude/plugin/example-plugin@example-market", "claude/plugin/icons@synced",
		"claude/skill/tidy", "claude/skill/widgets"}
	var keys []string
	for k := range got {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	if !slices.Equal(keys, want) {
		t.Fatalf("items:\n%v\nwant\n%v", keys, want)
	}
	if d := got["claude/skill/tidy"].Description; d != "Keeps code tidy. Use it often." {
		t.Errorf("description: %q", d)
	}
	if got["claude/skill/widgets"].Managed != "synced" || got["claude/plugin/icons@synced"].Managed != "synced" {
		t.Error("managed items not marked")
	}
	if !got["claude/mcp/web"].Local || got["claude/mcp/demo"].Local {
		t.Error("local marks")
	}
	// The same server read from either agent's format compares equal.
	if got["claude/mcp/demo"].Hash != got["agy/mcp/demo"].Hash || got["claude/mcp/web"].Hash != got["agy/mcp/web"].Hash {
		t.Errorf("hashes differ across agents: %+v %+v", got["claude/mcp/web"], got["agy/mcp/web"])
	}
	// A skill on one agent compared with the same on the other.
	if got["claude/skill/tidy"].Hash == got["agy/skill/tidy"].Hash {
		t.Error("different skills compare equal")
	}
}

func TestMCPValuesNeverLeave(t *testing.T) {
	m, _ := newManager(t)
	write(t, filepath.Join(m.Home, ".claude.json"), string(sample(t, "claude/claude-json-mcp.json")))
	ex, err := m.Get(ctx, Claude, MCP, "demo", nil)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(ex)
	if strings.Contains(string(b), `"x"`) || !strings.Contains(string(b), "API_KEY") {
		t.Fatalf("export: %s", b)
	}
	ex, _ = m.Get(ctx, Claude, MCP, "web", nil)
	if b, _ = json.Marshal(ex); strings.Contains(string(b), "Bearer") || !strings.Contains(string(b), "Authorization") {
		t.Fatalf("export: %s", b)
	}
	if _, err := m.Get(ctx, Claude, MCP, "web", map[string]bool{"claude/mcp/web": true}); !errors.Is(err, errs.Forbidden) {
		t.Fatalf("local item exported: %v", err)
	}
	if _, err := m.Get(ctx, Claude, MCP, "nope", nil); !errors.Is(err, errs.NotFound) {
		t.Fatal(err)
	}
}

func TestInstallMCP(t *testing.T) {
	m, f := newManager(t)
	stdio := &Server{Transport: "stdio", Command: "npx", Args: []string{"-y", "pkg"}, Env: []string{"API_KEY"}}
	web := &Server{Transport: "http", URL: "https://example.com/mcp", Headers: []string{"Authorization"}}

	if _, err := m.Put(ctx, Agy, MCP, "demo", Install{Export: Export{Type: MCP, Server: stdio}}); !errors.Is(err, errs.BadRequest) {
		t.Fatalf("without the value: %v", err)
	}
	f.calls = nil
	m.Put(ctx, Agy, MCP, "demo", Install{Export: Export{Type: MCP, Server: stdio}, Values: map[string]string{"API_KEY": "k1"}})
	m.Put(ctx, Agy, MCP, "web", Install{Export: Export{Type: MCP, Server: web}, Values: map[string]string{"Authorization": "Bearer t"}})
	if want := []string{
		"agy mcp add --env API_KEY=k1 demo -- npx -y pkg",
		"agy mcp add --type http --header Authorization: Bearer t web https://example.com/mcp",
	}; !slices.Equal(f.only("agy mcp"), want) {
		t.Fatalf("calls: %q", f.calls)
	}

	f.calls, f.stdin = nil, nil
	m.Put(ctx, Claude, MCP, "web", Install{Export: Export{Type: MCP, Server: web}, Values: map[string]string{"Authorization": "Bearer t"}})
	if len(f.calls) == 0 || f.calls[0] != "claude mcp add-json --scope user web -" || strings.Contains(f.calls[0], "Bearer") {
		t.Fatalf("calls: %q", f.calls)
	}
	var def map[string]any
	json.Unmarshal([]byte(f.stdin[0]), &def)
	if def["type"] != "http" || def["url"] != "https://example.com/mcp" || def["headers"].(map[string]any)["Authorization"] != "Bearer t" {
		t.Fatalf("definition: %s", f.stdin[0])
	}

	// A name that is there needs replace, and Claude's is removed first.
	write(t, filepath.Join(m.Home, ".claude.json"), string(sample(t, "claude/claude-json-mcp.json")))
	if _, err := m.Put(ctx, Claude, MCP, "web", Install{Export: Export{Type: MCP, Server: web}, Values: map[string]string{"Authorization": "x"}}); !errors.Is(err, errs.Conflict) {
		t.Fatalf("overwrote: %v", err)
	}
	f.calls = nil
	m.Put(ctx, Claude, MCP, "web", Install{Export: Export{Type: MCP, Server: web}, Values: map[string]string{"Authorization": "x"}, Replace: true})
	if len(f.calls) < 2 || f.calls[0] != "claude mcp remove --scope user web" {
		t.Fatalf("replace: %q", f.calls)
	}

	for name, s := range map[string]Server{
		"option as command": {Transport: "stdio", Command: "--evil"},
		"file url":          {Transport: "http", URL: "file:///etc/passwd"},
		"sse on agy":        {Transport: "sse", URL: "https://x"},
		"ws on agy":         {Transport: "ws", URL: "wss://x"},
		"oauth on agy":      {Transport: "http", URL: "https://x", OAuth: true},
		"sdk server":        {Transport: "sdk"},
		"bad env name":      {Transport: "stdio", Command: "x", Env: []string{"A=B"}},
	} {
		if _, err := m.Put(ctx, Agy, MCP, "x", Install{Export: Export{Type: MCP, Server: &s}, Values: map[string]string{"A=B": ""}}); !errors.Is(err, errs.BadRequest) {
			t.Errorf("%s: %v", name, err)
		}
	}

	// agy replace removes the existing server first.
	write(t, filepath.Join(m.Home, ".gemini", "config", "mcp_config.json"), string(sample(t, "agy/mcp_config.json")))
	f.calls = nil
	m.Put(ctx, Agy, MCP, "web", Install{Export: Export{Type: MCP, Server: web}, Values: map[string]string{"Authorization": "x"}, Replace: true})
	if len(f.calls) < 2 || f.calls[0] != "agy mcp remove web" {
		t.Fatalf("agy replace: %q", f.calls)
	}
}

func TestMCPCompatibilityMetadata(t *testing.T) {
	m, _ := newManager(t)
	write(t, filepath.Join(m.Home, ".claude.json"), `{
		"mcpServers": {
			"stream": {"type": "sse", "url": "https://example.com/sse"},
			"socket": {"type": "ws", "url": "wss://example.com/ws"},
			"oauth-api": {"type": "http", "url": "https://example.com/mcp", "oauth": {"clientId": "abc", "clientSecret": "SUPER_SECRET"}},
			"builtin": {"type": "sdk"}
		}
	}`)
	items, err := m.List(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]Item{}
	for _, it := range items {
		if it.Type == MCP {
			byName[it.Name] = it
		}
	}
	if got := byName["stream"]; got.Transport != "sse" || got.Incompatible[Agy] == "" || got.Incompatible[Claude] != "" {
		t.Fatalf("sse item: %+v", got)
	}
	if got := byName["socket"]; got.Transport != "ws" || got.Incompatible[Agy] == "" || got.Incompatible[Claude] != "" {
		t.Fatalf("ws item: %+v", got)
	}
	if got := byName["oauth-api"]; got.Transport != "http" || got.Incompatible[Agy] == "" || got.Incompatible[Claude] == "" {
		t.Fatalf("oauth item: %+v", got)
	}
	if got := byName["builtin"]; got.Transport != "sdk" || got.Incompatible[Agy] == "" || got.Incompatible[Claude] == "" {
		t.Fatalf("sdk item: %+v", got)
	}
	// Ensure oauth secret values never leave via Get.
	ex, err := m.Get(ctx, Claude, MCP, "oauth-api", nil)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(ex)
	if strings.Contains(string(b), "SUPER_SECRET") || !ex.Server.OAuth {
		t.Fatalf("oauth export leaked or missed flag: %s", b)
	}
}

func TestSkillCopyAndReplace(t *testing.T) {
	m, _ := newManager(t)
	write(t, filepath.Join(m.Home, ".claude", "skills", "tidy", "SKILL.md"), skillMD)
	write(t, filepath.Join(m.Home, ".claude", "skills", "tidy", "rules", "a.md"), "a")
	ex, err := m.Get(ctx, Claude, Skill, "tidy", nil)
	if err != nil || len(ex.Files) != 2 {
		t.Fatalf("%+v %v", ex, err)
	}
	it, err := m.Put(ctx, Agy, Skill, "tidy", Install{Export: ex})
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(m.Home, ".gemini", "config", "skills", "tidy", "rules", "a.md")); string(b) != "a" {
		t.Fatal("not copied")
	}
	items, _ := m.List(ctx, nil)
	for _, i := range items {
		if i.Key() == "claude/skill/tidy" && i.Hash != it.Hash {
			t.Fatal("copy differs from its source")
		}
	}
	if _, err := m.Put(ctx, Agy, Skill, "tidy", Install{Export: ex}); !errors.Is(err, errs.Conflict) {
		t.Fatalf("overwrote without asking: %v", err)
	}
	ex.Files = ex.Files[:1]
	if _, err := m.Put(ctx, Agy, Skill, "tidy", Install{Export: ex, Replace: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(m.Home, ".gemini", "config", "skills", "tidy", "rules")); !os.IsNotExist(err) {
		t.Fatal("old files left in the replaced skill")
	}
	baks, _ := filepath.Glob(filepath.Join(m.BackupDir, "skills", "agy", "tidy-*", "rules", "a.md"))
	if len(baks) != 1 {
		t.Fatalf("backup: %v", baks)
	}
	if left, _ := filepath.Glob(filepath.Join(m.Home, ".gemini", "config", "skills", ".tofu-new-*")); len(left) != 0 {
		t.Fatalf("temp folders left: %v", left)
	}
}

// Files sent by another device must land inside the skill's folder (S5,
// ADR 0013).
func TestSkillPathsStayInside(t *testing.T) {
	m, _ := newManager(t)
	ok := File{Path: "SKILL.md", Data: []byte("x")}
	for _, p := range []string{"../x", "a/../../x", "/abs", `a\b`, "C:x", "c:/x", "a/./b", "a//b", "", "con", "NUL.txt", "com1.md",
		"lpt9", "x:stream", "dir/", "trail.", "trail ", "a\x00b", strings.Repeat("a/", 300) + "x"} {
		_, err := m.Put(ctx, Claude, Skill, "s", Install{Export: Export{Type: Skill, Files: []File{ok, {Path: p, Data: []byte("x")}}}})
		if !errors.Is(err, errs.BadRequest) {
			t.Errorf("%q: %v", p, err)
		}
	}
	for _, n := range []string{"..", "../x", "a/b", ".hidden", "-x", "x y", strings.Repeat("a", 65)} {
		if _, err := m.Put(ctx, Claude, Skill, n, Install{Export: Export{Type: Skill, Files: []File{ok}}}); !errors.Is(err, errs.BadRequest) {
			t.Errorf("name %q: %v", n, err)
		}
	}
	if _, err := m.Put(ctx, Claude, Skill, "s", Install{Export: Export{Type: Skill, Files: []File{{Path: "README.md"}}}}); !errors.Is(err, errs.BadRequest) {
		t.Errorf("no SKILL.md: %v", err)
	}
	if _, err := m.Put(ctx, Claude, Skill, "s", Install{Export: Export{Type: Skill, Files: []File{ok, {Path: "skill.MD"}}}}); !errors.Is(err, errs.BadRequest) {
		t.Errorf("same file twice: %v", err)
	}
	if ents, _ := os.ReadDir(filepath.Dir(m.Home)); len(ents) == 0 {
		t.Fatal("temp dir gone")
	}
	if _, err := os.Stat(filepath.Join(m.Home, ".claude", "skills", "s")); !os.IsNotExist(err) {
		t.Fatal("a refused skill was written")
	}
}

func TestSkillLinks(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("uses junctions")
	}
	m, _ := newManager(t)
	outside := t.TempDir()
	write(t, filepath.Join(outside, "secret.txt"), "secret")
	write(t, filepath.Join(m.Home, ".claude", "skills", "tidy", "SKILL.md"), skillMD)
	junction := func(link, target string) {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
			t.Fatalf("mklink: %v %s", err, out)
		}
	}
	junction(filepath.Join(m.Home, ".claude", "skills", "tidy", "out"), outside)
	ex, err := m.Get(ctx, Claude, Skill, "tidy", nil)
	if err != nil || len(ex.Files) != 1 {
		t.Fatalf("a linked folder was read: %+v %v", ex.Files, err)
	}
	// agy's skills folder is a link out of the home: nothing is written through it.
	os.MkdirAll(filepath.Join(m.Home, ".gemini", "config"), 0o755)
	junction(filepath.Join(m.Home, ".gemini", "config", "skills"), outside)
	if _, err := m.Put(ctx, Agy, Skill, "tidy", Install{Export: ex}); !errors.Is(err, errs.Forbidden) {
		t.Fatalf("wrote through a link: %v", err)
	}
	if ents, _ := os.ReadDir(outside); len(ents) != 1 {
		t.Fatalf("outside changed: %v", ents)
	}
}

func TestPlugins(t *testing.T) {
	m, f := newManager(t)
	ref, err := m.exportPlugin(ctx, Claude, "example-plugin@example-market")
	if err != nil || ref.Marketplace.Repo != "example/plugin" || ref.Version != "0.5.0" {
		t.Fatalf("%+v %v", ref, err)
	}
	if _, err := m.Get(ctx, Claude, Plugin, "icons@synced", nil); !errors.Is(err, errs.Forbidden) {
		t.Fatalf("synced exported: %v", err)
	}
	if _, err := m.Get(ctx, Agy, Plugin, "x@y", nil); !errors.Is(err, errs.BadRequest) {
		t.Fatalf("agy plugin: %v", err)
	}
	// The target lacks the marketplace: it is added first.
	f.out["claude plugin marketplace list"] = `[{"name":"claude-plugins-official","source":"github","repo":"anthropics/claude-plugins-official"}]`
	f.calls = nil
	m.Put(ctx, Claude, Plugin, ref.ID, Install{Export: Export{Type: Plugin, Plugin: ref}})
	if len(f.calls) < 3 || f.calls[1] != "claude plugin marketplace add example/plugin" || f.calls[2] != "claude plugin install --scope user example-plugin@example-market" {
		t.Fatalf("calls: %q", f.calls)
	}
	bad := *ref
	bad.Marketplace = Marketplace{Name: "example-market", Source: "directory", URL: "C:/x"}
	if _, err := m.Put(ctx, Claude, Plugin, ref.ID, Install{Export: Export{Type: Plugin, Plugin: &bad}}); !errors.Is(err, errs.Conflict) {
		t.Fatalf("local marketplace: %v", err)
	}
	bad.Marketplace = Marketplace{Name: "other", Source: "github", Repo: "a/b"}
	if _, err := m.Put(ctx, Claude, Plugin, ref.ID, Install{Export: Export{Type: Plugin, Plugin: &bad}}); !errors.Is(err, errs.BadRequest) {
		t.Fatalf("marketplace not the id's: %v", err)
	}
}
