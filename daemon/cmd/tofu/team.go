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
	"unicode/utf8"

	"github.com/krilinxito/tofu/daemon/internal/api"
	"github.com/krilinxito/tofu/daemon/internal/project"
	"github.com/krilinxito/tofu/daemon/internal/session"
)

const defaultWaitReply = 2_500

// checksTimeout is for what runs the project's checks, maybe after others
// in the merge queue.
const checksTimeout = 10 * time.Minute

const teamHelp = `tofu team: work with the other agents of this session's team (DESIGN §9.7)

  tofu team                         who is in the team, context/tokens, and tasks (with files changed)
  tofu team ask [flags] <role|agent> <task>
                                    hand a role (or one agent) a task; prints the handoff id.
                                    Tofu starts an agent of that role if none is free.
      --fresh                       clear an idle agent's context (/clear) before sending the task
      --continue                    keep its context, for a correction to what it just did
                                    (also when its role starts each task fresh)
      --worktree <name>             run in (or target) git worktree <name> (branch tofu/<name>)
      --file <path|->               read the task text from a file (or stdin with -)
  tofu team wait <id> [<id>...] [--any] [--timeout SECONDS] [--full]
                                    wait (up to 540 s, default 300) until all (or --any) finish,
                                    then print files changed and answer (use --full for untruncated)
  tofu team diff [id|agent|wt] [path]
                                    show the git diff of a worktree/checkout, or snapshot changes when not using git
  tofu team merge <id|agent|wt> [--remove]
                                    merge a worker's committed worktree branch into main checkout, in turn
                                    and after the project's checks pass on it together with main
  tofu team verify <id>             run the project's checks where a finished task was done
  tofu team note "<text>"           pin a shared contract, asset path, or decision on the team board
  tofu team note rm <id>            remove a note from the team board
  tofu team msg <role|all> "<text>" send a non-blocking mailbox message to another role (no wait)
  tofu team inbox [--all]           read unread (or --all) mailbox messages addressed to your role
  tofu team clear <agent>           clear an idle agent's context (/clear) without restarting it
  tofu team cancel <id>             cancel an open handoff (e.g. pending approval or stuck)
  tofu team stop <agent>            stop an agent the team no longer needs
  tofu team start <blueprint> [--reason "..."] [--timeout SECONDS]
                                    activate a saved blueprint as a temporary team on this session
                                    (waits for user confirmation unless auto-start is enabled)
  tofu team disband                 stop temporary team workers and return this session to solo mode

You hand tasks only to the roles that report to you (the orchestrator's are
the roles with no other lead). A task for a Claude agent may wait for
the user to approve it. Keep tasks short and point to exact files when you can.`

