package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/agent"
	"github.com/krilinxito/tofu/daemon/internal/api"
	"github.com/krilinxito/tofu/daemon/internal/session"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

// runUsage prints what the agents used of the subscriptions. Run by an
// agent, it also shows that agent's own task and budget. It only reads.
func runUsage(args []string) error {
	asJSON := len(args) == 1 && args[0] == "--json"
	if len(args) > 1 || (len(args) == 1 && !asJSON) {
		return errors.New("usage: tofu usage [--json]")
	}
	var r session.Report
	var err error
	if base, id := os.Getenv("TOFU_API"), os.Getenv("TOFU_AGENT_ID"); base != "" && id != "" {
		err = getInternal(base+"/internal/usage", id, &r)
	} else {
		var c *client
		if _, c, err = connect(); err == nil {
			err = c.do("GET", "/usage", nil, &r)
		}
	}
	if err != nil {
		return err
	}
	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(r)
	}
	printUsage(os.Stdout, r, time.Now())
	return nil
}

func getInternal(u, agentID string, out any) error {
	req, err := http.NewRequest("GET", u, nil)
	if err != nil {
		return err
	}
	req.Header.Set(api.HeaderAgent, agentID)
	res, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return fmt.Errorf("daemon not reachable: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		var e struct{ Error struct{ Message string } }
		json.NewDecoder(res.Body).Decode(&e)
		return fmt.Errorf("daemon: %s %s", res.Status, e.Error.Message)
	}
	return json.NewDecoder(res.Body).Decode(out)
}

var poolNames = map[string]string{"claude": "Claude", "agy-gemini": "Antigravity, Gemini", "agy-3p": "Antigravity, other models", "codex": "Codex"}

func printUsage(w io.Writer, r session.Report, now time.Time) {
	fmt.Fprintln(w, "Subscription windows")
	windows := map[string]map[string]session.WindowUse{}
	var pools []string
	for _, q := range r.Windows {
		if windows[q.Pool] == nil {
			windows[q.Pool] = map[string]session.WindowUse{}
			pools = append(pools, q.Pool)
		}
		windows[q.Pool][q.Window] = q
	}
	if len(pools) == 0 {
		fmt.Fprintln(w, "  nothing reported yet (agents report it while they work)")
	}
	for _, p := range pools {
		var parts []string
		for _, win := range []struct{ key, name string }{{agent.Window5h, "5-hour"}, {agent.WindowWeek, "week"}} {
			if q, ok := windows[p][win.key]; ok {
				name := win.name
				if q.Minutes > 0 {
					name = fmt.Sprintf("%d-hour", (q.Minutes+59)/60)
				}
				s := fmt.Sprintf("%s %.0f %% used", name, q.Used)
				if q.Unknown {
					s = name + " unknown (renewed since the last reading)"
				} else if q.Resets > now.Unix() {
					s += ", resets in " + until(time.Unix(q.Resets, 0).Sub(now))
				}
				parts = append(parts, s)
			}
		}
		name := poolNames[p]
		if name == "" {
			name = p
		}
		fmt.Fprintf(w, "  %s: %s\n", name, strings.Join(parts, " · "))
	}
	fmt.Fprintln(w, "\nShares are estimates: each rise of a window is split among the agents working then, by their tokens.")

	for _, t := range r.Running {
		if t.Agent.ID != r.Self {
			continue
		}
		a := t.Agent
		fmt.Fprintf(w, "\nThis task (%s %s): %s\n", a.Kind, short(a.ID), oneLine(t.Title, 70))
		fmt.Fprintf(w, "  used ≈ %s of the 5-hour window, %s of the week, %s tokens\n", pct(a.Usage.Share5h), pct(a.Usage.ShareWeek), tokens(a.Usage.Tokens))
		fmt.Fprintf(w, "  budget: %s\n", budgetLine(a.Budget, a.Usage.Share5h))
		for _, s := range a.Subagents {
			if s.Usage == nil {
				continue
			}
			fmt.Fprintf(w, "  subagent %s: ≈ %s, %s tokens\n", oneLine(either(s.Description, s.Type), 50), pct(s.Usage.Share5h), tokens(s.Usage.Tokens))
		}
		if a.Budget.SubWarnPct > 0 {
			fmt.Fprintf(w, "  each subagent: the user is warned past %s\n", pct(a.Budget.SubWarnPct))
		}
	}

	if len(r.Running) > 0 {
		fmt.Fprintln(w, "\nRunning now")
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		for _, t := range r.Running {
			a := t.Agent
			fmt.Fprintf(tw, "  %s %s\t%s\t%s\t≈ %s\t%s tokens\n", a.Kind, short(a.ID), t.Project, oneLine(t.Title, 40), pct(a.Usage.Share5h), tokens(a.Usage.Tokens))
		}
		tw.Flush()
	}
	if len(r.Past) > 0 {
		fmt.Fprintln(w, "\nDone in the last 30 days")
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		for _, p := range r.Past {
			extra := ""
			if p.Subs > 0 {
				extra = fmt.Sprintf(", %d subagents", p.Subs)
			}
			if p.Stopped {
				extra += ", stopped at its budget"
			}
			fmt.Fprintf(tw, "  %s\t%s\t≈ %s\t%s tokens\t%s%s\n", oneLine(p.Task, 40), p.Kind, pct(p.Share5h), tokens(p.Tokens),
				until(time.Duration(p.Ended-p.Started)*time.Second), extra)
		}
		tw.Flush()
	}
}

func budgetLine(b store.Budget, used float64) string {
	var parts []string
	if b.WarnPct > 0 {
		parts = append(parts, "the user is warned at "+pct(b.WarnPct))
	}
	if b.StopPct > 0 {
		parts = append(parts, fmt.Sprintf("it stops at %s (%s left)", pct(b.StopPct), pct(max(b.StopPct-used, 0))))
	}
	if b.AccountStopPct > 0 {
		parts = append(parts, "it stops once the whole account is at "+pct(b.AccountStopPct))
	}
	if b.SessionStopPct > 0 {
		parts = append(parts, "it stops once its session used "+pct(b.SessionStopPct))
	}
	if b.AccountWeekStopPct > 0 {
		parts = append(parts, "it stops once the account's week is at "+pct(b.AccountWeekStopPct))
	}
	if len(parts) == 0 {
		return "none"
	}
	return strings.Join(parts, ", ")
}

func pct(v float64) string {
	switch {
	case v == 0:
		return "0 %"
	case v < 0.1:
		return "<0.1 %"
	case v < 10:
		return fmt.Sprintf("%.1f %%", v)
	}
	return fmt.Sprintf("%.0f %%", v)
}

func tokens(t agent.Tokens) string {
	n := float64(t.Total())
	switch {
	case n >= 1e6:
		return fmt.Sprintf("%.1fM", n/1e6)
	case n >= 1e3:
		return fmt.Sprintf("%.0fk", n/1e3)
	}
	return fmt.Sprintf("%.0f", n)
}

func until(d time.Duration) string {
	switch {
	case d >= 24*time.Hour:
		return fmt.Sprintf("%dd %dh", int(d.Hours())/24, int(d.Hours())%24)
	case d >= time.Hour:
		return fmt.Sprintf("%dh %dm", int(d.Hours()), int(d.Minutes())%60)
	}
	return fmt.Sprintf("%dm", max(int(d.Minutes()), 1))
}

func oneLine(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return "(untitled)"
	}
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

func either(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
