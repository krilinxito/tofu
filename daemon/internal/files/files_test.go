package files

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/krilinxito/tofu/daemon/internal/errs"
)

// tree builds:
//
//	outside/secret.txt
//	root/README.md, root/src/main.go, root/.env, root/.git/config,
//	root/node_modules/x/index.js, root/.claude/.credentials.json
func tree(t *testing.T) (root, outside string) {
	t.Helper()
	base := t.TempDir()
	root, outside = filepath.Join(base, "root"), filepath.Join(base, "outside")
	files := map[string]string{
		filepath.Join(outside, "secret.txt"):                      "outside",
		filepath.Join(root, "README.md"):                          "# hi\n",
		filepath.Join(root, "src", "main.go"):                     "package main\n",
		filepath.Join(root, ".env"):                               "TOKEN=abc\n",
		filepath.Join(root, ".git", "config"):                     "[core]\n",
		filepath.Join(root, "node_modules", "x", "index.js"):      "x",
		filepath.Join(root, ".claude", ".credentials.json"):       `{"t":1}`,
		filepath.Join(root, "a", "b", "deep.txt"):                 "deep",
		filepath.Join(root, "space name", "file with spaces.txt"): "s",
	}
	for p, body := range files {
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root, outside
}

func TestResolveAllowed(t *testing.T) {
	root, _ := tree(t)
	realRoot := root
	cases := map[string]string{
		"":                                realRoot,
		".":                               realRoot,
		"README.md":                       filepath.Join(realRoot, "README.md"),
		"src/main.go":                     filepath.Join(realRoot, "src", "main.go"),
		"./src//main.go":                  filepath.Join(realRoot, "src", "main.go"),
		`src\main.go`:                     filepath.Join(realRoot, "src", "main.go"),
		"space name/file with spaces.txt": filepath.Join(realRoot, "space name", "file with spaces.txt"),
	}
	for rel, want := range cases {
		got, err := Resolve(root, rel)
		if err != nil || !strings.EqualFold(got, want) {
			t.Errorf("Resolve(%q) = %q, %v; want %q", rel, got, err, want)
		}
	}
}

func TestResolveRejected(t *testing.T) {
	root, outside := tree(t)
	cases := map[string]error{
		"..":                        errs.BadRequest,
		"../outside/secret.txt":     errs.BadRequest,
		"src/../../outside":         errs.BadRequest,
		`src\..\..\outside`:         errs.BadRequest,
		"/etc/passwd":               errs.BadRequest,
		`\Windows\win.ini`:          errs.BadRequest,
		"C:/Windows/win.ini":        errs.BadRequest,
		"C:secret":                  errs.BadRequest,
		`\\server\share\x`:          errs.BadRequest,
		"//server/share/x":          errs.BadRequest,
		"README.md:stream":          errs.BadRequest,
		"bad\x00name":               errs.BadRequest,
		outside:                     errs.BadRequest, // absolute path to elsewhere
		"missing.txt":               errs.NotFound,
		".claude/.credentials.json": errs.Forbidden,
	}
	for rel, want := range cases {
		if _, err := Resolve(root, rel); !errors.Is(err, want) {
			t.Errorf("Resolve(%q): got %v, want %v", rel, err, want)
		}
	}
}

func TestSymlinkEscape(t *testing.T) {
	root, outside := tree(t)
	link := filepath.Join(root, "escape")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlinks not available: %v", err)
	}
	inside := filepath.Join(root, "inner-link")
	os.Symlink(filepath.Join(root, "src"), inside)

	if _, err := Resolve(root, "escape/secret.txt"); !errors.Is(err, errs.Forbidden) {
		t.Fatalf("symlink escape: %v", err)
	}
	if _, err := Resolve(root, "inner-link/main.go"); err != nil {
		t.Fatalf("symlink inside the project should work: %v", err)
	}
	es, _ := List(root, "", false)
	for _, e := range es {
		if e.Name == "escape" {
			t.Fatal("escaping symlink must not be listed")
		}
	}
}

