package files

import (
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/krilinxito/tofu/daemon/internal/errs"
)

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func etagOf(t *testing.T, root, rel string) string {
	t.Helper()
	w := httptest.NewRecorder()
	if err := Serve(w, httptest.NewRequest("GET", "/", nil), root, rel); err != nil {
		t.Fatal(err)
	}
	return w.Header().Get("ETag")
}

func TestWrite(t *testing.T) {
	root, outside := tree(t)
	p := filepath.Join(root, "src", "main.go")
	tag := etagOf(t, root, "src/main.go")
	next, err := Write(root, "src/main.go", tag, []byte("package other\r\n"))
	if err != nil || read(t, p) != "package other\r\n" || next != etagOf(t, root, "src/main.go") || next == tag {
		t.Fatal(next, err)
	}
	// Someone else's version is never overwritten.
	if _, err := Write(root, "src/main.go", tag, []byte("mine")); !errors.Is(err, errs.Conflict) {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(outside, "x.txt"), []byte("x"), 0o644)
	for rel, want := range map[string]error{
		"../outside/x.txt": errs.BadRequest, "src": errs.BadRequest, "new.txt": errs.NotFound, ".env": errs.Forbidden,
		".git/config": errs.Forbidden, ".claude/.credentials.json": errs.Forbidden, "C:/x": errs.BadRequest,
	} {
		if _, err := Write(root, rel, ETag([]byte("x")), []byte("y")); !errors.Is(err, want) {
			t.Errorf("%s: %v", rel, err)
		}
	}
	if _, err := Write(root, "README.md", "", []byte("y")); !errors.Is(err, errs.BadRequest) {
		t.Fatal("a write must say what it replaces:", err)
	}
	if read(t, filepath.Join(root, ".git", "config")) != "[core]\n" || read(t, filepath.Join(root, "README.md")) != "# hi\n" {
		t.Fatal("a refused write changed something")
	}
	des, _ := os.ReadDir(filepath.Join(root, "src"))
	if len(des) != 1 {
		t.Fatal("temporary files left behind", des)
	}
}

func TestWriteReadOnly(t *testing.T) {
	root, _ := tree(t)
	p := filepath.Join(root, "README.md")
	os.Chmod(p, 0o444)
	defer os.Chmod(p, 0o644)
	if _, err := Write(root, "README.md", ETag([]byte("# hi\n")), []byte("x")); !errors.Is(err, errs.Forbidden) || read(t, p) != "# hi\n" {
		t.Fatal(err)
	}
}

const env = "# Keys for dev\r\n" +
	"API_KEY=sk-123 # mine\r\n" +
	"\r\n" +
	"# OLD_KEY=sk-000\r\n" +
	"export NAME = \"two words\"\r\n" +
	"CERT=\"-----BEGIN X-----\r\nabc\r\n-----END X-----\"\r\n" +
	"EMPTY=\r\n" +
	"# was sk-abcdefghij1234567890XYZ\r\n" +
	"# -----------------------------\r\n" +
	"stray text"

func envFile(t *testing.T, body string) (root, p string) {
	root = t.TempDir()
	p = filepath.Join(root, ".env")
	os.WriteFile(p, []byte(body), 0o600)
	return root, p
}

func TestSecretsAreMasked(t *testing.T) {
	root, _ := envFile(t, env)
	f, err := Secrets(root, ".env")
	if err != nil || !f.Editable {
		t.Fatal(f, err)
	}
	var got []string
	for _, l := range f.Lines {
		s := l.Kind + ":" + l.Key + l.Text
		if l.Off {
			s += " off"
		}
		if l.Empty {
			s += " empty"
		}
		got = append(got, s)
	}
	want := "text:# Keys for dev|value:API_KEY|text:|value:OLD_KEY off|value:NAME|value:CERT|value:EMPTY empty|hidden:|text:# -----------------------------|hidden:"
	if strings.Join(got, "|") != want {
		t.Fatalf("\n%s\n%s", strings.Join(got, "|"), want)
	}
	for line, want := range map[int]string{1: "sk-123 # mine", 3: "sk-000", 4: `"two words"`, 5: "\"-----BEGIN X-----\r\nabc\r\n-----END X-----\"", 6: "", 9: "stray text"} {
		if v, err := Reveal(root, ".env", f.ETag, line); err != nil || v != want {
			t.Errorf("%d: %q %v", line, v, err)
		}
	}
	if _, err := Reveal(root, ".env", ETag([]byte("old")), 1); !errors.Is(err, errs.Conflict) {
		t.Fatal("lines may have moved:", err)
	}
	if _, err := Reveal(root, ".env", f.ETag, 99); !errors.Is(err, errs.BadRequest) {
		t.Fatal(err)
	}
}

