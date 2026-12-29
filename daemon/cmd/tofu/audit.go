package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"

	usagerep "github.com/krilinxito/tofu/daemon/internal/usage"
)

// runAudit runs the deterministic 0-token efficiency & loop-hotspot audit over
// local SQLite usage and handoff history (ADR 0039).
func runAudit(args []string) error {
	days := 30
	project := ""
	asJSON := false
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--json":
			asJSON = true
		case "--days":
			if i+1 >= len(args) {
				return errors.New("usage: tofu audit [--days 30|90|180] [--project SLUG] [--json]")
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n <= 0 {
				return fmt.Errorf("invalid --days %q", args[i])
			}
			days = n
		case "--project":
			if i+1 >= len(args) {
				return errors.New("usage: tofu audit [--days 30|90|180] [--project SLUG] [--json]")
			}
			i++
			project = strings.TrimSpace(args[i])
		case "-h", "--help":
			fmt.Println("usage: tofu audit [--days 30|90|180] [--project SLUG] [--json]")
			return nil
		default:
			return fmt.Errorf("unknown flag %q (usage: tofu audit [--days 30|90|180] [--project SLUG] [--json])", args[i])
		}
	}

	_, c, err := connect()
	if err != nil {
		return err
	}
	q := url.Values{"days": {strconv.Itoa(days)}}
	if project != "" {
		q.Set("project", project)
	}
	var rep usagerep.AuditReport
	if err := c.do("GET", "/usage/audit?"+q.Encode(), nil, &rep); err != nil {
		return err
	}
	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(rep)
	}
	printAudit(os.Stdout, rep)
	return nil
}

func printAudit(w io.Writer, rep usagerep.AuditReport) {
	scope := "all projects"
	if rep.Project != "" {
		scope = rep.Project
	}
	fmt.Fprintf(w, "Tofu Efficiency Audit (%dd, %s) — 0 tokens\n", rep.Days, scope)
	fmt.Fprintf(w, "  Sessions: %d   Agents: %d   Tokens: %s   5h Share: %.1f%%\n",
		rep.TotalSessions, rep.TotalAgents, compactCount(rep.TotalTokens), rep.TotalShare5h)
	if rep.EstimatedSavings5h > 0 {
		fmt.Fprintf(w, "  Potential 5h savings: ~%.1f%% (%.1f%% of total)\n", rep.EstimatedSavings5h, rep.EstimatedSavingsPct)
	}

	if len(rep.ModelBreakdown) > 0 {
		fmt.Fprintln(w, "\nModel burn breakdown")
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "  KIND\tMODEL\tEFFORT\tRUNS\tTOKENS\tSHARE\t5H PCT")
		for _, m := range rep.ModelBreakdown {
			eff := m.Effort
			if eff == "" {
				eff = "-"
			}
			fmt.Fprintf(tw, "  %s\t%s\t%s\t%d\t%s\t%.1f%%\t%.1f%%\n",
				m.Kind, m.Model, eff, m.Agents, compactCount(m.TotalTokens), m.TokenSharePct, m.Share5h)
		}
		tw.Flush()
	}

	if len(rep.OverProvisioned) > 0 {
		fmt.Fprintln(w, "\nOver-provisioned runs (heavy model/effort, small output)")
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		for _, hit := range rep.OverProvisioned {
			fmt.Fprintf(tw, "  %s\t%s\t%s %s\tout:%s\t5h:%.1f%%\ttry %s\n",
				hit.Project, oneLine(hit.Title, 32), hit.Model, hit.Effort,
				compactCount(hit.OutputTokens), hit.Share5h, hit.SuggestedTarget)
		}
		tw.Flush()
	}

	if len(rep.LoopHotspots) > 0 {
		fmt.Fprintln(w, "\nLoop & retry hotspots")
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		for _, hs := range rep.LoopHotspots {
			fmt.Fprintf(tw, "  %s\t%s\thandoffs:%d\tbounces:%d (%s)\tgates:%d\tcaps:%d\n",
				hs.Project, oneLine(hs.Title, 32), hs.Handoffs, hs.Bounces, hs.HotRole, hs.GateFailures, hs.ReviewCaps)
		}
		tw.Flush()
	}

	if len(rep.Recommendations) > 0 {
		fmt.Fprintln(w, "\nRecommendations")
		for _, r := range rep.Recommendations {
			fmt.Fprintf(w, "  - %s\n", r)
		}
	}
}
