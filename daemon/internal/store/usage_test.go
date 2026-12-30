package store

import (
	"testing"

	"github.com/krilinxito/tofu/daemon/internal/agent"
)

func TestAgentBudgetFields(t *testing.T) {
	s, _ := open(t)
	seed(t, s)
	a, _ := s.GetAgent(ctx, "A1")
	if a.WarnPct != nil || a.Stopped || a.Alert != "" || a.Task != "" {
		t.Fatalf("fresh agent: %+v", a)
	}
	w, st, ww, ws := 10.0, 0.0, 5.0, 20.0
	a.WarnPct, a.StopPct, a.WeekWarnPct, a.WeekStopPct, a.Stopped, a.Alert, a.Task = &w, &st, &ww, &ws, true, "warn", "write tests"
	if err := s.UpdateAgent(ctx, a); err != nil {
		t.Fatal(err)
	}
	b, _ := s.GetAgent(ctx, "A1")
	if b.WarnPct == nil || *b.WarnPct != 10 || b.StopPct == nil || *b.StopPct != 0 || b.SubWarnPct != nil ||
		b.WeekWarnPct == nil || *b.WeekWarnPct != 5 || b.WeekStopPct == nil || *b.WeekStopPct != 20 ||
		!b.Stopped || b.Alert != "warn" || b.Task != "write tests" {
		t.Fatalf("stored agent: %+v", b)
	}
	x := Agent{ID: "A9", SessionID: "S1", Kind: "claude", State: "starting", Worktree: "fix-login", Branch: "tofu/fix-login", Task: "fix it", StopPct: &w, WeekStopPct: &ws}
	if err := s.InsertAgent(ctx, x); err != nil {
		t.Fatal(err)
	}
	if y, _ := s.GetAgent(ctx, "A9"); y.Worktree != "fix-login" || y.Branch != "tofu/fix-login" || y.Task != "fix it" || *y.StopPct != 10 || y.WeekStopPct == nil || *y.WeekStopPct != 20 {
		t.Fatalf("inserted agent: %+v", y)
	}
}

func TestUsageRows(t *testing.T) {
	s, _ := open(t)
	seed(t, s)
	u := Usage{AgentID: "A1", Path: `C:\t.jsonl`, ReadTo: 99, LastID: "m1", Last: agent.Tokens{Output: 3}}
	u.Tokens, u.Share5h = agent.Tokens{Input: 10, Output: 3}, 1.5
	if err := s.PutUsage(ctx, u); err != nil {
		t.Fatal(err)
	}
	sub := Usage{AgentID: "A1", Owner: "sub1", Warned: true}
	sub.Share5h, sub.ShareWeek = 0.5, 0.1
	s.PutUsage(ctx, sub)
	u.ReadTo, u.Share5h = 120, 2
	s.PutUsage(ctx, u)
	rows, err := s.AgentUsage(ctx, "A1")
	if err != nil || len(rows) != 2 || rows[0].Owner != "" || rows[0].ReadTo != 120 || rows[0].Last.Output != 3 ||
		rows[0].Share5h != 2 || !rows[1].Warned || rows[1].ShareWeek != 0.1 {
		t.Fatalf("rows: %+v %v", rows, err)
	}

	// Past tasks: ended agents of a project that used something.
	a, _ := s.GetAgent(ctx, "A1")
	a.EndedAt, a.Task = 500, "fix login"
	s.UpdateAgent(ctx, a)
	b, _ := s.GetAgent(ctx, "A2")
	b.EndedAt = 600 // used nothing
	s.UpdateAgent(ctx, b)
	past, err := s.PastTasks(ctx, "p", 100, 10)
	if err != nil || len(past) != 1 || past[0].Task != "fix login" || past[0].Subs != 1 || past[0].Share5h != 2.5 || past[0].Tokens.Input != 10 {
		t.Fatalf("past: %+v %v", past, err)
	}
	if past, _ := s.PastTasks(ctx, "", 100, 10); len(past) != 1 || past[0].Project != "p" {
		t.Fatalf("all projects: %+v", past)
	}
	if past, _ := s.PastTasks(ctx, "q", 100, 10); len(past) != 0 {
		t.Fatalf("other project: %+v", past)
	}
	if past, _ := s.PastTasks(ctx, "p", 501, 10); len(past) != 0 {
		t.Fatalf("since: %+v", past)
	}

	// Rows go with their session.
	if err := s.DeleteSession(ctx, "S1"); err != nil {
		t.Fatal(err)
	}
	if rows, _ := s.AgentUsage(ctx, "A1"); len(rows) != 0 {
		t.Fatalf("rows left: %+v", rows)
	}
}

func TestQuotaReadings(t *testing.T) {
	s, _ := open(t)
	for i, q := range []agent.Quota{
		{Pool: "claude", Window: agent.Window5h, Used: 10, Resets: 7},
		{Pool: "claude", Window: agent.Window5h, Used: 12, Resets: 7},
		{Pool: "claude", Window: agent.WindowWeek, Used: 3},
		{Pool: "agy-gemini", Window: agent.Window5h, Used: 1},
	} {
		if err := s.AddQuota(ctx, q, int64(100+i)); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.LatestQuota(ctx)
	if err != nil || len(got) != 3 || got[0].Pool != "agy-gemini" || got[1].Used != 12 || got[1].Resets != 7 || got[1].At != 101 {
		t.Fatalf("latest: %+v %v", got, err)
	}
	if err := s.PruneQuota(ctx, 1000); err != nil {
		t.Fatal(err)
	}
	var n int
	s.db.QueryRow(`SELECT COUNT(*) FROM account_quota`).Scan(&n)
	if n != 3 {
		t.Fatalf("%d readings after prune, want the 3 newest", n)
	}
}
