// Package tailnet reads this machine's Tailscale identity from
// `tailscale status --json`. It never changes Tailscale settings.
package tailnet

import (
	"context"
	"encoding/json"
	"os/exec"
	"sort"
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

// Peer is another machine signed in with this machine's login.
type Peer struct {
	Name   string `json:"name"` // the first part of its address
	URL    string `json:"url"`
	OS     string `json:"os"`
	Online bool   `json:"online"`
}

// Status returns this machine's identity. ok is false if Tailscale isn't
// installed, isn't running or isn't logged in.
func Status(ctx context.Context) (Self, bool) {
	return parse(status(ctx))
}

// Peers lists the owner's other machines. Machines shared by other people,
// and those that belong to a tag instead of a person, are left out.
func Peers(ctx context.Context) []Peer {
	return parsePeers(status(ctx))
}

func status(ctx context.Context) []byte {
	bin := binary()
	if bin == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "status", "--json").Output()
	if err != nil {
		return nil
	}
	return out
}

func parsePeers(out []byte) []Peer {
	var st struct {
		Self struct{ UserID int64 }
		Peer map[string]struct {
			DNSName string
			OS      string
			UserID  int64
			Online  bool
			Tags    []string
		}
	}
	if json.Unmarshal(out, &st) != nil || st.Self.UserID == 0 {
		return nil
	}
	var ps []Peer
	for _, p := range st.Peer {
		host := strings.TrimSuffix(p.DNSName, ".")
		if p.UserID != st.Self.UserID || len(p.Tags) > 0 || !strings.HasSuffix(host, ".ts.net") {
			continue
		}
		name, _, _ := strings.Cut(host, ".")
		ps = append(ps, Peer{Name: name, URL: "https://" + host, OS: p.OS, Online: p.Online})
	}
	sort.Slice(ps, func(i, j int) bool { return ps[i].URL < ps[j].URL })
	return ps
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
