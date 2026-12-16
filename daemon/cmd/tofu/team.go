package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/api"
	"github.com/krilinxito/tofu/daemon/internal/session"
)

const teamHelp = `tofu team: work with the other agents of this session's team (DESIGN §9.7)

  tofu team                         who is in the team, and the tasks handed out
  tofu team ask <role|agent> <task> hand a role (or one agent) a complete task;
                                    prints the handoff id. Tofu starts an agent
                                    of that role if none is free
  tofu team wait <handoff> [--timeout SECONDS]
                                    wait (up to 540 s, default 300) until it is
                                    done, then print its answer; run it again
                                    while it says "still working"
  tofu team stop <agent>            stop an agent the team no longer needs

You hand tasks only to the roles that report to you (the orchestrator's are
the roles with no other lead). A task for a Claude agent may wait for
the user to approve it. Give each task everything it needs: the other agent
sees only what you write.`

// runTeam is run by an agent of a team, inside Tofu (TOFU_TEAM_KEY).
func runTeam(args []string) error {
	base, id, key := os.Getenv("TOFU_API"), os.Getenv("TOFU_AGENT_ID"), os.Getenv("TOFU_TEAM_KEY")
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help" || args[0] == "help") {
		fmt.Println(teamHelp)
		return nil
	}
	if base == "" || id == "" || key == "" {
		return errors.New("tofu team works only inside an agent of a Tofu team")
	}
	t := teamClient{base: base, id: id, key: key}
	switch {
	case len(args) == 0 || (len(args) == 1 && args[0] == "list"):
		var v session.TeamView
		if err := t.do("GET", "/internal/team", nil, &v); err != nil {
			return err
		}
		printTeam(os.Stdout, v)
		return nil
	case args[0] == "ask" && len(args) >= 3:
		var h session.Handoff
		if err := t.do("POST", "/internal/team/ask", map[string]string{"to": args[1], "text": strings.Join(args[2:], " ")}, &h); err != nil {
			return err
		}
		fmt.Printf("%s: %s, task for %s\n", h.ID, h.State, h.Role)
		if h.State == session.HandApproval {
			fmt.Println("It waits for the user to approve it. `tofu team wait` follows it.")
		}
		return nil
	case args[0] == "wait" && (len(args) == 2 || len(args) == 4 && args[2] == "--timeout"):
		secs := 300
		if len(args) == 4 {
			n, err := strconv.Atoi(args[3])
			if err != nil || n <= 0 {
				return errors.New("--timeout takes seconds")
			}
			secs = min(n, 540)
		}
		var res struct {
			Handoff session.Handoff
			Reply   string
		}
		q := url.Values{"id": {args[1]}, "timeout": {strconv.Itoa(secs)}}
		t.timeout = time.Duration(secs+30) * time.Second
		if err := t.do("GET", "/internal/team/wait?"+q.Encode(), nil, &res); err != nil {
			return err
		}
		printWait(os.Stdout, res.Handoff, res.Reply)
		return nil
	case args[0] == "stop" && len(args) == 2:
		return t.do("POST", "/internal/team/stop", map[string]string{"agent": args[1]}, nil)
	}
	return errors.New(teamHelp)
}

type teamClient struct {
	base, id, key string
	timeout       time.Duration
}

func (t teamClient) do(method, path string, body, out any) error {
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, t.base+path, r)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(api.HeaderAgent, t.id)
	req.Header.Set(api.HeaderKey, t.key)
	c := http.Client{Timeout: max(t.timeout, 15*time.Second), Transport: &http.Transport{Proxy: nil}}
	res, err := c.Do(req)
	if err != nil {
		return fmt.Errorf("daemon not reachable: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		var e struct{ Error struct{ Message string } }
		json.NewDecoder(res.Body).Decode(&e)
		return fmt.Errorf("%s", e.Error.Message)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(res.Body).Decode(out)
}

func printTeam(w io.Writer, v session.TeamView) {
	fmt.Fprintf(w, "You are the %s.\n\nRoles\n", v.Me)
	tw := tabwriter.NewWriter(w, 2, 4, 2, ' ', 0)
	for _, m := range v.Team.Members {
		model := m.Model
		if model == "" {
			model = "default model"
		}
		lead := ""
		if l := m.Lead(); l == v.Me {
			lead = "reports to you"
		} else if l != "" {
			lead = "reports to " + l
		}
		fmt.Fprintf(tw, "  %s\t%s, %s\t%d at most\t%s\t%s\n", m.Role, m.Kind, model, max(m.Max, 1), lead, m.Note)
	}
	tw.Flush()
	fmt.Fprintln(w, "\nAgents")
	tw = tabwriter.NewWriter(w, 2, 4, 2, ' ', 0)
	for _, a := range v.Agents {
		fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\n", a.ID[len(a.ID)-6:], a.Role, a.Kind, a.State)
	}
	tw.Flush()
	if len(v.Handoffs) > 0 {
		fmt.Fprintln(w, "\nTasks handed out")
		tw = tabwriter.NewWriter(w, 2, 4, 2, ' ', 0)
		for _, h := range v.Handoffs {
			fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\n", h.ID, h.Role, h.State, oneLine(h.Text, 60))
		}
		tw.Flush()
	}
}

func printWait(w io.Writer, h session.Handoff, reply string) {
	switch h.State {
	case session.HandDone:
		fmt.Fprintf(w, "%s is done. The %s answered:\n\n%s\n", h.ID, h.Role, reply)
	case session.HandNeeds:
		fmt.Fprintf(w, "%s: the %s is asking the user something. Wait again later.\n", h.ID, h.Role)
	case session.HandApproval:
		fmt.Fprintf(w, "%s still waits for the user to approve it. Wait again later.\n", h.ID)
	case session.HandEnded:
		fmt.Fprintf(w, "%s: the %s's agent ended before finishing.\n", h.ID, h.Role)
	case session.HandRefused:
		fmt.Fprintf(w, "%s: the user didn't let this task through.\n", h.ID)
	default:
		fmt.Fprintf(w, "%s: the %s is still working. Run tofu team wait %s again.\n", h.ID, h.Role, h.ID)
	}
}