// runTeam is run by an agent of a team, inside Tofu (TOFU_TEAM_KEY).
func runTeam(args []string) error {
	base, id, key := os.Getenv("TOFU_API"), os.Getenv("TOFU_AGENT_ID"), os.Getenv("TOFU_TEAM_KEY")
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help" || args[0] == "help") {
		fmt.Println(teamHelp)
		return nil
	}
	if base == "" || id == "" || key == "" {
		return errOutsideAgent("tofu team", "team_status, team_ask, team_wait, team_msg, team_diff, team_merge")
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
	case args[0] == "ask":
		req, err := parseAskArgs(args[1:], os.Stdin)
		if err != nil {
			return err
		}
		var h session.Handoff
		if err := t.do("POST", "/internal/team/ask", req, &h); err != nil {
			return err
		}
		extra := []string{}
		if h.Worktree != "" {
			if h.Branch != "" {
				extra = append(extra, "branch "+h.Branch)
			} else {
				extra = append(extra, "worktree "+h.Worktree)
			}
		}
		if h.Fresh {
			extra = append(extra, "fresh")
		} else if h.Continue {
			extra = append(extra, "same context")
		}
		suffix := ""
		if len(extra) > 0 {
			suffix = " (" + strings.Join(extra, ", ") + ")"
		}
		fmt.Printf("%s: %s, task for %s%s\n", h.ID, h.State, h.Role, suffix)
		if h.State == session.HandApproval {
			if h.Reason == session.ReasonReviewCap {
				fmt.Println("Review loop cap reached (review_cap): waiting for the user to approve another round or merge. `tofu team wait` follows it.")
			} else {
				fmt.Println("It waits for the user to approve it. `tofu team wait` follows it.")
			}
		} else if h.State == session.HandPaused {
			fmt.Println("Team is paused by the user. `tofu team wait` holds until they resume.")
		}
		return nil
	case args[0] == "wait":
		w, err := parseWaitArgs(args[1:])
		if err != nil {
			return err
		}
		t.timeout = time.Duration(w.secs+30) * time.Second
		if len(w.ids) == 1 && !w.anyDone {
			var res struct {
				Handoff session.Handoff
				Reply   string
			}
			q := url.Values{"id": {w.ids[0]}, "timeout": {strconv.Itoa(w.secs)}}
			if err := t.do("GET", "/internal/team/wait?"+q.Encode(), nil, &res); err != nil {
				return err
			}
			printWait(os.Stdout, res.Handoff, res.Reply, w.full)
			return nil
		}
		var res struct {
			Results []session.WaitResult `json:"results"`
		}
		q := url.Values{"ids": {strings.Join(w.ids, ",")}, "timeout": {strconv.Itoa(w.secs)}}
		if w.anyDone {
			q.Set("any", "1")
		}
		if err := t.do("GET", "/internal/team/wait?"+q.Encode(), nil, &res); err != nil {
			return err
		}
		for i, r := range res.Results {
			if i > 0 {
				fmt.Fprintln(os.Stdout, "\n---")
			}
			printWait(os.Stdout, r.Handoff, r.Reply, w.full)
		}
		return nil
	case args[0] == "clear" && len(args) == 2:
		if err := t.do("POST", "/internal/team/clear", map[string]string{"agent": args[1]}, nil); err != nil {
			return err
		}
		fmt.Printf("Cleared %s's context.\n", args[1])
		return nil
	case args[0] == "cancel" && len(args) == 2:
		var h session.Handoff
		if err := t.do("POST", "/internal/team/cancel", map[string]string{"id": args[1]}, &h); err != nil {
			return err
		}
		fmt.Printf("%s: canceled (%s).\n", h.ID, h.Role)
		return nil
	case args[0] == "diff":
		q := url.Values{}
		fullDiff := false
		var pos []string
		for _, a := range args[1:] {
			if a == "--full" {
				fullDiff = true
			} else if !strings.HasPrefix(a, "-") {
				pos = append(pos, a)
			}
		}
		if len(pos) > 2 {
			return errors.New("usage: tofu team diff [target] [path] [--full]")
		}
		if len(pos) >= 1 {
			q.Set("target", pos[0])
		}
		if len(pos) == 2 {
			q.Set("path", pos[1])
			fullDiff = true
		}
		var res project.DiffResult
		if err := t.do("GET", "/internal/team/diff?"+q.Encode(), nil, &res); err != nil {
			return err
		}
		printDiff(os.Stdout, res, fullDiff)
		return nil
	case args[0] == "merge":
		target, remove, skipChecks, err := parseMergeArgs(args[1:])
		if err != nil {
			return err
		}
		t.timeout = checksTimeout
		var res project.MergeResult
		if err := t.do("POST", "/internal/team/merge", map[string]any{"target": target, "remove": remove, "skip_checks": skipChecks}, &res); err != nil {
			return err
		}
		fmt.Printf("Merged %s into %s.\n", res.Branch, res.Into)
		if res.Summary != "" {
			fmt.Println(res.Summary)
		}
		return nil
	case args[0] == "verify" && len(args) == 2:
		t.timeout = checksTimeout
		var h session.Handoff
		if err := t.do("POST", "/internal/team/verify", map[string]string{"id": args[1]}, &h); err != nil {
			return err
		}
		if h.Verified == session.VerifyFailed {
			return fmt.Errorf("%s: the checks failed\n%s", h.ID, h.VerifyNote)
		}
		fmt.Printf("%s: the checks passed.\n", h.ID)
		return nil
	case args[0] == "note" && len(args) >= 2:
		if args[1] == "rm" && len(args) == 3 {
			if err := t.do("DELETE", "/internal/team/note/"+url.PathEscape(args[2]), nil, nil); err != nil {
				return err
			}
			fmt.Printf("Removed note %s.\n", args[2])
			return nil
		}
		var n struct {
			ID   string `json:"id"`
			By   string `json:"by"`
			Text string `json:"text"`
		}
		if err := t.do("POST", "/internal/team/note", map[string]string{"text": strings.Join(args[1:], " ")}, &n); err != nil {
			return err
		}
		fmt.Printf("%s: pinned by %s\n", n.ID, n.By)
		return nil
	case args[0] == "stop" && len(args) == 2:
		return t.do("POST", "/internal/team/stop", map[string]string{"agent": args[1]}, nil)
	case args[0] == "start":
		bp, reason, timeout, err := parseStartArgs(args[1:])
		if err != nil {
			return err
		}
		var res session.StartTeamResult
		if err := t.do("POST", "/internal/team/start", map[string]any{
			"blueprint": bp, "reason": reason, "timeout": timeout,
		}, &res); err != nil {
			return err
		}
		switch res.State {
		case session.TeamReqApproved:
			fmt.Printf("Temporary team %q activated. You are now the orchestrator.\n", res.Blueprint)
			fmt.Println("Roles:")
			for _, m := range res.Team.Members {
				if m.Role == "orchestrator" {
					continue
				}
				line := fmt.Sprintf("  - %s (%s", m.Role, m.Kind)
				if m.Model != "" {
					line += ", " + m.Model
				}
				if m.Max > 1 {
					line += fmt.Sprintf(", up to %d", m.Max)
				}
				line += ")"
				if m.Note != "" {
					line += " — " + m.Note
				}
				fmt.Println(line)
			}
			fmt.Println("Use `tofu team ask <role> \"<task>\"` and `tofu team wait <id>` to delegate, and `tofu team disband` when finished.")
			return nil
		case session.TeamReqRefused:
			return fmt.Errorf("user declined activating temporary team %q — continue working solo", res.Blueprint)
		default:
			return fmt.Errorf("temporary team activation for %q timed out or was canceled", res.Blueprint)
		}
	case args[0] == "disband" && len(args) == 1:
		if err := t.do("POST", "/internal/team/disband", nil, nil); err != nil {
			return err
		}
		fmt.Println("Temporary team disbanded; session returned to solo mode.")
		return nil
	case args[0] == "msg" && len(args) >= 3:
		var msg struct {
			ID   string `json:"id"`
			From string `json:"from"`
			To   string `json:"to"`
		}
		if err := t.do("POST", "/internal/team/msg", map[string]string{
			"to": args[1], "body": strings.Join(args[2:], " "),
		}, &msg); err != nil {
			return err
		}
		fmt.Printf("%s: sent to %s (async)\n", msg.ID, msg.To)
		return nil
	case args[0] == "inbox":
		all := len(args) > 1 && args[1] == "--all"
		var res struct {
			Role     string `json:"role"`
			Messages []struct {
				ID     string `json:"id"`
				From   string `json:"from"`
				To     string `json:"to"`
				Body   string `json:"body"`
				ReadAt int64  `json:"read_at"`
			} `json:"messages"`
		}
		path := "/internal/team/inbox"
		if all {
			path += "?all=1"
		}
		if err := t.do("GET", path, nil, &res); err != nil {
			return err
		}
		if len(res.Messages) == 0 {
			fmt.Printf("No messages for %s.\n", res.Role)
			return nil
		}
		for _, m := range res.Messages {
			tag := "NEW"
			if m.ReadAt > 0 {
				tag = "read"
			}
			fmt.Printf("[%s · %s] %s -> %s: %s\n", m.ID, tag, m.From, m.To, m.Body)
		}
		return nil
	}
	return errors.New(teamHelp)
}