// Junctions need no privileges on Windows, so they are the realistic escape.
func TestJunctionEscape(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("windows only")
	}
	root, outside := tree(t)
	link := filepath.Join(root, "junction")
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, outside).CombinedOutput(); err != nil {
		t.Skipf("mklink /J: %v %s", err, out)
	}
	if _, err := Resolve(root, "junction/secret.txt"); !errors.Is(err, errs.Forbidden) {
		t.Fatalf("junction escape: %v", err)
	}
	if _, err := Resolve(root, "junction"); !errors.Is(err, errs.Forbidden) {
		t.Fatalf("junction itself: %v", err)
	}
	// A junction that stays inside the project works.
	inner := filepath.Join(root, "inner-junction")
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", inner, filepath.Join(root, "src")).CombinedOutput(); err != nil {
		t.Fatalf("mklink /J: %v %s", err, out)
	}
	if p, err := Resolve(root, "inner-junction/main.go"); err != nil || !strings.HasSuffix(p, filepath.Join("src", "main.go")) {
		t.Fatalf("inner junction: %q %v", p, err)
	}
	// Listings show the inner junction but never the escaping one.
	es, _ := List(root, "", false)
	var names []string
	for _, e := range es {
		names = append(names, e.Name)
	}
	if got := strings.Join(names, ","); strings.Contains(got, "junction,") && !strings.Contains(got, "inner-junction") || strings.Contains(","+got+",", ",junction,") {
		t.Fatalf("listing: %s", got)
	}
	// SearchPaths and TakeSnapshot must NOT follow junctions outside project root.
	hits, err := SearchPaths(root, "secret", 20)
	if err != nil {
		t.Fatalf("SearchPaths: %v", err)
	}
	for _, h := range hits {
		if strings.Contains(h, "secret") || strings.Contains(h, "junction") {
			t.Fatalf("SearchPaths leaked escaping junction path: %v", hits)
		}
	}
	snap := TakeSnapshot(root)
	for p := range snap.entries {
		if strings.Contains(p, "secret") {
			t.Fatalf("TakeSnapshot leaked escaping junction path: %s", p)
		}
	}
}

func TestList(t *testing.T) {
	root, _ := tree(t)
	es, err := List(root, "", false)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range es {
		names = append(names, e.Name)
	}
	got := strings.Join(names, ",")
	// Folders first; .git and node_modules ignored; credentials never listed.
	if got != ".claude,a,space name,src,.env,README.md" {
		t.Fatalf("listing: %s", got)
	}
	for _, e := range es {
		if e.Name == ".env" && !e.Secret {
			t.Fatal(".env should be flagged secret")
		}
		if e.Name == "src" && (e.Type != "dir" || e.Path != "src") {
			t.Fatalf("%+v", e)
		}
	}
	all, _ := List(root, "", true)
	if len(all) != len(es)+2 {
		t.Fatalf("all=true should add .git and node_modules: %d vs %d", len(all), len(es))
	}
	sub, err := List(root, "a/b", false)
	if err != nil || len(sub) != 1 || sub[0].Path != "a/b/deep.txt" || sub[0].Size != 4 {
		t.Fatalf("nested: %+v %v", sub, err)
	}
	cl, _ := List(root, ".claude", false)
	if len(cl) != 0 {
		t.Fatalf("credentials listed: %+v", cl)
	}
	if _, err := List(root, "README.md", false); !errors.Is(err, errs.BadRequest) {
		t.Fatal("listing a file should be a bad request")
	}
	if _, err := List(root, "../outside", false); !errors.Is(err, errs.BadRequest) {
		t.Fatal("listing outside should be refused")
	}
}

func TestServe(t *testing.T) {
	root, _ := tree(t)
	w := httptest.NewRecorder()
	if err := Serve(w, httptest.NewRequest("GET", "/", nil), root, "README.md"); err != nil {
		t.Fatal(err)
	}
	if w.Body.String() != "# hi\n" || !strings.Contains(w.Header().Get("Content-Security-Policy"), "sandbox") || w.Header().Get("Last-Modified") == "" {
		t.Fatalf("%d %q %v", w.Code, w.Body.String(), w.Header())
	}
	// Range requests (audio/video/pdf seeking).
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Range", "bytes=2-3")
	w = httptest.NewRecorder()
	Serve(w, r, root, "README.md")
	if w.Code != http.StatusPartialContent || w.Body.String() != "hi" {
		t.Fatalf("range: %d %q", w.Code, w.Body.String())
	}
	if err := Serve(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil), root, ".env"); !errors.Is(err, errs.Forbidden) {
		t.Fatalf("secret: %v", err)
	}
	if err := Serve(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil), root, "src"); !errors.Is(err, errs.BadRequest) {
		t.Fatalf("folder: %v", err)
	}
}

func TestClassifiers(t *testing.T) {
	for _, p := range []string{`C:\u\.claude\.credentials.json`, "/home/u/.gemini/oauth_creds.json", "/x/.gemini/antigravity-cli/token.json", "/h/.git-credentials", "/h/.netrc"} {
		if !IsCredential(filepath.FromSlash(p)) {
			t.Errorf("credential not detected: %s", p)
		}
	}
	for _, p := range []string{"/x/.claude/settings.json", "/x/.gemini/settings.json", "/x/credentials.md"} {
		if IsCredential(filepath.FromSlash(p)) {
			t.Errorf("false credential: %s", p)
		}
	}
	for _, p := range []string{".env", ".env.local", "server.key", "cert.PEM", "id_ed25519", "id_rsa"} {
		if !IsSecret(p) {
			t.Errorf("secret not detected: %s", p)
		}
	}
	for _, p := range []string{"env.go", "id_rsa.pub", "keys.md", "README.md"} {
		if IsSecret(p) {
			t.Errorf("false secret: %s", p)
		}
	}
}
