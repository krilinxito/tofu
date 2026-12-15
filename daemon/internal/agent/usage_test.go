package agent

import (
	"bufio"
	"bytes"
	"reflect"
	"testing"
)

func TestQuotaFixtures(t *testing.T) {
	b, _ := Parse("claude", SourceStatusline, sample(t, "claude/statusline.json"))
	want := []Quota{
		{Pool: "claude", Window: Window5h, Used: 58, Resets: 1797223200},
		{Pool: "claude", Window: WindowWeek, Used: 8, Resets: 1797757200},
	}
	if !reflect.DeepEqual(b.Quota, want) {
		t.Errorf("claude quota = %+v", b.Quota)
	}
	b, _ = Parse("agy", SourceStatusline, sample(t, "agy/statusline-idle-confirm-subagent.json"))
	if len(b.Quota) != 4 {
		t.Fatalf("agy quota = %+v", b.Quota)
	}
	g := b.Quota[1] // sorted: agy-3p/5h, agy-3p/week, agy-gemini/5h, agy-gemini/week
	if g.Pool != "agy-3p" || g.Window != WindowWeek || g.Used != 0 {
		t.Errorf("agy 3p week = %+v", g)
	}
	g = b.Quota[3]
	if g.Pool != "agy-gemini" || g.Window != WindowWeek || g.Used < 45.7 || g.Used > 45.72 || g.Resets == 0 {
		t.Errorf("agy gemini week = %+v", g)
	}
	// Signed out: no quota at all.
	if b, _ := Parse("agy", SourceStatusline, sample(t, "agy/statusline-authenticating.json")); len(b.Quota) != 0 {
		t.Errorf("signed out quota = %+v", b.Quota)
	}
}

// calls sums a transcript the way the usage reader does: a call repeated
// on several lines counts once, with its last numbers.
func calls(t *testing.T, kind, name string) (n int, sum Tokens, pools map[string]bool) {
	sc := bufio.NewScanner(bytes.NewReader(sample(t, name)))
	sc.Buffer(nil, 1<<24)
	pools = map[string]bool{}
	last := Call{}
	for sc.Scan() {
		c, ok := UsageOf(kind, sc.Bytes())
		if !ok {
			continue
		}
		if c.At.IsZero() {
			t.Errorf("%s: call %s has no time", name, c.ID)
		}
		pools[c.Pool] = true
		if c.ID == last.ID {
			sum = sum.Sub(last.Tokens)
		} else {
			n++
		}
		sum, last = sum.Add(c.Tokens), c
	}
	return n, sum, pools
}

func TestUsageOf(t *testing.T) {
	n, sum, pools := calls(t, "claude", "claude/transcript.jsonl")
	if n != 8 || sum.Output != 85+51+194+141+161+141+10+3 || sum.CacheWrite != 55455+124+75+602+596+57+213+52 || !pools["claude"] {
		t.Errorf("claude: %d calls, %+v, %v", n, sum, pools)
	}
	n, sum, _ = calls(t, "claude", "claude/transcript-subagent.jsonl")
	if n != 2 || sum.Output != 353+139 {
		t.Errorf("claude subagent: %d calls, %+v", n, sum)
	}
	n, sum, pools = calls(t, "agy", "agy/transcript.jsonl")
	if n != 5 || sum.Input != 9339+2131+2209+2372+2245 || sum.CacheRead != 7290+7372+7532+7855 || !pools["agy-gemini"] || len(pools) != 1 {
		t.Errorf("agy: %d calls, %+v, %v", n, sum, pools)
	}
	if _, ok := UsageOf("claude", []byte(`{"type":"user","message":{"usage":{"input_tokens":5}}}`)); ok {
		t.Error("a user line counted")
	}
	if _, ok := UsageOf("agy", []byte(`not json`)); ok {
		t.Error("bad line counted")
	}
	if c, _ := UsageOf("agy", []byte(`{"step_index":2,"model":"claude-opus","input_tokens":3}`)); c.Pool != "agy-3p" {
		t.Errorf("agy claude model pool = %q", c.Pool)
	}
}