func parseStartArgs(args []string) (blueprint, reason string, timeout int, err error) {
	var pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--reason" || a == "-r":
			if i+1 >= len(args) {
				return "", "", 0, errors.New("--reason takes a text argument")
			}
			i++
			reason = args[i]
		case strings.HasPrefix(a, "--reason="):
			reason = strings.TrimPrefix(a, "--reason=")
		case a == "--timeout":
			if i+1 >= len(args) {
				return "", "", 0, errors.New("--timeout takes seconds")
			}
			i++
			n, convErr := strconv.Atoi(args[i])
			if convErr != nil || n <= 0 {
				return "", "", 0, errors.New("--timeout must be a positive number of seconds")
			}
			timeout = n
		case strings.HasPrefix(a, "--timeout="):
			n, convErr := strconv.Atoi(strings.TrimPrefix(a, "--timeout="))
			if convErr != nil || n <= 0 {
				return "", "", 0, errors.New("--timeout must be a positive number of seconds")
			}
			timeout = n
		case strings.HasPrefix(a, "-"):
			return "", "", 0, fmt.Errorf("unknown flag %q\n\n%s", a, teamHelp)
		default:
			pos = append(pos, a)
		}
	}
	if len(pos) == 0 {
		return "", "", 0, errors.New("usage: tofu team start <blueprint> [--reason \"...\"] [--timeout SECONDS]")
	}
	return strings.Join(pos, " "), reason, timeout, nil
}