func TestChangeSecrets(t *testing.T) {
	root, p := envFile(t, env)
	line := func(n int) *int { return &n }
	tag := ETag([]byte(env))
	do := func(c SecretChange) error {
		f, err := ChangeSecret(root, ".env", tag, c)
		if err == nil {
			tag = f.ETag
		}
		return err
	}
	if err := do(SecretChange{Line: line(1), Value: " sk-new \n"}); err != nil {
		t.Fatal(err)
	}
	if want := strings.Replace(env, "sk-123 # mine", "sk-new", 1); read(t, p) != want {
		t.Fatalf("only that value may change: %q", read(t, p))
	}
	if err := do(SecretChange{Line: line(6), Value: "a b"}); err != nil || !strings.Contains(read(t, p), "\r\nEMPTY=a b\r\n") {
		t.Fatal(err)
	}
	if err := do(SecretChange{Key: "NEW", Value: `"x"`}); err != nil || !strings.HasSuffix(read(t, p), "stray text\r\nNEW=\"x\"\r\n") {
		t.Fatal(err, read(t, p))
	}
	if err := do(SecretChange{Line: line(5), Remove: true}); err != nil || strings.Contains(read(t, p), "END X") || !strings.Contains(read(t, p), "words\"\r\nEMPTY") {
		t.Fatal(err, read(t, p))
	}
	before := read(t, p)
	for name, c := range map[string]SecretChange{
		"a line break adds lines":  {Line: line(1), Value: "a\nEVIL=1"},
		"an open quote swallows":   {Line: line(1), Value: `"open`},
		"a comment has no value":   {Line: line(0), Value: "x"},
		"bad name":                 {Key: "A B", Value: "x"},
		"a name with a line break": {Key: "A\nB", Value: "x"},
		"no such line":             {Line: line(50), Value: "x"},
	} {
		if err := do(c); !errors.Is(err, errs.BadRequest) {
			t.Errorf("%s: %v", name, err)
		}
	}
	tag = "\"old\""
	if err := do(SecretChange{Line: line(1), Value: "x"}); !errors.Is(err, errs.Conflict) {
		t.Fatal(err)
	}
	if read(t, p) != before {
		t.Fatal("a refused change changed the file")
	}
}

func TestOtherSecretFiles(t *testing.T) {
	root := t.TempDir()
	pem := "note\n-----BEGIN RSA PRIVATE KEY-----\nabc\n-----END RSA PRIVATE KEY-----\n"
	os.WriteFile(filepath.Join(root, "a.key"), []byte(pem), 0o600)
	os.WriteFile(filepath.Join(root, "a.pfx"), []byte{1, 0, 2}, 0o600)
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("x"), 0o600)
	f, err := Secrets(root, "a.key")
	if err != nil || f.Editable || len(f.Lines) != 2 || f.Lines[0].Kind != "hidden" || f.Lines[1].Key != "RSA PRIVATE KEY" {
		t.Fatalf("%+v %v", f, err)
	}
	if v, _ := Reveal(root, "a.key", f.ETag, 1); v != strings.TrimSuffix(strings.TrimPrefix(pem, "note\n"), "\n") {
		t.Fatalf("%q", v)
	}
	if _, err := ChangeSecret(root, "a.key", f.ETag, SecretChange{Key: "A"}); !errors.Is(err, errs.BadRequest) {
		t.Fatal(err)
	}
	if f, err := Secrets(root, "a.pfx"); err != nil || !f.Binary || len(f.Lines) != 0 {
		t.Fatalf("%+v %v", f, err)
	}
	for _, rel := range []string{"a.txt", "../a.key", "."} {
		if _, err := Secrets(root, rel); !errors.Is(err, errs.BadRequest) {
			t.Error(rel, err)
		}
	}
}

func TestLook(t *testing.T) {
	root, outside := tree(t)
	a, f := Look(root, "src"), Look(root, "src/main.go")
	if a == "" || f == "" || a != Look(root, "src") {
		t.Fatal(a, f)
	}
	os.WriteFile(filepath.Join(root, "src", "main.go"), []byte("longer than before\n"), 0o644)
	if Look(root, "src") == a || Look(root, "src/main.go") == f {
		t.Fatal("a change wasn't noticed")
	}
	a = Look(root, "src")
	os.Remove(filepath.Join(root, "src", "main.go"))
	if Look(root, "src") == a || Look(root, "src/main.go") != "" {
		t.Fatal("a deletion wasn't noticed")
	}
	for _, rel := range []string{"../outside", outside, ".claude/.credentials.json"} {
		if Look(root, rel) != "" {
			t.Error("looked outside:", rel)
		}
	}
}
