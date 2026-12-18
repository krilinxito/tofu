package cron

import (
	"context"
	"errors"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/mux"
	"github.com/krilinxito/tofu/daemon/internal/session"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

var ctx = context.Background()

type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time { return c.t }

func setupScheduler(t *testing.T, start time.Time) (*Scheduler, *session.Registry, *mux.Fake, *store.Store, *fakeClock) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "tofu.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	projDir := t.TempDir()
	if err := st.UpsertProject(ctx, store.Project{ID: "proj", Name: "Proj", Root: projDir, Source: store.SourceAPI}); err != nil {
		t.Fatal(err)
	}
	f := mux.NewFake()
	clk := &fakeClock{t: start}
	reg := session.New(session.Deps{
		Store:    st,
		Mux:      f,
		Device:   "pc",
		APIURL:   "http://127.0.0.1:47800",
		Commands: map[string]string{"claude": "claude", "agy": "agy", "opencode": "opencode", "codex": "codex"},
		Now:      clk.now,
	})
	sc := New(st, reg, clk.now)
	return sc, reg, f, st, clk
}

func ptrFloat(v float64) *float64 { return &v }

func sampleTeam() *store.Team {
	return &store.Team{
		Members: []store.Member{
			{Role: store.Orchestrator, Kind: "claude"},
			{Role: "reviewer", Kind: "agy", Max: 1},
		},
	}
}

func TestParseAndMatches(t *testing.T) {
	loc := time.UTC
	cases := []struct {
		expr    string
		match   []time.Time
		noMatch []time.Time
	}{
		{
			expr: "* * * * *",
			match: []time.Time{
				time.Date(2026, 5, 1, 0, 0, 0, 0, loc),
				time.Date(2026, 5, 1, 23, 59, 45, 0, loc),
			},
		},
		{
			expr: "*/15 * * * *",
			match: []time.Time{
				time.Date(2026, 5, 1, 10, 0, 0, 0, loc),
				time.Date(2026, 5, 1, 10, 15, 0, 0, loc),
				time.Date(2026, 5, 1, 10, 30, 0, 0, loc),
				time.Date(2026, 5, 1, 10, 45, 0, 0, loc),
			},
			noMatch: []time.Time{
				time.Date(2026, 5, 1, 10, 1, 0, 0, loc),
				time.Date(2026, 5, 1, 10, 14, 0, 0, loc),
			},
		},
		{
			expr: "0-30/10 9-17/2 * * 1-5",
			match: []time.Time{
				time.Date(2026, 5, 4, 9, 0, 0, 0, loc),  // Mon
				time.Date(2026, 5, 4, 11, 20, 0, 0, loc), // Mon
				time.Date(2026, 5, 8, 17, 30, 0, 0, loc), // Fri
			},
			noMatch: []time.Time{
				time.Date(2026, 5, 4, 10, 0, 0, 0, loc),  // even hour
				time.Date(2026, 5, 4, 9, 40, 0, 0, loc),  // minute > 30
				time.Date(2026, 5, 3, 9, 0, 0, 0, loc),   // Sun
				time.Date(2026, 5, 2, 9, 0, 0, 0, loc),   // Sat
			},
		},
		{
			expr: "5,25,45 8,20 * * 5-7", // Fri, Sat, Sun (7 -> 0)
			match: []time.Time{
				time.Date(2026, 5, 1, 8, 5, 0, 0, loc),   // Fri
				time.Date(2026, 5, 2, 20, 25, 0, 0, loc), // Sat
				time.Date(2026, 5, 3, 8, 45, 0, 0, loc),  // Sun
			},
			noMatch: []time.Time{
				time.Date(2026, 5, 4, 8, 5, 0, 0, loc), // Mon
			},
		},
		{
			// Vixie cron OR semantics when both DOM and DOW are restricted.
			expr: "0 9 15 * 1",
			match: []time.Time{
				time.Date(2026, 5, 15, 9, 0, 0, 0, loc), // 15th (Fri)
				time.Date(2026, 5, 4, 9, 0, 0, 0, loc),  // Monday (4th)
			},
			noMatch: []time.Time{
				time.Date(2026, 5, 5, 9, 0, 0, 0, loc), // Tue 5th
			},
		},
		{
			expr: "@hourly",
			match: []time.Time{
				time.Date(2026, 5, 1, 14, 0, 0, 0, loc),
			},
			noMatch: []time.Time{
				time.Date(2026, 5, 1, 14, 1, 0, 0, loc),
			},
		},
		{
			expr: "  @daily ",
			match: []time.Time{
				time.Date(2026, 5, 1, 0, 0, 0, 0, loc),
			},
			noMatch: []time.Time{
				time.Date(2026, 5, 1, 1, 0, 0, 0, loc),
			},
		},
		{
			expr: "@weekly",
			match: []time.Time{
				time.Date(2026, 5, 3, 0, 0, 0, 0, loc), // Sun
			},
			noMatch: []time.Time{
				time.Date(2026, 5, 4, 0, 0, 0, 0, loc), // Mon
			},
		},
	}

	for _, tc := range cases {
		s, err := Parse(tc.expr)
		if err != nil {
			t.Fatalf("Parse(%q) failed: %v", tc.expr, err)
		}
		for _, tm := range tc.match {
			if !s.Matches(tm) {
				t.Errorf("Parse(%q).Matches(%v) = false, want true", tc.expr, tm)
			}
		}
		for _, tm := range tc.noMatch {
			if s.Matches(tm) {
				t.Errorf("Parse(%q).Matches(%v) = true, want false", tc.expr, tm)
			}
		}
	}
}