type askPayload struct {
	To       string `json:"to"`
	Text     string `json:"text"`
	Fresh    bool   `json:"fresh,omitempty"`
	Continue bool   `json:"continue,omitempty"`
	Worktree string `json:"worktree,omitempty"`
}

func parseAskArgs(args []string, stdin io.Reader) (askPayload, error) {
	var p askPayload
	var filePath string
	var pos []string
	stopFlags := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !stopFlags && strings.HasPrefix(a, "-") && a != "-" {
			switch {
			case a == "--":
				stopFlags = true
				continue
			case a == "--fresh":
				p.Fresh = true
				continue
			case a == "--continue":
				p.Continue = true
				continue
			case a == "--worktree":
				if i+1 >= len(args) {
					return p, errors.New("--worktree takes a worktree name")
				}
				i++
				p.Worktree = args[i]
				continue
			case strings.HasPrefix(a, "--worktree="):
				p.Worktree = strings.TrimPrefix(a, "--worktree=")
				continue
			case a == "--file" || a == "-f":
				if i+1 >= len(args) {
					return p, errors.New("--file takes a path or - for stdin")
				}
				i++
				filePath = args[i]
				continue
			case strings.HasPrefix(a, "--file="):
				filePath = strings.TrimPrefix(a, "--file=")
				continue
			default:
				// Once we already have the target role, an unknown flag may be
				// part of the task text (e.g. `tofu team ask worker "run -v"`).
				if len(pos) == 0 {
					return p, fmt.Errorf("unknown flag %q\n\n%s", a, teamHelp)
				}
			}
		}
		pos = append(pos, a)
	}
	if len(pos) == 0 {
		return p, errors.New(teamHelp)
	}
	p.To = pos[0]
	rest := strings.TrimSpace(strings.Join(pos[1:], " "))
	if filePath != "" {
		if rest != "" {
			return p, errors.New("pass either --file or inline task text, not both")
		}
		var b []byte
		var err error
		if filePath == "-" {
			b, err = io.ReadAll(io.LimitReader(stdin, 64<<10))
		} else {
			b, err = os.ReadFile(filePath)
		}
		if err != nil {
			return p, fmt.Errorf("read task file: %w", err)
		}
		p.Text = strings.TrimSpace(string(b))
	} else {
		p.Text = rest
	}
	if p.Text == "" {
		return p, errors.New(teamHelp)
	}
	return p, nil
}

type waitArgs struct {
	ids     []string
	anyDone bool
	full    bool
	secs    int
}

