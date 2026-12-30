package agent

import "encoding/json"

// CodexPool is the subscription Codex agents use.
const CodexPool = "codex"

// codexShort is the longest window, in minutes, that takes the place of the
// 5-hour one: paid plans have 5 hours and a week, the free one a single day.
const codexShort = 24 * 60

type codexWindow struct {
	UsedPercent float64 `json:"usedPercent"`
	Minutes     int64   `json:"windowDurationMins"`
	ResetsAt    int64   `json:"resetsAt"`
}

// ParseCodexQuota reads the account's windows from Codex's
// account/rateLimits/read and account/rateLimits/updated (ADR 0052).
func ParseCodexQuota(raw []byte) []Quota {
	var doc struct {
		RateLimits struct {
			LimitID   string       `json:"limitId"`
			Primary   *codexWindow `json:"primary"`
			Secondary *codexWindow `json:"secondary"`
		} `json:"rateLimits"`
	}
	if json.Unmarshal(raw, &doc) != nil {
		return nil
	}
	l := doc.RateLimits
	if l.LimitID != "" && l.LimitID != "codex" {
		return nil // the limit of a single model or feature
	}
	var out []Quota
	seen := map[string]bool{}
	for _, w := range []*codexWindow{l.Primary, l.Secondary} {
		if w == nil {
			continue
		}
		q := Quota{Pool: CodexPool, Window: Window5h, Used: min(max(w.UsedPercent, 0), 100), Resets: w.ResetsAt}
		usual := int64(5 * 60)
		if w.Minutes > codexShort {
			q.Window, usual = WindowWeek, 7*24*60
		}
		if w.Minutes != usual {
			q.Minutes = w.Minutes
		}
		if !seen[q.Window] {
			seen[q.Window] = true
			out = append(out, q)
		}
	}
	return out
}
