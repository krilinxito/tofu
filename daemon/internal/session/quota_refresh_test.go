package session

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/agent"
)

func TestRenewedWindowIsUnknownUntilTheNextReading(t *testing.T) {
	ctx := context.Background()
	r, _, _, _ := newACPRegistry(t)
	now := time.Now()
	r.d.Now = func() time.Time { return now }
	window := func() WindowUse {
		t.Helper()
		rep, err := r.Usage(ctx, "", "")
		if err != nil || len(rep.Windows) != 1 {
			t.Fatal(err, rep.Windows)
		}
		return rep.Windows[0]
	}
	first := now
	r.testReading(t, reading("claude", 50, now.Add(3*time.Hour)))
	if w := window(); w.Unknown || w.Used != 50 || w.ReadAt != now.Unix() {
		t.Fatalf("read: %+v", w)
	}
	// Said again unchanged: it is as recent as the last time.
	now = now.Add(time.Hour)
	r.testReading(t, reading("claude", 50, first.Add(3*time.Hour)))
	if w := window(); w.ReadAt != now.Unix() {
		t.Fatalf("read again: %+v", w)
	}
	heard := now
	now = first.Add(4 * time.Hour)
	if w := window(); !w.Unknown || w.Used != 0 || w.ReadAt != heard.Unix() {
		t.Fatalf("renewed: %+v", w)
	}
	// A real 0 is known, until its window must have ended.
	r.testReading(t, []agent.Quota{{Pool: "claude", Window: agent.Window5h}})
	if w := window(); w.Unknown || w.ReadAt != now.Unix() {
		t.Fatalf("a real 0: %+v", w)
	}
	now = now.Add(6 * time.Hour)
	if w := window(); !w.Unknown {
		t.Fatalf("an old 0: %+v", w)
	}
}

func TestRefreshQuotaAtMostOnceAMinute(t *testing.T) {
	ctx := context.Background()
	r, _, _, _ := newACPRegistry(t)
	now, reads := time.Now(), 0
	var fail error
	r.d.Now = func() time.Time { return now }
	r.d.FetchAgyUsage = func(context.Context) ([]byte, error) {
		reads++
		return []byte(`{"command":{"data":{"groups":[{"buckets":[{"id":"3p-5h","remaining_fraction":1}]}]}}}`), fail
	}
	for range 2 {
		if err := r.RefreshQuota(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if reads != 1 {
		t.Fatalf("read %d times", reads)
	}
	now, fail = now.Add(time.Minute), errors.New("not signed in")
	if err := r.RefreshQuota(ctx); err == nil || reads != 2 {
		t.Fatalf("a failed reading: %v, %d", err, reads)
	}
}