func TestParseErrors(t *testing.T) {
	bad := []string{
		"",
		"   ",
		"* * * *",
		"* * * * * *",
		"@yearly",
		"@every 5m",
		"60 * * * *",
		"* 24 * * *",
		"* * 0 * *",
		"* * 32 * *",
		"* * * 0 *",
		"* * * 13 *",
		"* * * * 8",
		"5-2 * * * *",
		"*/0 * * * *",
		"*/60 * * * *",
		"* */24 * * *",
		"*/-1 * * * *",
		"5/2 * * * *",
		"*/1/2 * * * *",
		",5 * * * *",
		"5, * * * *",
		"1,,2 * * * *",
		"+5 * * * *",
		"-1 * * * *",
		"abc * * * *",
		"1-2-3 * * * *",
	}
	for _, expr := range bad {
		_, err := Parse(expr)
		if !errors.Is(err, errs.BadRequest) {
			t.Errorf("Parse(%q): err = %v, want errs.BadRequest", expr, err)
		}
	}
}

func TestNext(t *testing.T) {
	tz := time.FixedZone("UTC+2", 2*3600)

	// Exact minute advances strictly to the next matching minute.
	s, err := Parse("*/15 * * * *")
	if err != nil {
		t.Fatal(err)
	}
	after := time.Date(2026, 5, 1, 10, 15, 0, 0, tz)
	want := time.Date(2026, 5, 1, 10, 30, 0, 0, tz)
	if got := s.Next(after); !got.Equal(want) || got.Location() != tz {
		t.Fatalf("Next(%v) = %v, want %v", after, got, want)
	}

	// Mid-minute advances cleanly.
	after2 := time.Date(2026, 5, 1, 10, 14, 59, 999, tz)
	want2 := time.Date(2026, 5, 1, 10, 15, 0, 0, tz)
	if got := s.Next(after2); !got.Equal(want2) {
		t.Fatalf("Next(%v) = %v, want %v", after2, got, want2)
	}

	// Leap day jump across years.
	leap, err := Parse("0 0 29 2 *")
	if err != nil {
		t.Fatal(err)
	}
	gotLeap := leap.Next(time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC))
	wantLeap := time.Date(2028, 2, 29, 0, 0, 0, 0, time.UTC)
	if !gotLeap.Equal(wantLeap) {
		t.Fatalf("leap Next = %v, want %v", gotLeap, wantLeap)
	}

	// Impossible date terminates cleanly with zero time.
	never, err := Parse("0 0 31 2 *")
	if err != nil {
		t.Fatal(err)
	}
	if got := never.Next(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)); !got.IsZero() {
		t.Fatalf("impossible Next = %v, want zero", got)
	}
}

