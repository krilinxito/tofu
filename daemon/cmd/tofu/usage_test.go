package main

import (
	"strings"
	"testing"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/agent"
	"github.com/krilinxito/tofu/daemon/internal/repo"
	"github.com/krilinxito/tofu/daemon/internal/session"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

func TestPrintUsage(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	a := store.Agent{ID: "01ABCDEFGHJKMNPQRSTVWXYZ12", Kind: "claude",
		Usage:  store.Use{Tokens: agent.Tokens{Input: 1_000_000, Output: 200_000}, Share5h: 4.04, ShareWeek: 0.6},
		Budget: store.Budget{WarnPct: 15, StopPct: 30, SubWarnPct: 5},
		Subagents: []store.Subagent{{ID: "s1", Type: "Explore", Description: "find the API",
			Usage: &store.Use{Tokens: agent.Tokens{Output: 300}, Share5h: 0.05}}},
	}
	r := session.Report{
		Windows: []session.WindowUse{
			{QuotaReading: store.QuotaReading{Quota: agent.Quota{Pool: "claude", Window: agent.Window5h, Used: 58, Resets: now.Add(90 * time.Minute).Unix()}}},
			{QuotaReading: store.QuotaReading{Quota: agent.Quota{Pool: "claude", Window: agent.WindowWeek, Used: 8}}},
		},
		Running: []session.RunningTask{{Session: "S", Project: "tofu", Title: "write\nthe tests", Agent: a}},
		Past:    []store.PastTask{{Task: "fix login", Kind: "agy", Started: 0, Ended: 1500, Subs: 2, Stopped: true, Use: store.Use{Share5h: 12}}},
		Self:    a.ID,
	}
	var b strings.Builder
	printUsage(&b, r, now)
	out := b.String()
	for _, want := range []string{
		"Claude: 5-hour 58 % used, resets in 1h 30m · week 8 % used",
		"This task (claude wxyz12): write the tests",
		"used ≈ 4.0 % of the 5-hour window, 0.6 % of the week, 1.2M tokens",
		"the user is warned at 15 %, it stops at 30 % (26 % left)",
		"subagent find the API: ≈ <0.1 %, 300 tokens",
		"fix login", "12 %", "25m, 2 subagents, stopped at its budget",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestLayoutOf(t *testing.T) {
	vs := []session.View{
		{Session: store.Session{Title: "Search"}, Agents: []store.Agent{{Kind: "claude", Worktree: "search", Task: "secret plan"}, {Kind: "shell", EndedAt: 5}}},
		{Session: store.Session{Title: "Done"}, Agents: []store.Agent{{Kind: "agy", EndedAt: 9}}},
	}
	l := layoutOf(vs)
	if len(l.Sessions) != 1 || len(l.Sessions[0].Agents) != 1 || l.Sessions[0].Agents[0] != (repo.LayoutAgent{Kind: "claude", Worktree: "search"}) {
		t.Fatalf("%+v", l)
	}
	var b strings.Builder
	printLayout(&b, l)
	if b.String() != "  Search: claude in worktree search\n" {
		t.Fatalf("%q", b.String())
	}
}