func parseWaitArgs(args []string) (waitArgs, error) {
	w := waitArgs{secs: 300}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--any":
			w.anyDone = true
		case a == "--full":
			w.full = true
		case a == "--timeout":
			if i+1 >= len(args) {
				return w, errors.New("--timeout takes seconds")
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n <= 0 {
				return w, errors.New("--timeout takes seconds")
			}
			w.secs = min(n, 540)
		case strings.HasPrefix(a, "--timeout="):
			n, err := strconv.Atoi(strings.TrimPrefix(a, "--timeout="))
			if err != nil || n <= 0 {
				return w, errors.New("--timeout takes seconds")
			}
			w.secs = min(n, 540)
		case strings.HasPrefix(a, "-"):
			return w, fmt.Errorf("unknown flag %q\n\n%s", a, teamHelp)
		default:
			w.ids = append(w.ids, a)
		}
	}
	if len(w.ids) == 0 {
		return w, errors.New(teamHelp)
	}
	return w, nil
}

func parseMergeArgs(args []string) (target string, remove bool, skipChecks bool, err error) {
	for _, a := range args {
		switch {
		case a == "--remove":
			remove = true
		case a == "--skip-checks":
			skipChecks = true
		case strings.HasPrefix(a, "-"):
			return "", false, false, fmt.Errorf("unknown flag %q\n\n%s", a, teamHelp)
		case target == "":
			target = a
		default:
			return "", false, false, errors.New(teamHelp)
		}
	}
	if target == "" {
		return "", false, false, errors.New(teamHelp)
	}
	return target, remove, skipChecks, nil
}

type teamClient struct {
	base, id, key string
	conversation  string // instead of id, from an MCP server agents share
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
	if t.conversation != "" {
		req.Header.Set(api.HeaderConversation, t.conversation)
	}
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
	fmt.Fprintf(w, "You are the %s.\n", v.Me)
	if v.Team.Paused {
		fmt.Fprintln(w, "Status: PAUSED by the user (human intervention in progress; new tasks wait until resumed).")
	}
	fmt.Fprintln(w, "\nRoles")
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
		var tags []string
		if m.Owns != "" {
			tags = append(tags, "owns: "+m.Owns)
		}
		if m.Worktree {
			tags = append(tags, "worktree")
		}
		if m.Fresh {
			tags = append(tags, "fresh")
		}
		if m.StopPct != nil && *m.StopPct > 0 {
			tags = append(tags, fmt.Sprintf("cap %.0f%%", *m.StopPct))
		}
		note := m.Note
		if len(tags) > 0 {
			prefix := "[" + strings.Join(tags, ", ") + "]"
			if note != "" {
				note = prefix + " " + note
			} else {
				note = prefix
			}
		}
		fmt.Fprintf(tw, "  %s\t%s, %s\t%d at most\t%s\t%s\n", m.Role, m.Kind, model, max(m.Max, 1), lead, note)
	}
	tw.Flush()
	fmt.Fprintln(w, "\nAgents")
	tw = tabwriter.NewWriter(w, 2, 4, 2, ' ', 0)
	for _, a := range v.Agents {
		ctxStr := "-"
		if a.Context != nil && a.Context.Size > 0 {
			pct := int(float64(a.Context.Used) * 100 / float64(a.Context.Size))
			ctxStr = fmt.Sprintf("ctx %d%% (%s/%s)", pct, compactCount(a.Context.Used), compactCount(a.Context.Size))
		}
		tokStr := "-"
		if tot := a.Usage.Tokens.Total(); tot > 0 {
			tokStr = compactCount(tot) + " tok"
		}
		wtStr := ""
		if a.Branch != "" {
			wtStr = "branch:" + a.Branch
		} else if a.Worktree != "" {
			wtStr = "wt:" + a.Worktree
		}
		state := a.State
		if a.QuietSince > 0 {
			state += " (quiet for " + formatDur(time.Since(time.Unix(a.QuietSince, 0))) + ", may be stuck)"
		}
		fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\t%s\t%s\t%s\n", a.ID[len(a.ID)-6:], a.Role, a.Kind, state, ctxStr, tokStr, wtStr)
	}
	tw.Flush()
	if len(v.Notes) > 0 {
		fmt.Fprintln(w, "\nShared board (notes)")
		tw = tabwriter.NewWriter(w, 2, 4, 2, ' ', 0)
		for _, n := range v.Notes {
			fmt.Fprintf(tw, "  %s\t[%s]\t%s\n", n.ID, n.By, oneLine(n.Text, 120))
		}
		tw.Flush()
	}
	if len(v.Handoffs) > 0 {
		fmt.Fprintln(w, "\nTasks handed out")
		tw = tabwriter.NewWriter(w, 2, 4, 2, ' ', 0)
		for _, h := range v.Handoffs {
			state := h.State
			if (h.State == session.HandNeeds || h.State == session.HandEnded) && h.Reason != "" {
				state = h.State + "(" + h.Reason + ")"
			}
			meta := handoffMeta(h)
			files := formatFilesInline(h.Files, 3)
			fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\t%s\t%s\n", h.ID, h.Role, state, meta, files, oneLine(h.Text, 60))
		}
		tw.Flush()
	}
}

