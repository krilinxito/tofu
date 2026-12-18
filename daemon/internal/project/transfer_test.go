package project

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/krilinxito/tofu/daemon/internal/errs"
)

func cleanupWritableDir(t *testing.T, dir string) {
	t.Helper()
	t.Cleanup(func() {
		_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			_ = os.Chmod(p, 0o700)
			return nil
		})
	})
}

func TestTransferRoundTripNonGitAndSecrets(t *testing.T) {
	m, _, _ := newManager(t)
	ctx := context.Background()

	src := filepath.Join(t.TempDir(), "src-app")
	if err := os.MkdirAll(filepath.Join(src, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(src, "node_modules", "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(src, ".tofu", "worktrees", "wt1"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(src, ".tofu", "attachments"), 0o755); err != nil {
		t.Fatal(err)
	}

	write := func(rel, content string) {
		t.Helper()
		p := filepath.Join(src, filepath.FromSlash(rel))
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("README.md", "# Hello Tofu\n")
	write("sub/main.go", "package main\n")
	write("node_modules/pkg/index.js", "skip me")
	write(".DS_Store", "skip me")
	write(".tofu/worktrees/wt1/a.txt", "skip wt")
	write(".tofu/attachments/pic.png", "skip attach")

	// Secret files MUST NEVER be exported and MUST be counted in SkippedSecrets.
	write(".env", "API_KEY=supersecret\n")
	write(".env.local", "DB_PASS=secret2\n")
	write("id_rsa", "-----BEGIN OPENSSH PRIVATE KEY-----\n")
	write("sub/secret.pem", "-----BEGIN PRIVATE KEY-----\n")

	var buf bytes.Buffer
	summary, err := ExportArchive(ctx, src, &buf)
	if err != nil {
		t.Fatalf("ExportArchive: %v", err)
	}
	if summary.Files != 2 {
		t.Fatalf("summary.Files = %d, want 2 (%+v)", summary.Files, summary)
	}
	if summary.SkippedSecrets != 4 {
		t.Fatalf("summary.SkippedSecrets = %d, want 4 (%+v)", summary.SkippedSecrets, summary)
	}
	if summary.HasGitBundle {
		t.Fatalf("expected HasGitBundle=false for non-git project")
	}

	// Verify none of the secrets or skipped directories appear in the tar stream.
	gz, err := gzip.NewReader(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		for _, forbidden := range []string{".env", "id_rsa", "secret.pem", "node_modules", ".DS_Store", "worktrees", "attachments"} {
			if strings.Contains(hdr.Name, forbidden) {
				t.Fatalf("archive unexpectedly contains %q (matched %q)", hdr.Name, forbidden)
			}
		}
	}
	_ = gz.Close()

	// Import into a fresh home folder.
	home := t.TempDir()
	res, err := ImportArchive(ctx, m, home, "imported-app", "imported-app", bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatalf("ImportArchive: %v", err)
	}
	if res.Files != 2 || res.RestoredGit {
		t.Fatalf("unexpected ImportResult: %+v", res)
	}
	if res.Project.ID != "imported-app" || res.Project.Root != filepath.Join(home, "imported-app") {
		t.Fatalf("unexpected project: %+v", res.Project)
	}
	gotReadme, err := os.ReadFile(filepath.Join(res.Project.Root, "README.md"))
	if err != nil || string(gotReadme) != "# Hello Tofu\n" {
		t.Fatalf("README mismatch: %q %v", gotReadme, err)
	}
	gotMain, err := os.ReadFile(filepath.Join(res.Project.Root, "sub", "main.go"))
	if err != nil || string(gotMain) != "package main\n" {
		t.Fatalf("main.go mismatch: %q %v", gotMain, err)
	}
	for _, secret := range []string{".env", ".env.local", "id_rsa", filepath.Join("sub", "secret.pem")} {
		if _, err := os.Stat(filepath.Join(res.Project.Root, secret)); !os.IsNotExist(err) {
			t.Fatalf("secret %s unexpectedly exists after import", secret)
		}
	}

	// Re-importing into the same non-empty folder must fail with Conflict.
	if _, err := ImportArchive(ctx, m, home, "imported-app", "imported-app-2", bytes.NewReader(buf.Bytes())); !errors.Is(err, errs.Conflict) {
		t.Fatalf("non-empty target: got %v, want Conflict", err)
	}
}

func TestTransferRoundTripGit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	m, _, _ := newManager(t)
	ctx := context.Background()

	src := gitRepo(t, true)
	cleanupWritableDir(t, src)

	// Add a second commit and an uncommitted edit plus a secret.
	if err := os.WriteFile(filepath.Join(src, "b.txt"), []byte("hello git\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com",
			"GIT_CONFIG_NOSYSTEM=1", "MSYS_NO_PATHCONV=1",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	runGit(src, "add", "b.txt")
	runGit(src, "commit", "-q", "-m", "second commit")
	if err := os.WriteFile(filepath.Join(src, ".env"), []byte("TOKEN=123\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	summary, err := ExportArchive(ctx, src, &buf)
	if err != nil {
		t.Fatalf("ExportArchive git: %v", err)
	}
	if !summary.HasGitBundle || summary.SkippedSecrets != 1 || summary.Files != 2 {
		t.Fatalf("unexpected git export summary: %+v", summary)
	}

	home := t.TempDir()
	cleanupWritableDir(t, home)

	res, err := ImportArchive(ctx, m, home, "git-imported", "", bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatalf("ImportArchive git: %v", err)
	}
	if !res.RestoredGit || res.Files != 2 || res.Project.VCS != "git" {
		t.Fatalf("unexpected git import result: %+v", res)
	}
	if _, err := os.Stat(filepath.Join(res.Project.Root, transferBundleName)); !os.IsNotExist(err) {
		t.Fatalf("transfer bundle file was not cleaned up")
	}
	logOut := runGit(res.Project.Root, "log", "--oneline")
	if !strings.Contains(logOut, "second commit") || !strings.Contains(logOut, "first") {
		t.Fatalf("git history not restored: %q", logOut)
	}
}

func makeMaliciousTarGz(t *testing.T, entries []struct {
	hdr  tar.Header
	body string
}) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		h := e.hdr
		if h.Typeflag == 0 {
			h.Typeflag = tar.TypeReg
		}
		if h.Typeflag == tar.TypeReg {
			h.Size = int64(len(e.body))
			if h.Mode == 0 {
				h.Mode = 0o644
			}
		}
		if err := tw.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg && len(e.body) > 0 {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestTransferPathTraversalRejection(t *testing.T) {
	m, _, _ := newManager(t)
	ctx := context.Background()
	home := t.TempDir()

	validTar := makeMaliciousTarGz(t, []struct {
		hdr  tar.Header
		body string
	}{
		{hdr: tar.Header{Name: "ok.txt"}, body: "hello"},
	})

	// Bad folderName values must be rejected.
	for _, badFolder := range []string{"", "../evil", `..\evil`, `C:\evil`, "/abs/evil", ".hidden", "sub/.hidden", "CON", "NUL", "com1", "a/b/../c"} {
		_, err := ImportArchive(ctx, m, home, badFolder, "", bytes.NewReader(validTar))
		if !errors.Is(err, errs.BadRequest) {
			t.Errorf("folderName %q: got %v, want BadRequest", badFolder, err)
		}
	}

	// Malicious tar entries must be rejected.
	cases := []struct {
		name  string
		entry tar.Header
		body  string
	}{
		{name: "dot-dot", entry: tar.Header{Name: "../escape.txt"}, body: "bad"},
		{name: "nested-dot-dot", entry: tar.Header{Name: "a/../../escape.txt"}, body: "bad"},
		{name: "absolute", entry: tar.Header{Name: "/abs/path.txt"}, body: "bad"},
		{name: "backslash", entry: tar.Header{Name: `a\b.txt`}, body: "bad"},
		{name: "symlink", entry: tar.Header{Name: "link", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"}},
		{name: "hardlink", entry: tar.Header{Name: "hlink", Typeflag: tar.TypeLink, Linkname: "ok.txt"}},
		{name: "reserved-nul", entry: tar.Header{Name: "NUL.txt"}, body: "bad"},
		{name: "reserved-con", entry: tar.Header{Name: "sub/CON"}, body: "bad"},
		{name: "secret-env", entry: tar.Header{Name: ".env"}, body: "SECRET=1"},
		{name: "git-hook", entry: tar.Header{Name: ".git/hooks/post-checkout"}, body: "#!/bin/sh"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			archive := makeMaliciousTarGz(t, []struct {
				hdr  tar.Header
				body string
			}{
				{hdr: tc.entry, body: tc.body},
			})
			folder := "target-" + tc.name
			_, err := ImportArchive(ctx, m, home, folder, "", bytes.NewReader(archive))
			if !errors.Is(err, errs.BadRequest) {
				t.Fatalf("malicious entry %s: got %v, want BadRequest", tc.name, err)
			}
			// Verify cleanup removed the target folder on failure.
			if _, statErr := os.Stat(filepath.Join(home, folder)); !os.IsNotExist(statErr) {
				t.Fatalf("target folder %s should have been cleaned up after failed import", folder)
			}
		})
	}
}
