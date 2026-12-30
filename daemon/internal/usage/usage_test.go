package usage

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/agent"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestFileRead(t *testing.T) {
	p := filepath.Join(t.TempDir(), "t.jsonl")
	line := func(id string, out int) string {
		return `{"type":"assistant","timestamp":"2026-12-14T10:00:00Z","message":{"id":"` + id +
			`","usage":{"input_tokens":10,"output_tokens":` + itoa(out) + `}}}` + "\n"
	}
	write := func(s string) {
		f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		f.WriteString(s)
		f.Close()
	}
	f := &File{Path: p}
	if c, err := f.Read("claude"); err != nil || c != nil {
		t.Fatalf("missing file: %v %v", c, err)
	}
	write(line("a", 5) + `{"type":"user"}` + "\n" + line("a", 9) + line("b", 1)[:20]) // b isn't finished
	c, err := f.Read("claude")
	var sum agent.Tokens
	for _, x := range c {
		sum = sum.Add(x.Tokens)
	}
	if err != nil || len(c) != 2 || sum.Output != 9 || sum.Input != 10 {
		t.Fatalf("first read: %+v %v", c, err)
	}
	write(line("b", 1)[20:] + line("b", 4))
	c, _ = f.Read("claude")
	sum = agent.Tokens{}
	for _, x := range c {
		sum = sum.Add(x.Tokens)
	}
	if len(c) != 2 || sum.Output != 4 || sum.Input != 10 {
		t.Fatalf("second read: %+v", c)
	}
	// A new file in the same place starts over.
	os.WriteFile(p, []byte(line("z", 2)), 0o600)
	if c, _ := f.Read("claude"); len(c) != 1 || c[0].Tokens.Output != 2 {
		t.Fatalf("after replace: %+v", c)
	}
}

func itoa(n int) string { return string(rune('0' + n)) }

func TestSplit(t *testing.T) {
	t0 := time.Unix(1_800_000_000, 0)
	tr := NewTracker()
	q := agent.Quota{Pool: "claude", Window: agent.Window5h, Used: 10, Resets: 5000}
	a, b, c := Key{"A", ""}, Key{"B", ""}, Key{"A", "sub1"}
	tr.Work("claude", a, 100, t0) // before anything is known: not counted
	if got, _ := tr.Read(q, t0); got != nil {
		t.Fatalf("first reading split %v", got)
	}
	tr.Work("claude", a, 300, t0.Add(time.Second))
	tr.Work("claude", b, 100, t0.Add(2*time.Second))
	tr.Work("claude", c, 100, t0.Add(2*time.Second))
	tr.Work("agy-gemini", b, 1000, t0.Add(2*time.Second)) // another pool
	if got, _ := tr.Read(q, t0.Add(3*time.Second)); got != nil {
		t.Fatal("no rise, but split")
	}
	q.Used = 15
	got, reset := tr.Read(q, t0.Add(4*time.Second))
	if reset || !near(got[a], 3) || !near(got[b], 1) || !near(got[c], 1) || len(got) != 3 {
		t.Fatalf("split = %v reset=%v", got, reset)
	}
	// Work only counts once.
	q.Used = 16
	if got, _ := tr.Read(q, t0.Add(5*time.Second)); got != nil {
		t.Fatalf("nobody worked, split %v", got)
	}
	// A new window starts from zero; reset times move a little between reports.
	tr.Work("claude", b, 1, t0.Add(6*time.Second))
	q.Used, q.Resets = 2, 5000+5*3600
	if got, reset := tr.Read(q, t0.Add(7*time.Second)); !reset || !near(got[b], 2) {
		t.Fatalf("new window split %v reset=%v", got, reset)
	}
	tr.Work("claude", b, 1, t0.Add(8*time.Second))
	q.Used, q.Resets = 3, 5000+5*3600+12
	if got, reset := tr.Read(q, t0.Add(9*time.Second)); reset || !near(got[b], 1) {
		t.Fatalf("moved reset split %v reset=%v", got, reset)
	}
	// A lower reading in the same window is stale (an idle session repeating
	// old numbers): ignored, so the next real one isn't taken for a big rise.
	tr.Work("claude", a, 1, t0.Add(10*time.Second))
	q.Used = 2
	if tr.Changed(q, t0.Add(11*time.Second)) {
		t.Fatal("a stale reading counts as new")
	}
	if got, _ := tr.Read(q, t0.Add(11*time.Second)); got != nil {
		t.Fatalf("went down: %v", got)
	}
	q.Used = 4
	if got, _ := tr.Read(q, t0.Add(12*time.Second)); !near(got[a], 1) {
		t.Fatalf("after a stale reading: %v", got)
	}
	// Seen on the PC: the week read 33, 14 (an idle session), 35.
	w := agent.Quota{Pool: "claude", Window: agent.WindowWeek, Used: 33, Resets: 9000}
	tr.Read(w, t0.Add(13*time.Second))
	tr.Work("claude", b, 1, t0.Add(14*time.Second))
	w.Used = 14
	tr.Read(w, t0.Add(15*time.Second))
	w.Used = 35
	if got, _ := tr.Read(w, t0.Add(16*time.Second)); !near(got[b], 2) {
		t.Fatalf("week after a stale reading: %v", got)
	}
}

