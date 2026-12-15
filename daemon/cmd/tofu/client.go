package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/session"
	"github.com/krilinxito/tofu/daemon/internal/store"
	"github.com/krilinxito/tofu/daemon/internal/tailnet"
)

type client struct {
	base  string
	token string
	http  *http.Client
}

func connect() (*env, *client, error) {
	e, err := loadEnv()
	if err != nil {
		return nil, nil, err
	}
	t, err := e.auth.Token()
	if err != nil {
		return nil, nil, fmt.Errorf("read token (has the daemon run once?): %w", err)
	}
	return e, &client{base: e.cfg.APIURL() + "/api/v1", token: t, http: &http.Client{Timeout: 30 * time.Second}}, nil
}

func (c *client) do(method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.base+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("daemon not reachable (run `tofu daemon`): %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		var e struct {
			Error struct{ Code, Message string }
		}
		json.NewDecoder(res.Body).Decode(&e)
		if e.Error.Message != "" {
			return errors.New(e.Error.Message)
		}
		return fmt.Errorf("daemon: %s", res.Status)
	}
	if out != nil && res.StatusCode != http.StatusNoContent {
		return json.NewDecoder(res.Body).Decode(out)
	}
	return nil
}

// splitFlags separates "--name value" pairs from positional arguments.
func splitFlags(args []string, names ...string) (pos []string, flags map[string]string, err error) {
	flags = map[string]string{}
	known := map[string]bool{}
	for _, n := range names {
		known[n] = true
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "--") {
			pos = append(pos, a)
			continue
		}
		name := strings.TrimPrefix(a, "--")
		if !known[name] || i+1 >= len(args) {
			return nil, nil, fmt.Errorf("unknown or incomplete flag %s", a)
		}
		flags[name] = args[i+1]
		i++
	}
	return pos, flags, nil
}

func short(id string) string { return session.Short(id) }

func runNew(args []string) error {
	pos, flags, err := splitFlags(args, "title")
	if err != nil || len(pos) < 1 || len(pos) > 2 {
		return errors.New("usage: tofu new <project> [agent] [--title T]")
	}
	_, c, err := connect()
	if err != nil {
		return err
	}
	body := map[string]string{"project": pos[0], "title": flags["title"]}
	if len(pos) == 2 {
		body["agent"] = pos[1]
	}
	var res struct {
		Session session.View `json:"session"`
		Warning string       `json:"warning"`
	}
	if err := c.do("POST", "/sessions", body, &res); err != nil {
		return err
	}
	fmt.Printf("session %s in %s\n", short(res.Session.ID), res.Session.ProjectID)
	for _, a := range res.Session.Agents {
		fmt.Printf("  %s %s  →  tofu attach %s\n", a.Kind, short(a.ID), short(a.ID))
	}
	if res.Warning != "" {
		return errors.New(res.Warning)
	}
	return nil
}

func runAdd(args []string) error {
	pos, flags, err := splitFlags(args, "task", "worktree", "warn", "stop")
	if err != nil || len(pos) != 2 {
		return errors.New("usage: tofu add <session> <agent> [--task T] [--worktree NAME] [--warn PCT] [--stop PCT]")
	}
	o := session.AddOpts{Kind: pos[1], Task: flags["task"], Worktree: flags["worktree"]}
	for name, dst := range map[string]**float64{"warn": &o.WarnPct, "stop": &o.StopPct} {
		if v, ok := flags[name]; ok {
			f, err := strconv.ParseFloat(strings.TrimSuffix(v, "%"), 64)
			if err != nil {
				return fmt.Errorf("--%s takes a percentage, like 20", name)
			}
			*dst = &f
		}
	}
	_, c, err := connect()
	if err != nil {
		return err
	}
	var a store.Agent
	if err := c.do("POST", "/sessions/"+url.PathEscape(pos[0])+"/agents", o, &a); err != nil {
		return err
	}
	fmt.Printf("added %s %s  →  tofu attach %s\n", a.Kind, short(a.ID), short(a.ID))
	return nil
}

type listing struct {
	Sessions  []session.View      `json:"sessions"`
	Untracked []session.Untracked `json:"untracked"`
}

func runLs(args []string) error {
	q := ""
	if len(args) == 1 && args[0] == "-a" {
		q = "?all=1"
	} else if len(args) > 0 {
		return errors.New("usage: tofu ls [-a]")
	}
	_, c, err := connect()
	if err != nil {
		return err
	}
	var res listing
	if err := c.do("GET", "/sessions"+q, nil, &res); err != nil {
		return err
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "SESSION\tPROJECT\tSTATE\tSTARTED\tTITLE")
	for _, v := range res.Sessions {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", short(v.ID), v.ProjectID, v.State,
			time.Unix(v.CreatedAt, 0).Format("2006-01-02 15:04"), v.Title)
		for _, a := range v.Agents {
			fmt.Fprintf(w, "  └ %s\t%s\t%s\t\t%s\n", short(a.ID), a.Kind, a.State, a.MuxSession)
		}
	}
	w.Flush()
	for _, u := range res.Untracked {
		fmt.Printf("untracked: %s (%s)\n", u.MuxSession, u.Command)
	}
	return nil
}

func runAttach(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: tofu attach <agent>")
	}
	e, c, err := connect()
	if err != nil {
		return err
	}
	var res listing
	if err := c.do("GET", "/sessions", nil, &res); err != nil {
		return err
	}
	ref := strings.ToLower(args[0])
	var target *store.Agent
	for _, v := range res.Sessions {
		for i, a := range v.Agents {
			if a.EndedAt == 0 && (strings.ToLower(a.ID) == ref || short(a.ID) == ref) {
				target = &v.Agents[i]
			}
		}
	}
	if target == nil {
		return fmt.Errorf("no live agent %s (see `tofu ls`)", args[0])
	}
	mx, err := e.backend()
	if err != nil {
		return err
	}
	argv := mx.AttachCommand(target.MuxSession)
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.Env = append(os.Environ(), "MSYS_NO_PATHCONV=1")
	return cmd.Run()
}

