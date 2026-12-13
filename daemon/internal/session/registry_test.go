package session

import (
	"context"
	"errors"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/mux"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

func setup(t *testing.T) (*Registry, *mux.Fake, *store.Store) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "tofu.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	st.UpsertProject(context.Background(), store.Project{ID: "proj", Root: `C:\code\proj`})
	f := mux.NewFake()
	r := New(Deps{
		Store: st, Mux: f, Device: "pc", APIURL: "http://127.0.0.1:47800",
		Commands: map[string]string{"claude": "claude", "shell": ""},
	})
	return r, f, st
}

var ctx = context.Background()

func TestULID(t *testing.T) {
	re := regexp.MustCompile(`^[0-9A-HJKMNP-TV-Z]{26}$`)
	at := time.UnixMilli(1797140406000)
	a, b := NewULID(at), NewULID(at)
	if !re.MatchString(a) || a == b || a[:10] != b[:10] {
		t.Fatalf("%s %s", a, b)
	}
	if NewULID(at.Add(time.Millisecond))[:10] <= a[:10] {
		t.Fatal("not time-sortable")
	}
	if SID6("01JF00000000000000000ABCDE") != "0abcde" {
		t.Fatal(SID6("01JF00000000000000000ABCDE"))
	}
}

func TestCreate(t *testing.T) {
	r, f, _ := setup(t)
	x, err := r.Create(ctx, CreateOpts{Project: "proj", Agent: "claude", Title: "t"})
	if err != nil {
		t.Fatal(err)
	}
	sid := SID6(x.ID)
	if x.MuxSession != "tofu-proj-"+sid || x.MuxWindow != "claude-"+sid || x.State != StateStarting || x.MuxPane == "" {
		t.Fatalf("%+v", x)
	}
	p, ok := f.Get(x.MuxSession)
	if !ok {
		t.Fatal("no mux session")
	}
	o := p.Opts
	if o.Command != "claude" || o.Cwd != `C:\code\proj` || o.Env["TOFU_SESSION_ID"] != x.ID ||
		o.Env["TOFU_DEVICE"] != "pc" || o.Env["TOFU_PROJECT"] != "proj" || o.Env["TOFU_API"] != "http://127.0.0.1:47800" {
		t.Fatalf("opts %+v", o)
	}
	got, err := r.Get(ctx, sid)
	if err != nil || got.ID != x.ID {
		t.Fatalf("get by sid6: %v", err)
	}
	if got, err := r.Get(ctx, x.ID); err != nil || got.ID != x.ID {
		t.Fatalf("get by id: %v", err)
	}
}

func TestCreateRejects(t *testing.T) {
	r, _, _ := setup(t)
	for _, o := range []CreateOpts{{Project: "proj", Agent: "agy"}, {Project: "nope", Agent: "claude"}} {
		if _, err := r.Create(ctx, o); !errors.Is(err, ErrBadRequest) {
			t.Errorf("%+v: %v", o, err)
		}
	}
}

func TestCreateMuxFailureMarksError(t *testing.T) {
	r, f, _ := setup(t)
	f.Fail = errors.New("boom")
	x, err := r.Create(ctx, CreateOpts{Project: "proj", Agent: "shell"})
	if err == nil || x.State != StateError || x.EndedAt == 0 {
		t.Fatalf("%+v %v", x, err)
	}
}

func TestInputKeysScreen(t *testing.T) {
	r, f, _ := setup(t)
	x, _ := r.Create(ctx, CreateOpts{Project: "proj", Agent: "shell"})
	if err := r.Input(ctx, x.ID, "hello; $x", true); err != nil {
		t.Fatal(err)
	}
	if err := r.Keys(ctx, x.ID, []string{"Escape", "C-c"}); err != nil {
		t.Fatal(err)
	}
	if err := r.Keys(ctx, x.ID, []string{"C-x"}); !errors.Is(err, ErrBadRequest) {
		t.Fatal("C-x should be refused")
	}
	if err := r.Keys(ctx, x.ID, []string{"Escape", "rm -rf /"}); !errors.Is(err, ErrBadRequest) {
		t.Fatal("arbitrary text as key should be refused")
	}
	p, _ := f.Get(x.MuxSession)
	want := []string{"text:hello; $x", "key:Enter", "key:Escape", "key:C-c"}
	if len(p.Input) != len(want) {
		t.Fatalf("%v", p.Input)
	}
	for i := range want {
		if p.Input[i] != want[i] {
			t.Fatalf("%v", p.Input)
		}
	}
	if s, err := r.Screen(ctx, x.ID, 10); err != nil || s == "" {
		t.Fatal(err)
	}
}

