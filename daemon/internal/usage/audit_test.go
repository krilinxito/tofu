package usage

import (
	"testing"

	"github.com/krilinxito/tofu/daemon/internal/agent"
)

func TestAuditDeterministicBreakdownAndHotspots(t *testing.T) {
	rep := Audit(AuditInput{
		Days: 90,
		Agents: []AuditAgent{
			{
				AgentID: "A1", SessionID: "S1", Project: "tofu", Title: "Tiny typo fix",
				Kind: "claude", Model: "opus-4-6", Effort: "xhigh",
				Tokens:  agent.Tokens{Input: 10000, Output: 400, CacheRead: 35000},
				Share5h: 6.0,
			},
			{
				AgentID: "A2", SessionID: "S2", Project: "tofu", Title: "Big feature",
				Kind: "agy", Model: "gemini-4-helium", Effort: "medium",
				Tokens:  agent.Tokens{Input: 40000, Output: 8000, CacheRead: 60000},
				Share5h: 4.0,
			},
		},
		Handoffs: []AuditHandoff{
			{ID: "h1", SessionID: "S1", Project: "tofu", Title: "Tiny typo fix", ToAgent: "A1", Role: "reviewer", State: "done", Files: []string{"README.md"}, Tokens: 5000},
			{ID: "h2", SessionID: "S2", Project: "tofu", Title: "Big feature", Role: "reviewer", State: "done", Tokens: 10000, GateAlerts: []string{"BLOCKER: scope violation"}},
			{ID: "h3", SessionID: "S2", Project: "tofu", Title: "Big feature", Role: "reviewer", State: "done", Tokens: 12000},
			{ID: "h4", SessionID: "S2", Project: "tofu", Title: "Big feature", Role: "reviewer", State: "approval", Reason: "review_cap", Tokens: 0},
		},
	})

	if rep.Days != 90 || rep.TotalSessions != 2 || rep.TotalAgents != 2 {
		t.Fatalf("unexpected totals: %+v", rep)
	}
	if len(rep.ModelBreakdown) != 2 {
		t.Fatalf("expected 2 model breakdown entries, got %+v", rep.ModelBreakdown)
	}
	if len(rep.OverProvisioned) != 1 || rep.OverProvisioned[0].AgentID != "A1" {
		t.Fatalf("expected A1 flagged as over-provisioned, got %+v", rep.OverProvisioned)
	}
	if rep.EstimatedSavings5h != 3.0 {
		t.Fatalf("expected 3.0 estimated 5h savings, got %.2f", rep.EstimatedSavings5h)
	}
	if len(rep.LoopHotspots) != 1 || rep.LoopHotspots[0].SessionID != "S2" || rep.LoopHotspots[0].GateFailures != 1 || rep.LoopHotspots[0].ReviewCaps != 1 {
		t.Fatalf("expected S2 loop hotspot, got %+v", rep.LoopHotspots)
	}
	if len(rep.Recommendations) < 2 {
		t.Fatalf("expected at least 2 recommendations, got %+v", rep.Recommendations)
	}
}
