package main

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/board"
)

const tasksHelp = `tofu tasks: executable Task Graph over .tofu/cards with Verification Gates (ADR 0031)

  tofu tasks ready [--role <r>]           list todo tasks whose dependencies are all done
  tofu tasks list                         list all tasks on the project board
  tofu tasks add "<title>" [--role <r>] [--depends <id1,id2>] [--verify "<cmd>"] [--body "<spec>"]
                                          create a task card in .tofu/cards/
  tofu tasks claim <id>                   atomically lock a ready task (todo -> doing)
  tofu tasks done <id> [--note "..."] [--no-changes]
                                          run Verification Gate (if set) and mark task done;
                                          --no-changes: the task needed no file changes
  tofu tasks block <id> "<reason>"        mark task blocked so workers move on instead of looping`

// errOutsideAgent: agents that run over ACP share one process, so their shell
// doesn't say which agent it is; their `tofu` MCP tools do (ADR 0047).
func errOutsideAgent(cmd, tools string) error {
	return fmt.Errorf("%s works inside a live coding agent started by Tofu. If you are one, call the tofu MCP tools instead (%s); don't edit .tofu/ files by hand", cmd, tools)
}

func runTasks(args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Println(tasksHelp)
		return nil
	}
	base, id, key := os.Getenv("TOFU_API"), os.Getenv("TOFU_AGENT_ID"), os.Getenv("TOFU_TEAM_KEY")
	if base == "" || id == "" || key == "" {
		return errOutsideAgent("tofu tasks", "task_ready, task_claim, task_done")
	}
	t := teamClient{base: base, id: id, key: key}

	switch args[0] {
	case "ready", "list", "ls":
		q := url.Values{}
		if args[0] == "ready" {
			q.Set("ready", "1")
		}
		for i := 1; i < len(args); i++ {
			if args[i] == "--role" && i+1 < len(args) {
				q.Set("role", args[i+1])
				i++
			} else if v, ok := strings.CutPrefix(args[i], "--role="); ok {
				q.Set("role", v)
			}
		}
		var res struct {
			Tasks []board.Card `json:"tasks"`
		}
		path := "/internal/tasks"
		if enc := q.Encode(); enc != "" {
			path += "?" + enc
		}
		if err := t.do("GET", path, nil, &res); err != nil {
			return err
		}
		if len(res.Tasks) == 0 {
			fmt.Println("No tasks.")
			return nil
		}
		for _, c := range res.Tasks {
			meta := []string{c.Status}
			if c.Role != "" {
				meta = append(meta, "role:"+c.Role)
			}
			if c.Owner != "" {
				meta = append(meta, "owner:"+c.Owner)
			}
			if len(c.DependsOn) > 0 {
				meta = append(meta, "deps:"+strings.Join(c.DependsOn, ","))
			}
			if c.VerifyCmd != "" {
				meta = append(meta, "verify:"+c.VerifyCmd)
			}
			fmt.Printf("[%s] (%s) %s\n", c.ID, strings.Join(meta, " · "), c.Title)
			if c.BlockedReason != "" {
				fmt.Printf("  blocked: %s\n", c.BlockedReason)
			}
		}
		return nil

	case "add":
		var title, role, verifyCmd, body string
		var deps []string
		for i := 1; i < len(args); i++ {
			a := args[i]
			switch {
			case a == "--role" && i+1 < len(args):
				role = args[i+1]
				i++
			case strings.HasPrefix(a, "--role="):
				role = strings.TrimPrefix(a, "--role=")
			case (a == "--depends" || a == "--deps") && i+1 < len(args):
				for _, d := range strings.Split(args[i+1], ",") {
					if d = strings.TrimSpace(d); d != "" {
						deps = append(deps, d)
					}
				}
				i++
			case strings.HasPrefix(a, "--depends="):
				for _, d := range strings.Split(strings.TrimPrefix(a, "--depends="), ",") {
					if d = strings.TrimSpace(d); d != "" {
						deps = append(deps, d)
					}
				}
			case a == "--verify" && i+1 < len(args):
				verifyCmd = args[i+1]
				i++
			case strings.HasPrefix(a, "--verify="):
				verifyCmd = strings.TrimPrefix(a, "--verify=")
			case a == "--body" && i+1 < len(args):
				body = args[i+1]
				i++
			case strings.HasPrefix(a, "--body="):
				body = strings.TrimPrefix(a, "--body=")
			default:
				if title == "" {
					title = a
				} else {
					title += " " + a
				}
			}
		}
		if title == "" {
			return errors.New("usage: tofu tasks add \"<title>\" [--role <r>] [--depends id1,id2] [--verify \"<cmd>\"]")
		}
		var c board.Card
		if err := t.do("POST", "/internal/tasks", map[string]any{
			"title": title, "role": role, "depends_on": deps, "verify_cmd": verifyCmd, "body": body,
		}, &c); err != nil {
			return err
		}
		fmt.Printf("Created task %s: %s\n", c.ID, c.Title)
		return nil

	case "claim":
		if len(args) != 2 {
			return errors.New("usage: tofu tasks claim <id>")
		}
		var c board.Card
		if err := t.do("POST", "/internal/tasks/"+url.PathEscape(args[1])+"/claim", nil, &c); err != nil {
			return err
		}
		fmt.Printf("Claimed %s: %s\n", c.ID, c.Title)
		if c.Body != "" {
			fmt.Println(c.Body)
		}
		if c.VerifyCmd != "" {
			fmt.Printf("Verify command: %s\n", c.VerifyCmd)
		}
		return nil

	case "done":
		if len(args) < 2 {
			return errors.New("usage: tofu tasks done <id> [--note \"...\"] [--no-changes]")
		}
		taskID := args[1]
		note, noChanges := "", false
		for i := 2; i < len(args); i++ {
			if args[i] == "--no-changes" {
				noChanges = true
			} else if args[i] == "--note" && i+1 < len(args) {
				note = args[i+1]
				i++
			} else if v, ok := strings.CutPrefix(args[i], "--note="); ok {
				note = v
			}
		}
		t.timeout = 4 * time.Minute // verify command may run tests/build
		var res board.VerifyResult
		if err := t.do("POST", "/internal/tasks/"+url.PathEscape(taskID)+"/done", map[string]any{"note": note, "no_changes": noChanges}, &res); err != nil {
			return err
		}
		if res.Passed {
			if res.Command != "" {
				fmt.Printf("PASS (%s) — Task %s marked done.\n", res.Command, res.Card.ID)
			} else {
				fmt.Printf("Task %s marked done.\n", res.Card.ID)
			}
			if res.Gate != nil {
				if sum := res.Gate.Summary(); sum != "" {
					fmt.Printf("Diff: %s\n", sum)
				}
				for _, w := range res.Gate.Warnings {
					fmt.Printf("Anti-slop warning: %s\n", w)
				}
			}
			return nil
		}
		fmt.Printf("VERIFY FAILED (%s) — attempt %d/%d.\n", res.Command, res.Attempts, res.MaxAttempts)
		if res.Tail != "" {
			fmt.Println("--- output tail ---")
			fmt.Println(res.Tail)
		}
		if res.Gate != nil {
			for _, w := range res.Gate.Warnings {
				fmt.Printf("Anti-slop warning: %s\n", w)
			}
		}
		if res.Attempts >= res.MaxAttempts {
			fmt.Printf("Max attempts reached (%d/%d). Run `tofu tasks block %s \"<reason>\"` and move on.\n", res.Attempts, res.MaxAttempts, res.Card.ID)
		}
		return errors.New("verification gate failed")

	case "block":
		if len(args) < 3 {
			return errors.New("usage: tofu tasks block <id> \"<reason>\"")
		}
		var c board.Card
		if err := t.do("POST", "/internal/tasks/"+url.PathEscape(args[1])+"/block", map[string]string{
			"reason": strings.Join(args[2:], " "),
		}, &c); err != nil {
			return err
		}
		fmt.Printf("Blocked task %s: %s\n", c.ID, c.BlockedReason)
		return nil

	default:
		return fmt.Errorf("unknown tasks subcommand %q (try `tofu tasks --help`)", args[0])
	}
}
