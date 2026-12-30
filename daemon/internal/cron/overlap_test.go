package cron

import (
	"testing"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/store"
)

func TestSlowCronDoesNotHoldOthers(t *testing.T) {
	base := time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)
	sc, _, _, st, clk := setupScheduler(t, base)
	for _, c := range []store.Cron{
		{ID: "SLOW", Name: "slow", ProjectID: "proj", Schedule: "* * * * *", Enabled: true, RunMode: store.CronRunModeScript, ScriptCmd: "sleep 3"},
		{ID: "NEXT", Name: "next", ProjectID: "proj", Schedule: "1 9 * * *", Enabled: true, RunMode: store.CronRunModeScript, ScriptCmd: "true"},
	} {
		if err := st.PutCron(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	began := time.Now()
	first := sc.start(ctx)
	clk.t = base.Add(time.Minute)
	sc.start(ctx).Wait() // NEXT runs; SLOW is still going, so it isn't started twice
	if d := time.Since(began); d > 2500*time.Millisecond {
		t.Fatalf("a slow cron held the others for %s", d)
	}
	if runs, _ := st.ListCronRuns(ctx, "NEXT", 10); len(runs) != 1 {
		t.Fatalf("NEXT ran %d times", len(runs))
	}
	first.Wait()
	if runs, _ := st.ListCronRuns(ctx, "SLOW", 10); len(runs) != 1 {
		t.Fatalf("SLOW ran %d times, want 1", len(runs))
	}
}
