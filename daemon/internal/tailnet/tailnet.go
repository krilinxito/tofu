// Package tailnet reads this machine's Tailscale identity from
// `tailscale status --json`. It never changes Tailscale settings.
package tailnet

import (
	"context"
	"encoding/json"
	"os/exec"
	"strings"
	"time"
)

type Self struct {
	DNSName string // e.g. "maxi.tail1234.ts.net" (no trailing dot)
	Login   string // the device owner's Tailscale login
	Online  bool
}

// URL is the https address `tailscale serve` exposes, or "".
func (s Self) URL() string {
	if s.DNSName == "" {
		return ""
	}
	return "https://" + s.DNSName
}

// Status returns this machine's identity. ok is false if Tailscale isn't
// installed, isn't running or isn't logged in.
func Status(ctx context.Context) (Self, bool) {
	bin := binary()
	if bin == "" {
		return Self{}, false
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "status", "--json").Output()
	if err != nil {
		return Self{}, false
	}
	return parse(out)
}

func parse(out []byte) (Self, bool) {
	var st struct {
		BackendState string
		Self         struct {
			DNSName string
			UserID  int64
			Online  bool
		}
		User map[string]struct{ LoginName string }
	}
	if json.Unmarshal(out, &st) != nil || st.Self.DNSName == "" {
		return Self{}, false
	}
	s := Self{DNSName: strings.TrimSuffix(st.Self.DNSName, "."), Online: st.Self.Online || st.BackendState == "Running"}
	for id, u := range st.User {
		if id == jsonInt(st.Self.UserID) {
			s.Login = u.LoginName
		}
	}
	return s, true
}

func jsonInt(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func binary() string {
	if p, err := exec.LookPath("tailscale"); err == nil {
		return p
	}
	return fallbackBinary()
}
