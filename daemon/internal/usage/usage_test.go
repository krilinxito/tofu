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
	if got := tr.Read(q, t0); got != nil {
		t.Fatalf("first reading split %v", got)
	}
	tr.Work("claude", a, 300, t0.Add(time.Second))
	tr.Work("claude", b, 100, t0.Add(2*time.Second))
	tr.Work("claude", c, 100, t0.Add(2*time.Second))
	tr.Work("agy-gemini", b, 1000, t0.Add(2*time.Second)) // another pool
	if tr.Read(q, t0.Add(3*time.Second)) != nil {
		t.Fatal("no rise, but split")
	}
	q.Used = 15
	got := tr.Read(q, t0.Add(4*time.Second))
	if !near(got[a], 3) || !near(got[b], 1) || !near(got[c], 1) || len(got) != 3 {
		t.Fatalf("split = %v", got)
	}
	// Work only counts once.
	q.Used = 16
	if got := tr.Read(q, t0.Add(5*time.Second)); got != nil {
		t.Fatalf("nobody worked, split %v", got)
	}
	// A new window starts from zero; reset times move a little between reports.
	tr.Work("claude", b, 1, t0.Add(6*time.Second))
	q.Used, q.Resets = 2, 5000+5*3600
	if got := tr.Read(q, t0.Add(7*time.Second)); !near(got[b], 2) {
		t.Fatalf("new window split %v", got)
	}
	tr.Work("claude", b, 1, t0.Add(8*time.Second))
	q.Used, q.Resets = 3, 5000+5*3600+12
	if got := tr.Read(q, t0.Add(9*time.Second)); !near(got[b], 1) {
		t.Fatalf("moved reset split %v", got)
	}
	// A lower reading in the same window is stale (an idle session repeating
	// old numbers): ignored, so the next real one isn't taken for a big rise.
	tr.Work("claude", a, 1, t0.Add(10*time.Second))
	q.Used = 2
	if tr.Changed(q) {
		t.Fatal("a stale reading counts as new")
	}
	if got := tr.Read(q, t0.Add(11*time.Second)); got != nil {
		t.Fatalf("went down: %v", got)
	}
	q.Used = 4
	if got := tr.Read(q, t0.Add(12*time.Second)); !near(got[a], 1) {
		t.Fatalf("after a stale reading: %v", got)
	}
	// Seen on the PC: the week read 33, 14 (an idle session), 35.
	w := agent.Quota{Pool: "claude", Window: agent.WindowWeek, Used: 33, Resets: 9000}
	tr.Read(w, t0.Add(13*time.Second))
	tr.Work("claude", b, 1, t0.Add(14*time.Second))
	w.Used = 14
	tr.Read(w, t0.Add(15*time.Second))
	w.Used = 35
	if got := tr.Read(w, t0.Add(16*time.Second)); !near(got[b], 2) {
		t.Fatalf("week after a stale reading: %v", got)
	}
}
