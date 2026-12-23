package main

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"

	"github.com/krilinxito/tofu/daemon/internal/store"
)

const memHelp = `tofu mem: persistent project memory backed by SQLite FTS5 (Engram-style upsert + compact index)

  tofu mem search "<query>" [--topic <t>] [--full]
                                          search memories (compact index by default to save tokens)
  tofu mem get <id|key>                   fetch full body of a single memory
  tofu mem list [--topic <t>] [--full]    list recent project memories
  tofu mem add [--topic <t>] [--key <slug>] "<title>" "<body>"
                                          save or update (upsert when --key matches) a crisp decision
  tofu mem rm <id|key>                    delete a memory by id or key

Topics: design, arch, contract, asset, bug, general.
Tip: pass --key auth/jwt when updating evolving specs so old revisions never duplicate.`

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
		var topic string
		full := false
		var parts []string
		for i := 1; i < len(args); i++ {
			a := args[i]
			switch {
			case a == "--full":
				full = true
			case a == "--topic" && i+1 < len(args):
				topic = args[i+1]
				i++
			case strings.HasPrefix(a, "--topic="):
				topic = strings.TrimPrefix(a, "--topic=")
			default:
				parts = append(parts, a)
			}
		}
		query := strings.TrimSpace(strings.Join(parts, " "))
		if query == "" {
			return errors.New("usage: tofu mem search \"<query>\" [--topic <t>] [--full]")
		}
		var res struct {
			Memories []store.Memory `json:"memories"`
		}
		q := url.Values{"q": {query}}
		if topic != "" {
			q.Set("topic", topic)
		}
		if err := t.do("GET", "/internal/mem?"+q.Encode(), nil, &res); err != nil {
			return err
		}
		printMemories(res.Memories, full)
		return nil

	case "get", "show":
		if len(args) != 2 {
			return errors.New("usage: tofu mem get <id|key>")
		}
		var m store.Memory
		if err := t.do("GET", "/internal/mem/"+url.PathEscape(args[1]), nil, &m); err != nil {
			return err
		}
		printMemoryFull(m)
		return nil

	case "list", "ls":
		var topic string
		full := false
		for i := 1; i < len(args); i++ {
			a := args[i]
			switch {
			case a == "--full":
				full = true
			case a == "--topic" && i+1 < len(args):
				topic = args[i+1]
				i++
			case strings.HasPrefix(a, "--topic="):
				topic = strings.TrimPrefix(a, "--topic=")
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
		printMemories(res.Memories, full)
		return nil

	case "add", "save", "upsert":
		topic := "general"
		topicKey := ""
		var pos []string
		for i := 1; i < len(args); i++ {
			a := args[i]
			switch {
			case a == "--topic" && i+1 < len(args):
				topic = args[i+1]
				i++
			case strings.HasPrefix(a, "--topic="):
				topic = strings.TrimPrefix(a, "--topic=")
			case (a == "--key" || a == "-k") && i+1 < len(args):
				topicKey = args[i+1]
				i++
			case strings.HasPrefix(a, "--key="):
				topicKey = strings.TrimPrefix(a, "--key=")
			default:
				pos = append(pos, a)
			}
		}
		if len(pos) < 2 {
			return errors.New("usage: tofu mem add [--topic <topic>] [--key <slug>] \"<title>\" \"<body>\"")
		}
		title := pos[0]
		body := strings.Join(pos[1:], " ")
		var m store.Memory
		if err := t.do("POST", "/internal/mem", map[string]string{
			"topic": topic, "key": topicKey, "title": title, "body": body,
		}, &m); err != nil {
			return err
		}
		fmt.Printf("Saved %s (%s): %s\n", m.ID, formatMemMeta(m), m.Title)
		return nil

	case "rm", "del", "delete":
		if len(args) != 2 {
			return errors.New("usage: tofu mem rm <id|key>")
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

func formatMemMeta(m store.Memory) string {
	parts := []string{m.Topic}
	if m.Key != "" {
		parts = append(parts, "key="+m.Key)
	}
	if m.Revisions > 1 {
		parts = append(parts, fmt.Sprintf("r%d", m.Revisions))
	}
	if m.Author != "" {
		parts = append(parts, m.Author)
	}
	return strings.Join(parts, " · ")
}

func printMemoryFull(m store.Memory) {
	fmt.Printf("[%s] (%s) %s\n%s\n", m.ID, formatMemMeta(m), m.Title, m.Body)
}

func printMemories(items []store.Memory, full bool) {
	if len(items) == 0 {
		fmt.Println("No matching memories.")
		return
	}
	for _, m := range items {
		if full {
			fmt.Printf("[%s] (%s) %s\n  %s\n", m.ID, formatMemMeta(m), m.Title, m.Body)
		} else {
			fmt.Printf("[%s] (%s) %s\n", m.ID, formatMemMeta(m), m.Title)
		}
	}
	if !full {
		fmt.Println("Tip: run `tofu mem get <id|key>` for full details (or `--full`).")
	}
}
