package main

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"

	"github.com/krilinxito/tofu/daemon/internal/store"
)

const memHelp = `tofu mem: persistent project memory backed by SQLite FTS5 (ADR 0031)

  tofu mem search "<query>"               search saved decisions, specs, contracts and asset notes
  tofu mem list [--topic <topic>]         list recent project memories
  tofu mem add [--topic <t>] "<title>" "<body>"
                                          save a concise decision or contract (~100-300 tokens)
  tofu mem rm <id>                        delete a memory by id

Topics: design, arch, contract, asset, bug, general.
Works inside any live Tofu agent session (uses TOFU_API + TOFU_AGENT_ID + TOFU_TEAM_KEY).`

func runMem(args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Println(memHelp)
		return nil
	}
	base, id, key := os.Getenv("TOFU_API"), os.Getenv("TOFU_AGENT_ID"), os.Getenv("TOFU_TEAM_KEY")
	if base == "" || id == "" || key == "" {
		return errors.New("tofu mem works inside a live coding agent started by Tofu")
	}
	t := teamClient{base: base, id: id, key: key}

	switch args[0] {
	case "search", "find", "q":
		query := strings.TrimSpace(strings.Join(args[1:], " "))
		if query == "" {
			return errors.New("usage: tofu mem search \"<query>\"")
		}
		var res struct {
			Memories []store.Memory `json:"memories"`
		}
		q := url.Values{"q": {query}}
		if err := t.do("GET", "/internal/mem?"+q.Encode(), nil, &res); err != nil {
			return err
		}
		printMemories(res.Memories)
		return nil

	case "list", "ls":
		var topic string
		for i := 1; i < len(args); i++ {
			if args[i] == "--topic" && i+1 < len(args) {
				topic = args[i+1]
				i++
			} else if v, ok := strings.CutPrefix(args[i], "--topic="); ok {
				topic = v
			}
		}
		var res struct {
			Memories []store.Memory `json:"memories"`
		}
		q := url.Values{}
		if topic != "" {
			q.Set("topic", topic)
		}
		path := "/internal/mem"
		if enc := q.Encode(); enc != "" {
			path += "?" + enc
		}
		if err := t.do("GET", path, nil, &res); err != nil {
			return err
		}
		printMemories(res.Memories)
		return nil

	case "add", "save":
		topic := "general"
		var pos []string
		for i := 1; i < len(args); i++ {
			a := args[i]
			if a == "--topic" && i+1 < len(args) {
				topic = args[i+1]
				i++
			} else if v, ok := strings.CutPrefix(a, "--topic="); ok {
				topic = v
			} else {
				pos = append(pos, a)
			}
		}
		if len(pos) < 2 {
			return errors.New("usage: tofu mem add [--topic <topic>] \"<title>\" \"<body>\"")
		}
		title := pos[0]
		body := strings.Join(pos[1:], " ")
		var m store.Memory
		if err := t.do("POST", "/internal/mem", map[string]string{
			"topic": topic, "title": title, "body": body,
		}, &m); err != nil {
			return err
		}
		fmt.Printf("Saved %s [%s]: %s\n", m.ID, m.Topic, m.Title)
		return nil

	case "rm", "del", "delete":
		if len(args) != 2 {
			return errors.New("usage: tofu mem rm <id>")
		}
		if err := t.do("DELETE", "/internal/mem/"+url.PathEscape(args[1]), nil, nil); err != nil {
			return err
		}
		fmt.Printf("Removed memory %s.\n", args[1])
		return nil

	default:
		return fmt.Errorf("unknown mem subcommand %q (try `tofu mem --help`)", args[0])
	}
}

func printMemories(items []store.Memory) {
	if len(items) == 0 {
		fmt.Println("No matching memories.")
		return
	}
	for _, m := range items {
		fmt.Printf("[%s] (%s · by %s) %s\n  %s\n", m.ID, m.Topic, m.Author, m.Title, m.Body)
	}
}