func TestValidateCronAndRecipe(t *testing.T) {
	goodCron := store.Cron{
		Name: "Nightly audit", ProjectID: "proj", Schedule: "0 2 * * *",
		Kind: "claude", Model: "claude-sonnet-4-6", Effort: "high",
		Prompt: "Check tests", StopPct: ptrFloat(25),
	}
	if err := ValidateCron(&goodCron); err != nil {
		t.Fatalf("valid cron rejected: %v", err)
	}

	goodTeamCron := store.Cron{
		Name: "Team sync", ProjectID: "proj", Schedule: "@daily",
		Team: sampleTeam(), Prompt: "Review open PRs",
	}
	if err := ValidateCron(&goodTeamCron); err != nil {
		t.Fatalf("valid team cron rejected: %v", err)
	}

	badCrons := []store.Cron{
		{Name: "", ProjectID: "proj", Schedule: "@daily", Kind: "claude"},
		{Name: "x", ProjectID: "", Schedule: "@daily", Kind: "claude"},
		{Name: "x", ProjectID: "proj", Schedule: "bad", Kind: "claude"},
		{Name: "x", ProjectID: "proj", Schedule: "@daily", Kind: "shell"},
		{Name: "x", ProjectID: "proj", Schedule: "@daily", Kind: "vim"},
		{Name: "x", ProjectID: "proj", Schedule: "@daily", Kind: "claude", Mode: "auto"},
		{Name: "x", ProjectID: "proj", Schedule: "@daily", Kind: "claude", StopPct: ptrFloat(-1)},
		{Name: "x", ProjectID: "proj", Schedule: "@daily", Kind: "claude", StopPct: ptrFloat(1001)},
		{Name: "x", ProjectID: "proj", Schedule: "@daily", Kind: "claude", StopPct: ptrFloat(math.NaN())},
		{Name: "x", ProjectID: "proj", Schedule: "@daily", Team: &store.Team{Members: []store.Member{{Role: "only-one", Kind: "claude"}}}},
	}
	for i, c := range badCrons {
		if err := ValidateCron(&c); !errors.Is(err, errs.BadRequest) {
			t.Errorf("badCrons[%d]: got %v, want errs.BadRequest", i, err)
		}
	}

	goodRecipe := store.Recipe{
		Name: "Bugfix", Description: "Fix and verify", Kind: "agy", Mode: "accept-edits",
		Prompt: "Fix the bug", Worktree: true, StopPct: ptrFloat(50),
	}
	if err := ValidateRecipe(&goodRecipe); err != nil {
		t.Fatalf("valid recipe rejected: %v", err)
	}
	badRecipe := store.Recipe{Name: "", Kind: "claude"}
	if err := ValidateRecipe(&badRecipe); !errors.Is(err, errs.BadRequest) {
		t.Fatalf("bad recipe: got %v, want errs.BadRequest", err)
	}
}