func runEnd(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: tofu end <session>")
	}
	_, c, err := connect()
	if err != nil {
		return err
	}
	var v session.View
	if err := c.do("POST", "/sessions/"+url.PathEscape(args[0])+"/end", nil, &v); err != nil {
		return err
	}
	fmt.Printf("ended session %s (%d agents)\n", short(v.ID), len(v.Agents))
	return nil
}

func runRm(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: tofu rm <session>")
	}
	_, c, err := connect()
	if err != nil {
		return err
	}
	if err := c.do("DELETE", "/sessions/"+url.PathEscape(args[0]), nil, nil); err != nil {
		return err
	}
	fmt.Println("deleted from history")
	return nil
}

func runProject(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: tofu project ls | add <path> [--slug S] | rm <slug>")
	}
	_, c, err := connect()
	if err != nil {
		return err
	}
	switch args[0] {
	case "ls":
		var res struct{ Projects []store.Project }
		if err := c.do("GET", "/projects", nil, &res); err != nil {
			return err
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "PROJECT\tVERSIONED\tSOURCE\tROOT\tREMOTE")
		for _, p := range res.Projects {
			vcs := "no"
			if p.VCS != "" {
				vcs = p.VCS
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", p.ID, vcs, p.Source, p.Root, p.Remote)
		}
		return w.Flush()
	case "add":
		pos, flags, err := splitFlags(args[1:], "slug")
		if err != nil || len(pos) != 1 {
			return errors.New("usage: tofu project add <path> [--slug S]")
		}
		var p store.Project
		if err := c.do("POST", "/projects", map[string]string{"root": pos[0], "slug": flags["slug"]}, &p); err != nil {
			return err
		}
		vcs := "unversioned"
		if p.VCS != "" {
			vcs = p.VCS + " " + p.Remote
		}
		fmt.Printf("project %s → %s (%s)\n", p.ID, p.Root, strings.TrimSpace(vcs))
		return nil
	case "rm":
		if len(args) != 2 {
			return errors.New("usage: tofu project rm <slug>")
		}
		if err := c.do("DELETE", "/projects/"+url.PathEscape(args[1]), nil, nil); err != nil {
			return err
		}
		fmt.Println("project unregistered (files untouched)")
		return nil
	}
	return fmt.Errorf("unknown project command %q", args[0])
}

// runPair prints a link that pairs a browser, phone or computer with this
// daemon (§12 S4, ADR 0019). It carries a one-time code that works for five
// minutes, in the URL fragment, which is never sent to a server.
func runPair(args []string) error {
	if len(args) > 0 {
		return errors.New("usage: tofu pair")
	}
	e, c, err := connect()
	if err != nil {
		return err
	}
	var code struct{ Code string }
	if err := c.do("POST", "/pair/codes", nil, &code); err != nil {
		return err
	}
	frag := "#code=" + code.Code + "&name=" + url.QueryEscape(e.cfg.Device.Name)
	self, ok := tailnet.Status(context.Background())
	fmt.Println("Open on this computer:")
	fmt.Println("  " + e.cfg.APIURL() + "/" + frag)
	if ok {
		fmt.Println("Open on your phone or another device (needs `tailscale serve --bg " + port(e.cfg.Listen) + "` once):")
		fmt.Println("  " + self.URL() + "/" + frag)
	} else {
		fmt.Println("Tailscale isn't running, so there's no remote link yet.")
	}
	fmt.Fprintln(os.Stderr, "The link works once, for 5 minutes. Show it only to your own devices.")
	return nil
}

// runDevices lists the paired devices, or revokes one: its token, open
// connections, file links and notifications end (ADR 0019).
func runDevices(args []string) error {
	_, c, err := connect()
	if err != nil {
		return err
	}
	switch {
	case len(args) == 0:
		var out struct {
			Devices []struct {
				ID, Name string
				Created  int64 `json:"created"`
				LastUsed int64 `json:"last_used"`
			}
		}
		if err := c.do("GET", "/devices", nil, &out); err != nil {
			return err
		}
		if len(out.Devices) == 0 {
			fmt.Println("No paired devices. Pair one with: tofu pair")
			return nil
		}
		for _, d := range out.Devices {
			fmt.Printf("%s  %-24s  paired %s  last used %s\n", d.ID, d.Name, day(d.Created), day(d.LastUsed))
		}
		return nil
	case len(args) == 2 && args[0] == "revoke":
		if err := c.do("DELETE", "/devices/"+url.PathEscape(args[1]), nil, nil); err != nil {
			return err
		}
		fmt.Println("revoked")
		return nil
	}
	return errors.New("usage: tofu devices [revoke <id>]")
}

func day(unix int64) string {
	if unix == 0 {
		return "never"
	}
	return time.Unix(unix, 0).Format("2006-01-02 15:04")
}

func port(listen string) string {
	if i := strings.LastIndex(listen, ":"); i >= 0 {
		return listen[i+1:]
	}
	return listen
}

func runToken(args []string) error {
	e, err := loadEnv()
	if err != nil {
		return err
	}
	var t string
	switch {
	case len(args) == 0:
		t, err = e.auth.Ensure()
	case len(args) == 1 && args[0] == "rotate":
		t, err = e.auth.Rotate()
	default:
		return errors.New("usage: tofu token [rotate]")
	}
	if err != nil {
		return err
	}
	fmt.Println(t)
	fmt.Fprintf(os.Stderr, "this token works only on this computer; pair other devices with: tofu pair\n")
	return nil
}
