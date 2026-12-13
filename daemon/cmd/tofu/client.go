package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/store"
)

type client struct {
	base  string
	token string
	http  *http.Client
}

func newClient(e *env) (*client, error) {
	t, err := e.auth.Token()
	if err != nil {
		return nil, fmt.Errorf("read token (has the daemon run once?): %w", err)
	}
	return &client{base: e.cfg.APIURL() + "/api/v1", token: t, http: &http.Client{Timeout: 30 * time.Second}}, nil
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
	if out != nil {
		return json.NewDecoder(res.Body).Decode(out)
	}
	return nil
}

func runNew(args []string) error {
	if len(args) < 2 || len(args) > 3 {
		return errors.New("usage: tofu new <project> <agent> [title]")
	}
	e, err := loadEnv()
	if err != nil {
		return err
	}
	c, err := newClient(e)
	if err != nil {
		return err
	}
	body := map[string]string{"project": args[0], "agent": args[1]}
	if len(args) == 3 {
		body["title"] = args[2]
	}
	var x store.Session
	if err := c.do("POST", "/sessions", body, &x); err != nil {
		return err
	}
	fmt.Printf("started %s in %s  (id %s)\nattach: tofu attach %s\n", x.Agent, x.MuxSession, x.ID, strings.ToLower(x.ID[len(x.ID)-6:]))
	return nil
}

func runLs(args []string) error {
	q := ""
	if len(args) == 1 && args[0] == "-a" {
		q = "?all=1"
	} else if len(args) > 0 {
		return errors.New("usage: tofu ls [-a]")
	}
	e, err := loadEnv()
	if err != nil {
		return err
	}
	c, err := newClient(e)
	if err != nil {
		return err
	}
	var res struct {
		Sessions  []store.Session `json:"sessions"`
		Untracked []struct {
			MuxSession string `json:"mux_session"`
			Command    string `json:"command"`
		} `json:"untracked"`
	}
	if err := c.do("GET", "/sessions"+q, nil, &res); err != nil {
		return err
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "SID\tPROJECT\tAGENT\tSTATE\tMUX SESSION\tSTARTED\tTITLE")
	for _, x := range res.Sessions {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", strings.ToLower(x.ID[len(x.ID)-6:]), x.ProjectID, x.Agent, x.State,
			x.MuxSession, time.Unix(x.CreatedAt, 0).Format("2006-01-02 15:04"), x.Title)
	}
	w.Flush()
	for _, u := range res.Untracked {
		fmt.Printf("untracked: %s (%s)\n", u.MuxSession, u.Command)
	}
	return nil
}

func runAttach(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: tofu attach <session>")
	}
	e, err := loadEnv()
	if err != nil {
		return err
	}
	c, err := newClient(e)
	if err != nil {
		return err
	}
	var x store.Session
	if err := c.do("GET", "/sessions/"+args[0], nil, &x); err != nil {
		return err
	}
	if x.EndedAt != 0 {
		return fmt.Errorf("session %s has ended", args[0])
	}
	mx, err := e.backend()
	if err != nil {
		return err
	}
	argv := mx.AttachCommand(x.MuxSession)
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.Env = append(os.Environ(), "MSYS_NO_PATHCONV=1")
	return cmd.Run()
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
	fmt.Fprintf(os.Stderr, "debug page: %s/#token=%s\n", e.cfg.APIURL(), t)
	return nil
}
