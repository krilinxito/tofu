package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeConf(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestMissingFileGivesDefaults(t *testing.T) {
	c, err := LoadFile(filepath.Join(t.TempDir(), "nope.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != DefaultListen || c.Mux.Backend != "auto" || c.Mux.ServerName != "tofu" || c.Device.Name == "" {
		t.Fatalf("bad defaults: %+v", c)
	}
	if !c.AgentEnabled("claude") {
		t.Fatal("agents enabled by default")
	}
	if c.Retention() != DefaultRetentionDays {
		t.Fatal("default retention")
	}
}

func TestParse(t *testing.T) {
	root := t.TempDir()
	c, err := LoadFile(writeConf(t, `
owner_login = "me@example.com"
[device]
name = "pc"
[mux]
backend = "psmux"
[[projects]]
slug = "tofu"
root = '`+root+`'
[agents.agy]
enabled = false
[agents.claude]
command = "C:/bin/claude.exe"
`))
	if err != nil {
		t.Fatal(err)
	}
	if c.Device.Name != "pc" || c.Mux.Backend != "psmux" || len(c.Projects) != 1 || c.Projects[0].Root != root {
		t.Fatalf("parsed: %+v", c)
	}
	if c.AgentEnabled("agy") || !c.AgentEnabled("claude") {
		t.Fatal("agent enabled flags")
	}
	if c.AgentCommand("claude", "claude") != "C:/bin/claude.exe" || c.AgentCommand("agy", "agy") != "agy" {
		t.Fatal("agent command override")
	}
}

func TestValidation(t *testing.T) {
	root := t.TempDir()
	cases := map[string]string{
		"public bind":    `listen = "0.0.0.0:47800"`,
		"localhost bind": `listen = "localhost:47800"`,
		"bad backend":    "[mux]\nbackend = \"screen\"",
		"bad slug":       "[[projects]]\nslug = \"My Proj\"\nroot = '" + root + "'",
		"relative root":  "[[projects]]\nslug = \"a\"\nroot = \"rel/dir\"",
		"neg retention":  "[sessions]\nretention_days = -1",
		"dup slug":       "[[projects]]\nslug = \"a\"\nroot = '" + root + "'\n[[projects]]\nslug = \"a\"\nroot = '" + root + "'",
	}
	for name, body := range cases {
		if _, err := LoadFile(writeConf(t, body)); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestValidSlug(t *testing.T) {
	for _, s := range []string{"tofu", "a", "my-app2"} {
		if !ValidSlug(s) {
			t.Errorf("%q should be valid", s)
		}
	}
	for _, s := range []string{"", "-a", "A", "a.b", "a:b", "a b", strings.Repeat("a", 41)} {
		if ValidSlug(s) {
			t.Errorf("%q should be invalid", s)
		}
	}
}

func TestDirOverrides(t *testing.T) {
	t.Setenv(EnvConfigDir, "X")
	t.Setenv(EnvDataDir, "Y")
	if d, _ := ConfigDir(); d != "X" {
		t.Fatal(d)
	}
	if d, _ := DataDir(); d != "Y" {
		t.Fatal(d)
	}
}

func TestRetentionZeroMeansForever(t *testing.T) {
	c, err := LoadFile(writeConf(t, "[sessions]\nretention_days = 0"))
	if err != nil || c.Retention() != 0 {
		t.Fatalf("%v %v", c, err)
	}
}
