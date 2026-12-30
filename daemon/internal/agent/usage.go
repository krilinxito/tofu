package agent

import (
	"cmp"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Quota windows (DESIGN §18).
const (
	Window5h   = "5h"
	WindowWeek = "week"
)

// Quota is one reading of how much of a subscription window is used. Pool
// names whose limit it is: "claude" for the Anthropic account, "agy-gemini"
// and "agy-3p" for agy's own two model groups.
type Quota struct {
	Pool   string
	Window string
	Used   float64 // percent, 0-100
	Resets int64   // unix seconds, 0 = unknown
	// Minutes is how long the window lasts when it isn't the usual 5 hours or
	// week: Codex's depend on the plan. 0 = the usual.
	Minutes int64 `json:",omitempty"`
}

// Tokens is what one model call (or a sum of them) used.
type Tokens struct {
	Input      int64 `json:"input"`
	Output     int64 `json:"output"`
	CacheRead  int64 `json:"cache_read"`
	CacheWrite int64 `json:"cache_write"`
}

func (t Tokens) Add(o Tokens) Tokens {
	return Tokens{t.Input + o.Input, t.Output + o.Output, t.CacheRead + o.CacheRead, t.CacheWrite + o.CacheWrite}
}

func (t Tokens) Sub(o Tokens) Tokens {
	return Tokens{t.Input - o.Input, t.Output - o.Output, t.CacheRead - o.CacheRead, t.CacheWrite - o.CacheWrite}
}

func (t Tokens) Total() int64 { return t.Input + t.Output + t.CacheRead + t.CacheWrite }

// Weight is how much of a quota the tokens are likely to use, relative to
// other calls: the API's price ratios, which are the same for every Claude
// model. Only used to split a rise of the quota between agents.
func (t Tokens) Weight() float64 {
	return float64(t.Input) + 1.25*float64(t.CacheWrite) + 0.1*float64(t.CacheRead) + 5*float64(t.Output)
}

// Call is the usage of one model call found in a transcript line. A call
// can span several lines with the same ID; the last one counts.
type Call struct {
	ID     string
	Pool   string
	At     time.Time
	Tokens Tokens
}

// UsageOf reads the usage in one transcript line, if it has any.
func UsageOf(kind string, line []byte) (Call, bool) {
	if isACPLine(line) {
		return parseACPUsage(line)
	}
	f, err := parseFields(line)
	if err != nil {
		return Call{}, false
	}
	switch kind {
	case "claude":
		m := f.obj("message")
		u := m.obj("usage")
		if f.str("type") != "assistant" || u == nil {
			return Call{}, false
		}
		t := Tokens{
			Input: get[int64](u, "input_tokens"), Output: get[int64](u, "output_tokens"),
			CacheRead: get[int64](u, "cache_read_input_tokens"), CacheWrite: get[int64](u, "cache_creation_input_tokens"),
		}
		id := m.str("id")
		if id == "" {
			id = f.str("uuid")
		}
		return Call{ID: id, Pool: "claude", At: when(f.str("timestamp")), Tokens: t}, t.Total() > 0
	case "agy":
		if _, ok := f["input_tokens"]; !ok {
			return Call{}, false
		}
		t := Tokens{
			Input: get[int64](f, "input_tokens"), Output: get[int64](f, "output_tokens"),
			CacheRead: get[int64](f, "cache_read_tokens"),
		}
		return Call{
			ID: strconv.FormatInt(get[int64](f, "step_index"), 10), Pool: AgyPool(f.str("model")),
			At: when(f.str("created_at")), Tokens: t,
		}, t.Total() > 0
	}
	return Call{}, false
}

// AgyPool is the quota a model of agy counts against: Gemini models have
// their own, everything else ("Claude and GPT models") shares the other.
func AgyPool(model string) string {
	if strings.Contains(strings.ToLower(model), "gemini") {
		return "agy-gemini"
	}
	return "agy-3p"
}

func when(s string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, s)
	return t
}

// claudeQuota reads rate_limits, which Claude Code reports to subscribers.
func claudeQuota(f fields) []Quota {
	var out []Quota
	rl := f.obj("rate_limits")
	for key, window := range map[string]string{"five_hour": Window5h, "seven_day": WindowWeek} {
		w := rl.obj(key)
		if _, ok := w["used_percentage"]; !ok {
			continue
		}
		out = append(out, Quota{Pool: "claude", Window: window, Used: get[float64](w, "used_percentage"), Resets: get[int64](w, "resets_at")})
	}
	return sorted(out)
}

// agyQuota reads agy's quota buckets: "<group>-5h" and "<group>-weekly",
// with the fraction that is left.
func agyQuota(f fields) []Quota {
	var out []Quota
	for key, raw := range f.obj("quota") {
		group, window, ok := strings.Cut(key, "-")
		if !ok || group == "" {
			continue
		}
		switch window {
		case "5h":
			window = Window5h
		case "weekly":
			window = WindowWeek
		default:
			continue
		}
		var b fields
		if json.Unmarshal(raw, &b) != nil {
			continue
		}
		if _, ok := b["remaining_fraction"]; !ok {
			continue
		}
		left := min(max(get[float64](b, "remaining_fraction"), 0), 1)
		q := Quota{Pool: "agy-" + group, Window: window, Used: (1 - left) * 100}
		if t := when(b.str("reset_time")); !t.IsZero() {
			q.Resets = t.Unix()
		}
		out = append(out, q)
	}
	return sorted(out)
}

func sorted(q []Quota) []Quota {
	slices.SortFunc(q, func(a, b Quota) int { return cmp.Compare(a.Pool+"/"+a.Window, b.Pool+"/"+b.Window) })
	return q
}