func TestKill(t *testing.T) {
	r, f, _ := setup(t)
	x, _ := r.Create(ctx, CreateOpts{Project: "proj", Agent: "shell"})
	k, err := r.Kill(ctx, x.ID)
	if err != nil || k.State != StateEnded || k.EndedAt == 0 {
		t.Fatalf("%+v %v", k, err)
	}
	if _, ok := f.Get(x.MuxSession); ok {
		t.Fatal("mux session still there")
	}
	if _, err := r.Kill(ctx, x.ID); err != nil {
		t.Fatal("second kill should be a no-op")
	}
	if err := r.Input(ctx, x.ID, "x", false); !errors.Is(err, ErrSessionGone) {
		t.Fatal(err)
	}
}

func TestReconcileEndsVanished(t *testing.T) {
	r, f, _ := setup(t)
	a, _ := r.Create(ctx, CreateOpts{Project: "proj", Agent: "shell"})
	b, _ := r.Create(ctx, CreateOpts{Project: "proj", Agent: "claude"})
	f.Remove(a.MuxSession) // agent exited, window closed
	if err := r.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	ga, _ := r.Get(ctx, a.ID)
	gb, _ := r.Get(ctx, b.ID)
	if ga.State != StateEnded || gb.State != StateStarting {
		t.Fatalf("a=%s b=%s", ga.State, gb.State)
	}
}

func TestReconcileDeadPaneEnds(t *testing.T) {
	r, f, _ := setup(t)
	a, _ := r.Create(ctx, CreateOpts{Project: "proj", Agent: "shell"})
	p, _ := f.Get(a.MuxSession)
	p.Pane.Dead = true
	f.Add(p.Pane)
	r.Reconcile(ctx)
	if g, _ := r.Get(ctx, a.ID); g.State != StateEnded {
		t.Fatal(g.State)
	}
}

// Daemon restart: the store keeps sessions, the multiplexer keeps panes,
// and pane IDs may have changed (server restart).
func TestReconcileAfterRestartRelinks(t *testing.T) {
	r, f, st := setup(t)
	a, _ := r.Create(ctx, CreateOpts{Project: "proj", Agent: "claude"})
	f.Renumber()
	r2 := New(Deps{Store: st, Mux: f, Commands: map[string]string{"claude": "claude"}})
	if err := r2.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	g, _ := r2.Get(ctx, a.ID)
	p, _ := f.Get(a.MuxSession)
	if g.MuxPane != p.PaneID || g.EndedAt != 0 {
		t.Fatalf("not re-linked: %+v vs %s", g, p.PaneID)
	}
}

func TestReconcileRevivesWronglyEnded(t *testing.T) {
	r, f, _ := setup(t)
	a, _ := r.Create(ctx, CreateOpts{Project: "proj", Agent: "claude"})
	p, _ := f.Get(a.MuxSession)
	f.Remove(a.MuxSession)
	r.Reconcile(ctx) // e.g. server briefly unreachable but listed as empty
	f.Add(p.Pane)
	r.Reconcile(ctx)
	if g, _ := r.Get(ctx, a.ID); g.EndedAt != 0 || g.MuxPane != p.PaneID {
		t.Fatalf("not revived: %+v", g)
	}
}

func TestReconcileUntrackedAndErrors(t *testing.T) {
	r, f, _ := setup(t)
	r.Create(ctx, CreateOpts{Project: "proj", Agent: "shell"})
	f.Add(mux.Pane{SessionName: "mine", WindowName: "bash", PaneID: "%99", CurrentCommand: "bash"})
	r.Reconcile(ctx)
	u := r.Untracked()
	if len(u) != 1 || u[0].MuxSession != "mine" || u[0].Pane != "%99" {
		t.Fatalf("%+v", u)
	}
	// A failing multiplexer must not end anything.
	f.Fail = errors.New("psmux crashed")
	if err := r.Reconcile(ctx); err == nil {
		t.Fatal("want error")
	}
	f.Fail = nil
	live, _ := r.List(ctx, "", false)
	if len(live) != 1 {
		t.Fatalf("sessions ended on mux error: %+v", live)
	}
}
