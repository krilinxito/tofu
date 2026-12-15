package mux

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

type Options struct {
	Backend    string // auto | psmux | tmux
	Binary     string // override
	ServerName string // -L
	ConfigDir  string // where mux.conf is written
}

// New picks and configures a backend. It doesn't run anything.
func New(o Options) (Backend, error) {
	name := o.Backend
	if name == "" || name == "auto" {
		name = defaultBackend
	}
	if name != "psmux" && name != "tmux" {
		return nil, fmt.Errorf("unknown mux backend %q", name)
	}
	bin := o.Binary
	if bin == "" {
		var err error
		if bin, err = findBinary(name); err != nil {
			return nil, err
		}
	}
	if o.ServerName == "" {
		o.ServerName = "tofu"
	}
	return &cli{
		name:     name,
		binary:   bin,
		server:   o.ServerName,
		confPath: filepath.Join(o.ConfigDir, "mux.conf"),
		conf:     confFor(name),
	}, nil
}

func findBinary(name string) (string, error) {
	if p, err := exec.LookPath(name); err == nil {
		return p, nil
	}
	if p := fallbackBinary(name); p != "" {
		return p, nil
	}
	hint := "install it, or set [mux] binary in config.toml"
	if name == "psmux" {
		hint = "install it with: winget install marlocarlo.psmux"
	}
	return "", fmt.Errorf("%s isn't installed (%s)", name, hint)
}

// confFor renders Tofu's multiplexer config (DESIGN §8.3).
func confFor(name string) string {
	var b strings.Builder
	b.WriteString("# Written by tofu on every daemon start. Edits are overwritten.\n")
	if sh := PaneShell(); sh != "" {
		fmt.Fprintf(&b, "set -g default-shell %q --login\n", filepath.ToSlash(sh))
	}
	b.WriteString("set -g history-limit 50000\n")
	b.WriteString("set -g window-size latest\n")
	b.WriteString("set -g mouse on\n")
	b.WriteString("set -g escape-time 10\n")
	// One window per session and the UI names each pane, so the status bar
	// only adds noise (DESIGN §13.0).
	b.WriteString("set -g status off\n")
	if name == "tmux" {
		b.WriteString("set -g default-terminal \"tmux-256color\"\n")
	}
	return b.String()
}
