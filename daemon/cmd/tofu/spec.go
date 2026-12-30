package main

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"

	"github.com/krilinxito/tofu/daemon/internal/board"
)

const specHelp = `tofu spec: lightweight Spec-Driven contracts stored in .tofu/specs/ (ADR 0033)

  tofu spec list                          list project specs (compact index)
  tofu spec get <slug>                    read a spec contract in full
  tofu spec write <slug> [--title "..."] [--status draft|approved|done] [--file <path|->] ["<markdown>"]
                                          create or update .tofu/specs/<slug>.md
                                          (--status alone keeps the text)

Keep specs crisp with 4 sections: Goal, Out of Scope, Contracts & Files, Verification Criteria.`

func runSpec(args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Println(specHelp)
		return nil
	}
	base, id, key := os.Getenv("TOFU_API"), os.Getenv("TOFU_AGENT_ID"), os.Getenv("TOFU_TEAM_KEY")
	if base == "" || id == "" || key == "" {
		return errOutsideAgent("tofu spec", "spec_read, spec_write")
	}
	t := teamClient{base: base, id: id, key: key}

	switch args[0] {
	case "list", "ls":
		var res struct {
			Specs []board.Spec `json:"specs"`
		}
		if err := t.do("GET", "/internal/specs", nil, &res); err != nil {
			return err
		}
		if len(res.Specs) == 0 {
			fmt.Println("No specs in .tofu/specs/.")
			return nil
		}
		for _, s := range res.Specs {
			fmt.Printf("[%s] (%s) %s\n", s.Slug, s.Status, s.Title)
		}
		fmt.Println("Tip: run `tofu spec get <slug>` to read a spec contract.")
		return nil

	case "get", "show":
		if len(args) != 2 {
			return errors.New("usage: tofu spec get <slug>")
		}
		var s board.Spec
		if err := t.do("GET", "/internal/specs/"+url.PathEscape(args[1]), nil, &s); err != nil {
			return err
		}
		fmt.Printf("# %s [%s] (%s)\n\n%s\n", s.Title, s.Slug, s.Status, s.Body)
		return nil

	case "write", "save", "set":
		if len(args) < 2 {
			return errors.New("usage: tofu spec write <slug> [--title \"...\"] [--status draft|approved|done] [--file <path|->] [\"<markdown>\"]")
		}
		slug := args[1]
		var title, status, filePath string
		var pos []string
		for i := 2; i < len(args); i++ {
			a := args[i]
			switch {
			case a == "--title" && i+1 < len(args):
				title = args[i+1]
				i++
			case strings.HasPrefix(a, "--title="):
				title = strings.TrimPrefix(a, "--title=")
			case a == "--status" && i+1 < len(args):
				status = args[i+1]
				i++
			case strings.HasPrefix(a, "--status="):
				status = strings.TrimPrefix(a, "--status=")
			case a == "--file" && i+1 < len(args):
				filePath = args[i+1]
				i++
			case strings.HasPrefix(a, "--file="):
				filePath = strings.TrimPrefix(a, "--file=")
			default:
				pos = append(pos, a)
			}
		}
		body := strings.TrimSpace(strings.Join(pos, " "))
		if filePath != "" {
			var raw []byte
			var err error
			if filePath == "-" {
				raw, err = io.ReadAll(io.LimitReader(os.Stdin, 32<<10))
			} else {
				raw, err = os.ReadFile(filePath)
			}
			if err != nil {
				return fmt.Errorf("read spec file: %w", err)
			}
			body = strings.TrimSpace(string(raw))
		}
		if body == "" && (filePath != "" || title == "" && status == "") {
			return errors.New("spec body is empty (pass inline markdown or --file <path|->)")
		}
		var saved board.Spec
		if err := t.do("PUT", "/internal/specs/"+url.PathEscape(slug), map[string]string{
			"title": title, "status": status, "body": body,
		}, &saved); err != nil {
			return err
		}
		fmt.Printf("Saved spec .tofu/specs/%s.md (%s): %s\n", saved.Slug, saved.Status, saved.Title)
		return nil

	default:
		return fmt.Errorf("unknown spec subcommand %q (try `tofu spec --help`)", args[0])
	}
}