func printWait(w io.Writer, h session.Handoff, reply string, full bool) {
	switch h.State {
	case session.HandDone:
		meta := handoffMeta(h)
		if meta != "" {
			fmt.Fprintf(w, "%s is done (%s · %s).\n", h.ID, h.Role, meta)
		} else {
			fmt.Fprintf(w, "%s is done (%s).\n", h.ID, h.Role)
		}
		switch h.Verified {
		case session.VerifyFailed:
			fmt.Fprintf(w, "Its checks FAILED (%s):\n%s\n", h.VerifiedBy, h.VerifyNote)
		case "":
			if len(h.Files) > 0 || h.WTCommits > 0 {
				fmt.Fprintln(w, "Nobody has checked this work yet.")
			}
		}
		if len(h.Files) > 0 {
			fmt.Fprintf(w, "Files changed: %s\n", strings.Join(h.Files, ", "))
		}
		if len(h.GateAlerts) > 0 {
			for _, g := range h.GateAlerts {
				fmt.Fprintf(w, "Gate: %s\n", g)
			}
		}
		if h.Worktree != "" && h.WTDirty > 0 {
			fmt.Fprintf(w, "Warning: worktree %s has %d uncommitted file(s) not yet committed on %s.\n", h.Worktree, h.WTDirty, h.Branch)
		}
		if !full && len(reply) > defaultWaitReply {
			reply = clipRunes(reply, defaultWaitReply) +
				fmt.Sprintf("\n\n... (truncated at %d chars; run `tofu team wait %s --full` for the full answer)", defaultWaitReply, h.ID)
		}
		if reply != "" {
			fmt.Fprintf(w, "\nThe %s answered:\n\n%s\n", h.Role, reply)
		}
	case session.HandNeeds:
		switch h.Reason {
		case session.ReasonBudget:
			fmt.Fprintf(w, "%s: the %s is stopped by a limit. Wait for the user to raise it or stop the agent.\n", h.ID, h.Role)
		case session.ReasonAuth:
			fmt.Fprintf(w, "%s: the %s needs the user to sign in. Wait again later.\n", h.ID, h.Role)
		default:
			fmt.Fprintf(w, "%s: the %s is asking the user something (the user sees it in Tofu). Wait again now; don't end your turn for this.\n", h.ID, h.Role)
		}
	case session.HandApproval:
		if h.Reason == session.ReasonReviewCap {
			fmt.Fprintf(w, "%s: review loop cap reached (review_cap) — waiting for the user to approve another round or merge.\n", h.ID)
		} else {
			fmt.Fprintf(w, "%s still waits for the user to approve it. Wait again later.\n", h.ID)
		}
	case session.HandPaused:
		fmt.Fprintf(w, "%s: held while the team is paused by the user. Run tofu team wait %s again once resumed.\n", h.ID, h.ID)
	case session.HandEnded:
		if h.Reason == session.ReasonCrash {
			fmt.Fprintf(w, "%s: the %s's agent failed before finishing.\n", h.ID, h.Role)
			return
		}
		fmt.Fprintf(w, "%s: the %s's agent ended before finishing.\n", h.ID, h.Role)
	case session.HandRefused:
		fmt.Fprintf(w, "%s: the user didn't let this task through.\n", h.ID)
	case session.HandCanceled:
		fmt.Fprintf(w, "%s: this task was canceled.\n", h.ID)
	default:
		fmt.Fprintf(w, "%s: the %s is still working. Run tofu team wait %s again.\n", h.ID, h.Role, h.ID)
	}
}