func TestWindowResetWithoutResetTimeAndExpire(t *testing.T) {
	t0 := time.Unix(1_800_000_000, 0)
	resetAt := t0.Add(5 * time.Hour)
	tr := NewTracker()
	a := Key{"A", ""}

	// Window reaches 97% before reset.
	q := agent.Quota{Pool: "agy-gemini", Window: agent.Window5h, Used: 97, Resets: resetAt.Unix()}
	tr.Read(q, t0)
	tr.Work("agy-gemini", a, 100, t0.Add(time.Minute))

	// Before reset time, a 0% reading with no reset_time is still stale.
	fresh := agent.Quota{Pool: "agy-gemini", Window: agent.Window5h, Used: 0, Resets: 0}
	if tr.Changed(fresh, t0.Add(2*time.Hour)) {
		t.Fatal("0% before reset time should be stale")
	}

	// After reset time, a 0% reading with no reset_time (like agy's remaining_fraction=1)
	// resets the window and clears old pending work.
	after := resetAt.Add(time.Minute)
	if !tr.Changed(fresh, after) {
		t.Fatal("0% after reset time should trigger reset")
	}
	if got, reset := tr.Read(fresh, after); !reset || got != nil {
		t.Fatalf("reset to 0: got=%v reset=%v", got, reset)
	}

	// Late repeat from an idle session still carrying the old reset time is ignored.
	if tr.Changed(q, after.Add(time.Second)) {
		t.Fatal("old window reading after reset should be stale")
	}

	// New work in the new window counts from 0%.
	tr.Work("agy-gemini", a, 50, after.Add(2*time.Second))
	next := agent.Quota{Pool: "agy-gemini", Window: agent.Window5h, Used: 4, Resets: resetAt.Add(5 * time.Hour).Unix()}
	if got, reset := tr.Read(next, after.Add(3*time.Second)); reset || !near(got[a], 4) {
		t.Fatalf("new window first rise: got=%v reset=%v", got, reset)
	}

	// Expire resets a window whose reset time has passed.
	exp := tr.Expire(resetAt.Add(5*time.Hour + time.Second))
	if len(exp) != 1 || exp[0].Pool != "agy-gemini" || exp[0].Used != 0 || exp[0].Resets != 0 {
		t.Fatalf("expire = %+v", exp)
	}
	if exp2 := tr.Expire(resetAt.Add(5*time.Hour + 2*time.Second)); len(exp2) != 0 {
		t.Fatalf("second expire = %+v", exp2)
	}
}

// Seen in a real session: an agent that had just started got the 3 points
// the account had used elsewhere since Tofu's last reading.
func TestColdStartIsNotChargedForUseElsewhere(t *testing.T) {
	t0 := time.Unix(1_800_000_000, 0)
	a := Key{"A", ""}
	for _, c := range []struct {
		name           string
		pool           string
		quiet, reading time.Duration
		want           float64
	}{
		{"just started after a quiet time", "claude", 10 * time.Minute, 5 * time.Second, 1},
		{"worked for a while", "claude", 10 * time.Minute, 5 * time.Minute, 3},
		{"no quiet time", "claude", time.Minute, 5 * time.Second, 3},
		{"read at the end of a turn", "agy-gemini", 10 * time.Minute, 5 * time.Second, 3},
	} {
		tr := NewTracker()
		q := agent.Quota{Pool: c.pool, Window: agent.Window5h, Used: 12, Resets: 1_800_090_000}
		tr.Read(q, t0)
		began := t0.Add(c.quiet)
		tr.Work(c.pool, a, 100, began)
		q.Used = 15
		if got, _ := tr.Read(q, began.Add(c.reading)); !near(got[a], c.want) {
			t.Errorf("%s: %v, want %v", c.name, got[a], c.want)
		}
		// The next rise counts whole again.
		tr.Work(c.pool, a, 100, began.Add(c.reading+time.Second))
		q.Used = 17
		if got, _ := tr.Read(q, began.Add(c.reading+2*time.Second)); !near(got[a], 2) {
			t.Errorf("%s, next: %v", c.name, got[a])
		}
	}
}
