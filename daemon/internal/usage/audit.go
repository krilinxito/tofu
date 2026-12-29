package usage

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/krilinxito/tofu/daemon/internal/agent"
)

// AuditAgent is one agent's usage record fed into the deterministic 0-token audit.
type AuditAgent struct {
	AgentID   string
	SessionID string
	Project   string
	Title     string
	Kind      string
	Model     string
	Effort    string
	Role      string
	Task      string
	CreatedAt int64
	EndedAt   int64
	Stopped   bool
	Tokens    agent.Tokens
	Share5h   float64
	ShareWeek float64
}

// AuditHandoff is one team handoff record fed into the deterministic 0-token audit.
type AuditHandoff struct {
	ID         string
	SessionID  string
	Project    string
	Title      string
	ByRole     string
	ToAgent    string
	Role       string
	Kind       string
	State      string
	Reason     string
	At         int64
	DoneAt     int64
	Files      []string
	Tokens     int64
	GateAlerts []string
}

// AuditInput holds the local SQLite facts scanned by Audit.
type AuditInput struct {
	Days     int
	Project  string
	Agents   []AuditAgent
	Handoffs []AuditHandoff
}

// ModelBurn aggregates token share and 5h-window impact by kind, model and effort.
type ModelBurn struct {
	Kind            string  `json:"kind"`
	Model           string  `json:"model"`
	Effort          string  `json:"effort,omitempty"`
	Agents          int     `json:"agents"`
	TotalTokens     int64   `json:"total_tokens"`
	OutputTokens    int64   `json:"output_tokens"`
	TokenSharePct   float64 `json:"token_share_pct"`
	Share5h         float64 `json:"share_5h"`
	AvgOutputTokens int64   `json:"avg_output_tokens"`
}

// OverProvisionedHit flags a run on an expensive model/effort whose output and
// touched-file footprint could likely have run on a lighter tier.
type OverProvisionedHit struct {
	AgentID         string  `json:"agent"`
	SessionID       string  `json:"session"`
	Project         string  `json:"project"`
	Title           string  `json:"title"`
	Kind            string  `json:"kind"`
	Model           string  `json:"model"`
	Effort          string  `json:"effort,omitempty"`
	OutputTokens    int64   `json:"output_tokens"`
	TotalTokens     int64   `json:"total_tokens"`
	FilesTouched    int     `json:"files_touched"`
	Share5h         float64 `json:"share_5h"`
	EstSavings5h    float64 `json:"est_savings_5h"`
	SuggestedTarget string  `json:"suggested_target"`
}

// LoopHotspot flags a session with repeated review bounces, gate failures, or refused handoffs.
type LoopHotspot struct {
	SessionID    string   `json:"session"`
	Project      string   `json:"project"`
	Title        string   `json:"title"`
	Handoffs     int      `json:"handoffs"`
	Bounces      int      `json:"bounces"`
	GateFailures int      `json:"gate_failures"`
	Refused      int      `json:"refused"`
	ReviewCaps   int      `json:"review_caps"`
	Tokens       int64    `json:"tokens"`
	HotRole      string   `json:"hot_role,omitempty"`
	SampleAlerts []string `json:"sample_alerts,omitempty"`
}

// AuditReport is the deterministic, zero-token efficiency report (ADR 0039).
type AuditReport struct {
	Days                  int                  `json:"days"`
	Project               string               `json:"project,omitempty"`
	TotalSessions         int                  `json:"total_sessions"`
	TotalAgents           int                  `json:"total_agents"`
	TotalTokens           int64                `json:"total_tokens"`
	TotalShare5h          float64              `json:"total_share_5h"`
	EstimatedSavings5h    float64              `json:"estimated_savings_5h"`
	EstimatedSavingsPct   float64              `json:"estimated_savings_pct"`
	ModelBreakdown        []ModelBurn          `json:"model_breakdown"`
	OverProvisioned       []OverProvisionedHit `json:"over_provisioned"`
	LoopHotspots          []LoopHotspot        `json:"loop_hotspots"`
	Recommendations       []string             `json:"recommendations"`
}