func printDiff(w io.Writer, res project.DiffResult, full bool) {
	if res.Base == "snapshot" {
		fmt.Fprintf(w, "Snapshot changes (no git) · %d file(s)\n", len(res.Files))
		for _, f := range res.Files {
			fmt.Fprintf(w, "  %-8s  %s\n", f.Status, f.Path)
		}
		return
	}
	if res.Branch != "" {
		fmt.Fprintf(w, "Branch %s (base %s) · %d file(s)\n", res.Branch, res.Base, len(res.Files))
	}
	for _, f := range res.Files {
		fmt.Fprintf(w, "  %s  %s (+%d -%d)\n", f.Status, f.Path, f.Added, f.Deleted)
	}
	if !full && res.Diff != "" {
		fmt.Fprintln(w, "\n(Compact --stat summary to save tokens; pass a file path or `--full` for the unified patch.)")
		return
	}
	if res.Diff != "" {
		fmt.Fprintln(w)
		fmt.Fprintln(w, res.Diff)
	}
	if res.Truncated {
		fmt.Fprintln(w, "\n... (diff truncated; pass a specific file path to inspect it in full)")
	}
}

func handoffMeta(h session.Handoff) string {
	var parts []string
	if h.DoneAt > 0 && h.At > 0 && h.DoneAt >= h.At {
		parts = append(parts, formatDur(time.Duration(h.DoneAt-h.At)*time.Second))
	}
	if h.Tokens > 0 {
		parts = append(parts, compactCount(h.Tokens)+" tok")
	}
	if h.Branch != "" {
		parts = append(parts, "branch "+h.Branch)
	} else if h.Worktree != "" {
		parts = append(parts, "wt "+h.Worktree)
	}
	if h.WTStat != "" {
		parts = append(parts, h.WTStat)
	}
	if h.WTCommits > 0 {
		noun := "commits"
		if h.WTCommits == 1 {
			noun = "commit"
		}
		parts = append(parts, fmt.Sprintf("%d %s", h.WTCommits, noun))
	}
	if h.WTDirty > 0 {
		parts = append(parts, fmt.Sprintf("%d uncommitted!", h.WTDirty))
	}
	switch h.Verified {
	case session.VerifyPassed:
		parts = append(parts, "checks passed")
	case session.VerifyFailed:
		parts = append(parts, "checks FAILED")
	}
	if h.MergedAt > 0 {
		parts = append(parts, "merged")
	}
	return strings.Join(parts, " · ")
}

func formatFilesInline(files []string, limit int) string {
	if len(files) == 0 {
		return "-"
	}
	if len(files) <= limit {
		return "files: " + strings.Join(files, ", ")
	}
	return fmt.Sprintf("files: %s (+%d)", strings.Join(files[:limit], ", "), len(files)-limit)
}

func compactCount(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%.0fk", float64(n)/1_000)
	default:
		return strconv.FormatInt(n, 10)
	}
}

func formatDur(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	m := int(d / time.Minute)
	s := int((d % time.Minute) / time.Second)
	if s == 0 {
		return fmt.Sprintf("%dm", m)
	}
	return fmt.Sprintf("%dm%ds", m, s)
}

func clipRunes(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	for maxBytes > 0 && !utf8.RuneStart(s[maxBytes]) {
		maxBytes--
	}
	return s[:maxBytes]
}