func TestStoreCRUD(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "tofu.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.UpsertProject(ctx, store.Project{ID: "p1", Root: t.TempDir(), Source: store.SourceAPI}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertProject(ctx, store.Project{ID: "p2", Root: t.TempDir(), Source: store.SourceAPI}); err != nil {
		t.Fatal(err)
	}

	// Crons CRUD
	c1 := store.Cron{
		ID: "C1", Name: "Beta", ProjectID: "p1", Schedule: "0 9 * * *", Enabled: true,
		Kind: "claude", Model: "sonnet", Effort: "medium", Prompt: "run tests",
		Worktree: true, StopPct: ptrFloat(15.5), CreatedAt: 100, UpdatedAt: 100,
	}
	c2 := store.Cron{
		ID: "C2", Name: "Alpha", ProjectID: "p2", Schedule: "@weekly", Enabled: false,
		Team: sampleTeam(), Prompt: "weekly review", CreatedAt: 200, UpdatedAt: 200,
	}
	if err := st.PutCron(ctx, c1); err != nil {
		t.Fatal(err)
	}
	if err := st.PutCron(ctx, c2); err != nil {
		t.Fatal(err)
	}

	all, err := st.ListCrons(ctx, "")
	if err != nil || len(all) != 2 || all[0].ID != "C2" || all[1].ID != "C1" {
		t.Fatalf("ListCrons all: %+v %v", all, err)
	}
	p1List, err := st.ListCrons(ctx, "p1")
	if err != nil || len(p1List) != 1 || p1List[0].ID != "C1" {
		t.Fatalf("ListCrons p1: %+v %v", p1List, err)
	}
	got1, err := st.GetCron(ctx, "C1")
	if err != nil || !got1.Enabled || !got1.Worktree || got1.StopPct == nil || *got1.StopPct != 15.5 || got1.Team != nil {
		t.Fatalf("GetCron C1: %+v %v", got1, err)
	}
	got2, err := st.GetCron(ctx, "C2")
	if err != nil || got2.Enabled || got2.Team == nil || len(got2.Team.Members) != 2 || got2.StopPct != nil {
		t.Fatalf("GetCron C2: %+v %v", got2, err)
	}

	// Update preserves created_at.
	c1.Name = "Beta Updated"
	c1.UpdatedAt = 500
	c1.CreatedAt = 999
	if err := st.PutCron(ctx, c1); err != nil {
		t.Fatal(err)
	}
	got1, _ = st.GetCron(ctx, "C1")
	if got1.Name != "Beta Updated" || got1.CreatedAt != 100 || got1.UpdatedAt != 500 {
		t.Fatalf("PutCron update: %+v", got1)
	}

	// CronRuns CRUD
	for i, r := range []store.CronRun{
		{ID: "R1", CronID: "C1", SessionID: "S1", Status: store.CronStatusStarted, StartedAt: 1000},
		{ID: "R2", CronID: "C1", Status: store.CronStatusError, Error: "boom", StartedAt: 2000},
		{ID: "R3", CronID: "C1", SessionID: "S3", Status: store.CronStatusStarted, StartedAt: 3000},
	} {
		if err := st.InsertCronRun(ctx, r); err != nil {
			t.Fatalf("InsertCronRun %d: %v", i, err)
		}
	}
	runs, err := st.ListCronRuns(ctx, "C1", 2)
	if err != nil || len(runs) != 2 || runs[0].ID != "R3" || runs[1].ID != "R2" || runs[1].Error != "boom" {
		t.Fatalf("ListCronRuns limit 2: %+v %v", runs, err)
	}
	allRuns, err := st.ListCronRuns(ctx, "C1", 0)
	if err != nil || len(allRuns) != 3 {
		t.Fatalf("ListCronRuns all: %+v %v", allRuns, err)
	}

	// DeleteCron cascades runs and returns ErrNotFound when missing.
	if err := st.DeleteCron(ctx, "C1"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetCron(ctx, "C1"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("GetCron after delete: %v", err)
	}
	if err := st.DeleteCron(ctx, "C1"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("DeleteCron missing: %v", err)
	}
	if afterDel, err := st.ListCronRuns(ctx, "C1", 0); err != nil || len(afterDel) != 0 {
		t.Fatalf("runs not cascaded: %+v %v", afterDel, err)
	}

	// Recipes CRUD
	r1 := store.Recipe{
		ID: "REC1", Name: "Refactor", Description: "Clean up code", Kind: "claude",
		Prompt: "Refactor gently", Worktree: true, StopPct: ptrFloat(40), CreatedAt: 10, UpdatedAt: 10,
	}
	r2 := store.Recipe{
		ID: "REC2", Name: "Audit Team", Team: sampleTeam(), Prompt: "Audit", CreatedAt: 20, UpdatedAt: 20,
	}
	if err := st.PutRecipe(ctx, r1); err != nil {
		t.Fatal(err)
	}
	if err := st.PutRecipe(ctx, r2); err != nil {
		t.Fatal(err)
	}
	recs, err := st.ListRecipes(ctx)
	if err != nil || len(recs) != 2 || recs[0].ID != "REC2" || recs[1].ID != "REC1" {
		t.Fatalf("ListRecipes: %+v %v", recs, err)
	}
	gotR1, err := st.GetRecipe(ctx, "REC1")
	if err != nil || gotR1.Description != "Clean up code" || gotR1.StopPct == nil || *gotR1.StopPct != 40 {
		t.Fatalf("GetRecipe REC1: %+v %v", gotR1, err)
	}
	gotR2, err := st.GetRecipe(ctx, "REC2")
	if err != nil || gotR2.Team == nil || len(gotR2.Team.Members) != 2 {
		t.Fatalf("GetRecipe REC2: %+v %v", gotR2, err)
	}
	if err := st.DeleteRecipe(ctx, "REC1"); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteRecipe(ctx, "REC1"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("DeleteRecipe missing: %v", err)
	}
}

