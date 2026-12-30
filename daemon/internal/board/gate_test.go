package board

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type gateRepo struct {
	t   *testing.T
	dir string
}

func (g gateRepo) git(args ...string) {
	g.t.Helper()
	c := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
	c.Dir = g.dir
	if out, err := c.CombinedOutput(); err != nil {
		g.t.Fatalf("git %v: %s", args, out)
	}
}

func (g gateRepo) write(p string) {
	g.t.Helper()
	f := filepath.Join(g.dir, filepath.FromSlash(p))
	if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		g.t.Fatal(err)
	}
	if err := os.WriteFile(f, []byte("x\n"), 0o644); err != nil {
		g.t.Fatal(err)
	}
}

func (g gateRepo) commit(files ...string) {
	g.t.Helper()
	for _, f := range files {
		g.write(f)
	}
	g.git("add", ".")
	g.git("commit", "-m", "c")
}

func newGateRepo(t *testing.T) gateRepo {
	g := gateRepo{t, t.TempDir()}
	g.git("init", "-b", "main")
	g.commit("README")
	return g
}

func TestGateSharedCheckoutWarnsOnly(t *testing.T) {
	g := newGateRepo(t)
	g.write("api/a.go") // another role, in the same checkout
	g.write("ui/b.ts")
	rep := CheckDiffGate(context.Background(), g.dir, "ui/")
	if len(rep.HardIssues) != 0 {
		t.Fatalf("blocked for someone else's file: %v", rep.HardIssues)
	}
	if len(rep.OutOfScope) != 1 || !strings.Contains(strings.Join(rep.Warnings, "\n"), "api/a.go") {
		t.Fatalf("expected a warning naming api/a.go: %+v", rep)
	}
}

func TestGateWorktreeUsesItsRealBase(t *testing.T) {
	g := newGateRepo(t)
	g.git("checkout", "-b", "feature")
	g.commit("api/user.go") // the user's own work, before the worktree
	wt := gateRepo{t, filepath.Join(t.TempDir(), "ui-1")}
	g.git("worktree", "add", "-b", "tofu/ui-1", wt.dir)
	wt.commit("ui/b.ts")
	g.commit("api/later.go") // the user goes on

	rep := CheckDiffGate(context.Background(), wt.dir, "ui/")
	if len(rep.HardIssues) != 0 || len(rep.Files) != 1 {
		t.Fatalf("expected only ui/b.ts: %+v", rep)
	}
	wt.commit("api/mine.go")
	rep = CheckDiffGate(context.Background(), wt.dir, "ui/")
	if len(rep.HardIssues) != 1 || len(rep.OutOfScope) != 1 || rep.OutOfScope[0] != "api/mine.go" {
		t.Fatalf("a real violation in a worktree must block: %+v", rep)
	}
}