// Audit computes a deterministic efficiency and loop-hotspot report directly
// from SQLite usage and handoff rows without calling any model.
func Audit(in AuditInput) AuditReport {
	days := in.Days
	if days <= 0 {
		days = 30
	}
	rep := AuditReport{
		Days:            days,
		Project:         in.Project,
		ModelBreakdown:  []ModelBurn{},
		OverProvisioned: []OverProvisionedHit{},
		LoopHotspots:    []LoopHotspot{},
		Recommendations: []string{},
	}

	// Track touched files per target agent from handoffs.
	filesByAgent := map[string]map[string]bool{}
	for _, h := range in.Handoffs {
		if h.ToAgent == "" {
			continue
		}
		if filesByAgent[h.ToAgent] == nil {
			filesByAgent[h.ToAgent] = map[string]bool{}
		}
		for _, f := range h.Files {
			if f != "" {
				filesByAgent[h.ToAgent][f] = true
			}
		}
	}

	sessions := map[string]bool{}
	type modelKey struct{ kind, model, effort string }
	models := map[modelKey]*ModelBurn{}

	for _, a := range in.Agents {
		sessions[a.SessionID] = true
		tot := a.Tokens.Total()
		if tot == 0 && a.Share5h == 0 {
			continue
		}
		rep.TotalAgents++
		rep.TotalTokens += tot
		rep.TotalShare5h += a.Share5h

		model := strings.TrimSpace(a.Model)
		if model == "" {
			model = "default"
		}
		effort := strings.TrimSpace(a.Effort)
		mk := modelKey{kind: a.Kind, model: model, effort: effort}
		mb := models[mk]
		if mb == nil {
			mb = &ModelBurn{Kind: a.Kind, Model: model, Effort: effort}
			models[mk] = mb
		}
		mb.Agents++
		mb.TotalTokens += tot
		mb.OutputTokens += a.Tokens.Output
		mb.Share5h += a.Share5h

		// Flag over-provisioned heavy-tier runs with tiny output and ≤ 1 file touched.
		if isHeavyTier(a.Kind, a.Model, a.Effort) {
			files := len(filesByAgent[a.AgentID])
			smallOutput := a.Tokens.Output > 0 && a.Tokens.Output <= 1500
			meaningfulCost := tot >= 20_000 || a.Share5h >= 1.0
			if smallOutput && files <= 1 && meaningfulCost {
				est := round1(a.Share5h * 0.5)
				rep.EstimatedSavings5h += est
				title := strings.TrimSpace(a.Title)
				if title == "" {
					title = strings.TrimSpace(a.Task)
				}
				if title == "" {
					title = "Untitled"
				}
				rep.OverProvisioned = append(rep.OverProvisioned, OverProvisionedHit{
					AgentID:         a.AgentID,
					SessionID:       a.SessionID,
					Project:         a.Project,
					Title:           title,
					Kind:            a.Kind,
					Model:           model,
					Effort:          effort,
					OutputTokens:    a.Tokens.Output,
					TotalTokens:     tot,
					FilesTouched:    files,
					Share5h:         round1(a.Share5h),
					EstSavings5h:    est,
					SuggestedTarget: suggestLighterTarget(a.Kind),
				})
			}
		}
	}

	// Scan handoffs per session for review loops, gate failures, and bounces.
	type sessAgg struct {
		project      string
		title        string
		handoffs     int
		byRole       map[string]int
		gateFailures int
		refused      int
		reviewCaps   int
		tokens       int64
		alerts       []string
	}
	bySess := map[string]*sessAgg{}
	for _, h := range in.Handoffs {
		sessions[h.SessionID] = true
		sa := bySess[h.SessionID]
		if sa == nil {
			sa = &sessAgg{project: h.Project, title: h.Title, byRole: map[string]int{}}
			bySess[h.SessionID] = sa
		}
		sa.handoffs++
		if h.Role != "" {
			sa.byRole[h.Role]++
		}
		sa.tokens += h.Tokens
		if h.State == "refused" {
			sa.refused++
		}
		if h.Reason == "review_cap" {
			sa.reviewCaps++
		}
		if len(h.GateAlerts) > 0 {
			sa.gateFailures++
			for _, al := range h.GateAlerts {
				if len(sa.alerts) < 3 {
					sa.alerts = append(sa.alerts, al)
				}
			}
		}
	}

	for sid, sa := range bySess {
		maxRole := ""
		maxCount := 0
		for role, n := range sa.byRole {
			if n > maxCount {
				maxCount = n
				maxRole = role
			}
		}
		if maxCount >= 3 || sa.gateFailures > 0 || sa.reviewCaps > 0 || sa.refused >= 2 || sa.handoffs >= 6 {
			title := strings.TrimSpace(sa.title)
			if title == "" {
				title = "Untitled"
			}
			rep.LoopHotspots = append(rep.LoopHotspots, LoopHotspot{
				SessionID:    sid,
				Project:      sa.project,
				Title:        title,
				Handoffs:     sa.handoffs,
				Bounces:      maxCount,
				GateFailures: sa.gateFailures,
				Refused:      sa.refused,
				ReviewCaps:   sa.reviewCaps,
				Tokens:       sa.tokens,
				HotRole:      maxRole,
				SampleAlerts: sa.alerts,
			})
		}
	}

	rep.TotalSessions = len(sessions)
	rep.TotalShare5h = round1(rep.TotalShare5h)
	rep.EstimatedSavings5h = round1(rep.EstimatedSavings5h)
	if rep.TotalShare5h > 0 && rep.EstimatedSavings5h > 0 {
		rep.EstimatedSavingsPct = round1(min(100, (rep.EstimatedSavings5h/rep.TotalShare5h)*100))
	}

	for _, mb := range models {
		if rep.TotalTokens > 0 {
			mb.TokenSharePct = round1(float64(mb.TotalTokens) * 100 / float64(rep.TotalTokens))
		}
		mb.Share5h = round1(mb.Share5h)
		if mb.Agents > 0 {
			mb.AvgOutputTokens = mb.OutputTokens / int64(mb.Agents)
		}
		rep.ModelBreakdown = append(rep.ModelBreakdown, *mb)
	}
	sort.Slice(rep.ModelBreakdown, func(i, j int) bool {
		if rep.ModelBreakdown[i].TotalTokens != rep.ModelBreakdown[j].TotalTokens {
			return rep.ModelBreakdown[i].TotalTokens > rep.ModelBreakdown[j].TotalTokens
		}
		return rep.ModelBreakdown[i].Model < rep.ModelBreakdown[j].Model
	})

	sort.Slice(rep.OverProvisioned, func(i, j int) bool {
		if rep.OverProvisioned[i].Share5h != rep.OverProvisioned[j].Share5h {
			return rep.OverProvisioned[i].Share5h > rep.OverProvisioned[j].Share5h
		}
		return rep.OverProvisioned[i].TotalTokens > rep.OverProvisioned[j].TotalTokens
	})
	if len(rep.OverProvisioned) > 10 {
		rep.OverProvisioned = rep.OverProvisioned[:10]
	}

	sort.Slice(rep.LoopHotspots, func(i, j int) bool {
		si := rep.LoopHotspots[i].GateFailures*3 + rep.LoopHotspots[i].ReviewCaps*3 + rep.LoopHotspots[i].Bounces
		sj := rep.LoopHotspots[j].GateFailures*3 + rep.LoopHotspots[j].ReviewCaps*3 + rep.LoopHotspots[j].Bounces
		if si != sj {
			return si > sj
		}
		return rep.LoopHotspots[i].Handoffs > rep.LoopHotspots[j].Handoffs
	})
	if len(rep.LoopHotspots) > 10 {
		rep.LoopHotspots = rep.LoopHotspots[:10]
	}

	// Deterministic, factual recommendations based strictly on observed data.
	if len(rep.OverProvisioned) > 0 {
		msg := fmt.Sprintf("%d heavy-tier run(s) had small outputs (<= 1,500 output tokens, <= 1 file); routing routine edits to lighter models could save ~%.1f%% of 5h quota.", len(rep.OverProvisioned), rep.EstimatedSavings5h)
		rep.Recommendations = append(rep.Recommendations, msg)
	}
	gateTotal := 0
	for _, h := range rep.LoopHotspots {
		gateTotal += h.GateFailures
	}
	if gateTotal > 0 {
		rep.Recommendations = append(rep.Recommendations, fmt.Sprintf("%d handoff(s) triggered diff/scope gate alerts; add repeatable scripts to .tofu/checks/ to catch these at 0 tokens.", gateTotal))
	}
	if len(rep.LoopHotspots) > 0 && gateTotal == 0 {
		rep.Recommendations = append(rep.Recommendations, fmt.Sprintf("%d session(s) had repeated role bounces; keep max_review_loops at 3 or lower to pause endless review cycles.", len(rep.LoopHotspots)))
	}

	return rep
}

func isHeavyTier(kind, model, effort string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	e := strings.ToLower(strings.TrimSpace(effort))
	if e == "xhigh" || e == "max" || e == "high" {
		return true
	}
	for _, kw := range []string{"opus", "neon", "pro", "ultra", "o1", "o3", "5.4", "gpt-5"} {
		if strings.Contains(m, kw) {
			return true
		}
	}
	_ = kind
	return false
}

func suggestLighterTarget(kind string) string {
	switch kind {
	case "claude":
		return "Sonnet (medium)"
	case "agy":
		return "Helium / Carbon (medium)"
	case "codex":
		return "Codex (medium)"
	default:
		return "medium effort"
	}
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}