func TestSchedulerTick(t *testing.T) {
	base := time.Date(2026, 5, 1, 9, 0, 10, 0, time.UTC)
	sc, reg, _, st, clk := setupScheduler(t, base)

	enabled := store.Cron{
		ID: "C-ON", Name: "Morning check", ProjectID: "proj", Schedule: "0 9 * * *",
		Enabled: true, Kind: "claude", Prompt: "Check status", CreatedAt: 1, UpdatedAt: 1,
	}
	disabled := store.Cron{
		ID: "C-OFF", Name: "Disabled check", ProjectID: "proj", Schedule: "0 9 * * *",
		Enabled: false, Kind: "claude", Prompt: "Should not run", CreatedAt: 1, UpdatedAt: 1,
	}
	otherTime := store.Cron{
		ID: "C-LATER", Name: "Later check", ProjectID: "proj", Schedule: "30 9 * * *",
		Enabled: true, Kind: "claude", Prompt: "Later", CreatedAt: 1, UpdatedAt: 1,
	}
	for _, c := range []store.Cron{enabled, disabled, otherTime} {
		if err := st.PutCron(ctx, c); err != nil {
			t.Fatal(err)
		}
	}

	// First tick at 09:00:10 -> fires C-ON once, skips C-OFF and C-LATER.
	sc.Tick(ctx)
	sessions, err := reg.List(ctx, "proj", true)
	if err != nil || len(sessions) != 1 {
		t.Fatalf("after 1st tick: sessions=%d err=%v", len(sessions), err)
	}
	if sessions[0].Title != "Morning check" || len(sessions[0].Agents) != 1 || sessions[0].Agents[0].Task != "Check status" {
		t.Fatalf("unexpected session: %+v", sessions[0])
	}

	// Second tick in the same minute (09:00:30) -> must NOT double-fire.
	clk.t = base.Add(20 * time.Second)
	sc.Tick(ctx)
	if sessions, _ = reg.List(ctx, "proj", true); len(sessions) != 1 {
		t.Fatalf("double-fired in same minute: %d sessions", len(sessions))
	}

	// Fresh scheduler (simulating daemon restart in same minute) -> LastRunAt prevents double-fire!
	sc2 := New(st, reg, clk.now)
	clk.t = base.Add(40 * time.Second)
	sc2.Tick(ctx)
	if sessions, _ = reg.List(ctx, "proj", true); len(sessions) != 1 {
		t.Fatalf("double-fired after restart in same minute: %d sessions", len(sessions))
	}

	// Verify C-ON metadata and CronRun recorded.
	gotOn, err := st.GetCron(ctx, "C-ON")
	if err != nil {
		t.Fatal(err)
	}
	if gotOn.LastStatus != store.CronStatusStarted || gotOn.LastSessionID != sessions[0].ID || gotOn.LastRunAt != base.Unix() || gotOn.LastError != "" {
		t.Fatalf("C-ON state: %+v", gotOn)
	}
	runs, err := st.ListCronRuns(ctx, "C-ON", 10)
	if err != nil || len(runs) != 1 || runs[0].SessionID != sessions[0].ID || runs[0].Status != store.CronStatusStarted {
		t.Fatalf("C-ON runs: %+v %v", runs, err)
	}
	if offRuns, _ := st.ListCronRuns(ctx, "C-OFF", 10); len(offRuns) != 0 {
		t.Fatalf("disabled cron ran: %+v", offRuns)
	}

	// Advance to 09:30:05 -> C-LATER fires.
	clk.t = time.Date(2026, 5, 1, 9, 30, 5, 0, time.UTC)
	sc.Tick(ctx)
	if sessions, _ = reg.List(ctx, "proj", true); len(sessions) != 2 {
		t.Fatalf("expected C-LATER to fire, got %d sessions", len(sessions))
	}
}

