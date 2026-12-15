package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/krilinxito/tofu/daemon/internal/repo"
	"github.com/krilinxito/tofu/daemon/internal/session"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

// tofu init, tofu layout and tofu restore (DESIGN §10.3, §19).

func runInit(args []string) error {
	if len(args) > 1 {
		return errors.New("usage: tofu init [path]")
	}
	dir := "."
	if len(args) == 1 {
		dir = args[0]
	}
	root, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	done, err := repo.Init(context.Background(), root, filepath.Base(root))
	for _, p := range done {
		fmt.Println("created", p)
	}
	if err != nil {
		return err
	}
	if len(done) == 0 {
		fmt.Println("already set up")
	}
	if p, err := register(root); err != nil {
		fmt.Println("not registered with the daemon:", err)
	} else {
		fmt.Printf("project %s → %s\n", p.ID, p.Root)
	}
	fmt.Println("commit .tofu and .gitattributes so other devices get the board")
	return nil
}

// register adds the folder as a project, or finds it if it is one.
func register(root string) (store.Project, error) {
	_, c, err := connect()
	if err != nil {
		return store.Project{}, err
	}
	var res struct{ Projects []store.Project }
	if err := c.do("GET", "/projects", nil, &res); err != nil {
		return store.Project{}, err
	}
	for _, p := range res.Projects {
		if strings.EqualFold(filepath.Clean(p.Root), filepath.Clean(root)) {
			return p, nil
		}
	}
	var p store.Project
	err = c.do("POST", "/projects", map[string]string{"root": root}, &p)
	return p, err
}

// runLayout saves a project's live sessions to .tofu/layout.json, so
// `tofu restore` can open them again on another device.
func runLayout(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: tofu layout <project>")
	}
	_, c, err := connect()
	if err != nil {
		return err
	}
	var p store.Project
	var all struct{ Projects []store.Project }
	if err := c.do("GET", "/projects", nil, &all); err != nil {
		return err
	}
	for _, x := range all.Projects {
		if x.ID == args[0] {
			p = x
		}
	}
	if p.ID == "" {
		return fmt.Errorf("no project %q (see tofu project ls)", args[0])
	}
	var res struct{ Sessions []session.View }
	if err := c.do("GET", "/sessions?project="+url.QueryEscape(p.ID), nil, &res); err != nil {
		return err
	}
	l := layoutOf(res.Sessions)
	if err := repo.WriteLayout(p.Root, l); err != nil {
		return err
	}
	fmt.Printf("saved %d sessions to %s\n", len(l.Sessions), filepath.Join(p.Root, ".tofu", "layout.json"))
	printLayout(os.Stdout, l)
	return nil
}

// layoutOf keeps what opens a session again: its title and its agents'
// kinds and worktrees. Never tasks or conversations.
func layoutOf(vs []session.View) repo.Layout {
	l := repo.Layout{Sessions: []repo.LayoutSession{}}
	for _, v := range vs {
		s := repo.LayoutSession{Title: v.Title}
		for _, a := range v.Agents {
			if a.EndedAt == 0 {
				s.Agents = append(s.Agents, repo.LayoutAgent{Kind: a.Kind, Worktree: a.Worktree})
			}
		}
		if len(s.Agents) > 0 {
			l.Sessions = append(l.Sessions, s)
		}
	}
	return l
}

func printLayout(w io.Writer, l repo.Layout) {
	for _, s := range l.Sessions {
		var as []string
		for _, a := range s.Agents {
			if a.Worktree != "" {
				as = append(as, a.Kind+" in worktree "+a.Worktree)
			} else {
				as = append(as, a.Kind)
			}
		}
		fmt.Fprintf(w, "  %s: %s\n", either(s.Title, "untitled"), strings.Join(as, ", "))
	}
}

func runRestore(args []string) error {
	start := false
	var rest []string
	for _, a := range args {
		if a == "--start" {
			start = true
		} else {
			rest = append(rest, a)
		}
	}
	pos, flags, err := splitFlags(rest, "into")
	if err != nil || len(pos) != 1 {
		return errors.New("usage: tofu restore <repository address | folder> [--into DIR] [--start]")
	}
	into := flags["into"]
	if into == "" {
		into = "."
	}
	ctx := context.Background()

	root, cloned, err := repo.Fetch(ctx, pos[0], into)
	if err != nil {
		return err
	}
	how := "updated"
	if cloned {
		how = "cloned"
	}
	fmt.Printf("project folder: %s (%s)\n", root, how)

	settings, err := repo.ReadSettings(root)
	if err != nil {
		fmt.Println("warning:", err)
	}
	var agents []string
	for _, k := range []string{"claude", "agy"} {
		if _, err := exec.LookPath(k); err == nil {
			agents = append(agents, k)
		}
	}
	fmt.Printf("agents here: %s\n", either(strings.Join(agents, ", "), "none (install Claude Code or Antigravity CLI)"))

	fmt.Println("integrations:")
	if err := runIntegrate(nil); err != nil {
		fmt.Println("  not installed:", err)
	}

	p, err := register(root)
	if err != nil {
		fmt.Printf("not registered: %v\nstart Tofu (tofu start), then run tofu project add %q\n", err, root)
		return nil
	}
	fmt.Printf("project %s registered\n", p.ID)

	_, c, err := connect()
	if err != nil {
		return err
	}
	if len(settings.Requires) > 0 {
		var d struct{ Tags []string }
		if err := c.do("GET", "/device", nil, &d); err == nil {
			if miss := settings.Missing(d.Tags); len(miss) > 0 {
				fmt.Printf("this project needs %s, which this device isn't tagged with ([device] tags in config.toml)\n", strings.Join(miss, ", "))
			}
		}
	}

	l, err := repo.ReadLayout(root)
	if err != nil {
		fmt.Println("warning:", err)
	}
	if len(l.Sessions) == 0 {
		return nil
	}
	if !start {
		fmt.Printf("its layout has %d sessions; run again with --start to open them:\n", len(l.Sessions))
		printLayout(os.Stdout, l)
		return nil
	}
	return openLayout(c, p.ID, l)
}

func openLayout(c *client, project string, l repo.Layout) error {
	for _, s := range l.Sessions {
		var res struct{ Session session.View }
		if err := c.do("POST", "/sessions", session.CreateOpts{Project: project, Title: s.Title}, &res); err != nil {
			return err
		}
		for _, a := range s.Agents {
			if err := c.do("POST", "/sessions/"+res.Session.ID+"/agents", session.AddOpts{Kind: a.Kind, Worktree: a.Worktree}, nil); err != nil {
				fmt.Printf("  %s: %s not started: %v\n", either(s.Title, "untitled"), a.Kind, err)
			}
		}
		fmt.Printf("  opened %s (%s)\n", either(s.Title, "untitled"), short(res.Session.ID))
	}
	return nil
}