func TestSchedulerNeverRetriesOnFailure(t *testing.T) {
	base := time.Date(2026, 5, 1, 10, 0, 5, 0, time.UTC)
	sc, _, f, st, clk := setupScheduler(t, base)
	f.Fail = errors.New("mux down")

	c := store.Cron{
		ID: "C-FAIL", Name: "Failing job", ProjectID: "proj", Schedule: "0 10 * * *",
		Enabled: true, Kind: "claude", Prompt: "Try once", CreatedAt: 1, UpdatedAt: 1,
	}
	if err := st.PutCron(ctx, c); err != nil {
		t.Fatal(err)
	}

	sc.Tick(ctx)
	clk.t = base.Add(20 * time.Second)
	f.Fail = nil // even if mux recovers in same minute, must NOT retry
	sc.Tick(ctx)

	runs, err := st.ListCronRuns(ctx, "C-FAIL", 10)
	if err != nil || len(runs) != 1 || runs[0].Status != store.CronStatusError || runs[0].Error == "" {
		t.Fatalf("expected exactly 1 failed run (no retry): %+v %v", runs, err)
	}
	got, _ := st.GetCron(ctx, "C-FAIL")
	if got.LastStatus != store.CronStatusError || got.LastError == "" || got.LastSessionID != "" {
		t.Fatalf("cron last error state: %+v", got)
	}
}

func TestRunNowSoloStopPctTeamAndErrors(t *testing.T) {
	base := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	sc, reg, f, st, clk := setupScheduler(t, base)

	// Missing cron returns errs.NotFound.
	if _, err := sc.RunNow(ctx, "NOPE"); !errors.Is(err, errs.NotFound) {
		t.Fatalf("RunNow missing: %v", err)
	}

	// Disabled solo cron with StopPct -> fires immediately and sets StopPct via AddAgent.
	solo := store.Cron{
		ID: "C-SOLO", Name: "Solo budget", ProjectID: "proj", Schedule: "0 3 * * *",
		Enabled: false, Kind: "agy", Mode: "accept-edits", Prompt: "Investigate",
		StopPct: ptrFloat(12.5), CreatedAt: 1, UpdatedAt: 1,
	}
	if err := st.PutCron(ctx, solo); err != nil {
		t.Fatal(err)
	}
	run, err := sc.RunNow(ctx, "C-SOLO")
	if err != nil {
		t.Fatalf("RunNow solo: %v", err)
	}
	if run.Status != store.CronStatusStarted || run.SessionID == "" {
		t.Fatalf("unexpected run: %+v", run)
	}
	v, err := reg.Get(ctx, run.SessionID)
	if err != nil || len(v.Agents) != 1 {
		t.Fatalf("session view: %+v %v", v, err)
	}
	if v.Agents[0].Kind != "agy" || v.Agents[0].StopPct == nil || *v.Agents[0].StopPct != 12.5 || v.Agents[0].Task != "Investigate" {
		t.Fatalf("agent opts not applied: %+v", v.Agents[0])
	}

	// Team cron -> creates team session with orchestrator.
	clk.t = base.Add(time.Minute)
	teamCron := store.Cron{
		ID: "C-TEAM", Name: "Team job", ProjectID: "proj", Schedule: "@daily",
		Enabled: false, Team: sampleTeam(), Prompt: "Coordinate release",
		CreatedAt: 1, UpdatedAt: 1,
	}
	if err := st.PutCron(ctx, teamCron); err != nil {
		t.Fatal(err)
	}
	teamRun, err := sc.RunNow(ctx, "C-TEAM")
	if err != nil {
		t.Fatalf("RunNow team: %v", err)
	}
	tv, err := reg.Get(ctx, teamRun.SessionID)
	if err != nil || tv.Team == nil || len(tv.Agents) != 1 || tv.Agents[0].Role != store.Orchestrator {
		t.Fatalf("team session: %+v %v", tv, err)
	}

	// Failed solo+StopPct run cleans up the empty session and records error run.
	clk.t = base.Add(2 * time.Minute)
	f.Fail = errors.New("start failed")
	failRun, err := sc.RunNow(ctx, "C-SOLO")
	if err == nil {
		t.Fatal("expected error when mux fails")
	}
	if failRun.Status != store.CronStatusError || failRun.SessionID != "" || failRun.Error == "" {
		t.Fatalf("failed run: %+v", failRun)
	}
	// Still only 2 sessions (the failed empty session was cleaned up).
	allSessions, _ := reg.List(ctx, "proj", true)
	if len(allSessions) != 2 {
		t.Fatalf("expected 2 sessions after failed solo+StopPct cleanup, got %d", len(allSessions))
	}
}

func TestRunNowWorktree(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	base := time.Date(2026, 5, 1, 14, 0, 0, 0, time.UTC)
	sc, reg, _, st, _ := setupScheduler(t, base)

	// Initialize a git repository with an initial commit in a temp dir.
	repo := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// Git marks object files read-only on Windows, which makes t.TempDir cleanup fail.
		_ = filepath.WalkDir(repo, func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				_ = os.Chmod(p, 0o666)
			}
			return nil
		})
	})
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"commit", "-q", "--allow-empty", "-m", "init"},
	} {
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com",
			"GIT_CONFIG_NOSYSTEM=1",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if err := st.UpsertProject(ctx, store.Project{ID: "gitproj", Name: "GitProj", Root: repo, Source: store.SourceAPI, VCS: "git"}); err != nil {
		t.Fatal(err)
	}

	wtCron := store.Cron{
		ID: "C-WT", Name: "Nightly Refactor", ProjectID: "gitproj", Schedule: "@daily",
		Enabled: false, Kind: "claude", Prompt: "Clean up", Worktree: true, StopPct: ptrFloat(20),
		CreatedAt: 1, UpdatedAt: 1,
	}
	if err := st.PutCron(ctx, wtCron); err != nil {
		t.Fatal(err)
	}
	run, err := sc.RunNow(ctx, "C-WT")
	if err != nil {
		t.Fatalf("RunNow worktree: %v", err)
	}
	v, err := reg.Get(ctx, run.SessionID)
	if err != nil || len(v.Agents) != 1 {
		t.Fatalf("worktree session: %+v %v", v, err)
	}
	a := v.Agents[0]
	if a.Worktree != "cron-nightly-refactor" || a.Branch != "tofu/cron-nightly-refactor" || a.StopPct == nil || *a.StopPct != 20 {
		t.Fatalf("unexpected worktree agent: %+v", a)
	}
}
