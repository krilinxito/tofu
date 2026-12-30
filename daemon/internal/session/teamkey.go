package session

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"log/slog"

	"github.com/krilinxito/tofu/daemon/internal/store"
)

// newTeamKey is the secret an agent of a team proves itself with when it
// runs `tofu team` (ADR 0024). Only its hash is kept.
func newTeamKey() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// agentKey is the key an ACP agent's MCP server gets. OpenCode keeps one MCP
// server per name and folder: a second agent with another key would replace
// the first one's in the middle of a call. So its agents share a key and each
// call says which conversation it comes from (ADR 0051).
func (r *Registry) agentKey(kind string) string {
	if kind == "opencode" {
		return r.sharedKey
	}
	return newTeamKey()
}

// SharedCaller is the agent id behind a conversation, for agents that share
// an MCP server; "" when there is none.
func (r *Registry) SharedCaller(ctx context.Context, conversation string) string {
	if conversation == "" {
		return ""
	}
	a, err := r.d.Store.LiveAgentByConversation(ctx, "opencode", conversation)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			slog.Warn("shared mcp caller", "err", err)
		}
		return ""
	}
	return a.ID
}

func hashKey(key string) string {
	h := sha256.Sum256([]byte(key))
	return hex.EncodeToString(h[:])
}

// keyMatches compares in constant time; an agent without a key never matches.
func keyMatches(a store.Agent, key string) bool {
	return a.TeamKey != "" && key != "" && subtle.ConstantTimeCompare([]byte(a.TeamKey), []byte(hashKey(key))) == 1
}

// modeOf returns the effective permission mode for an agent: live in-memory mode
// first, then its SQLite-persisted mode, then its team role's mode, and finally
// "bypass" when the session is in Factory mode.
func (r *Registry) modeOf(ctx context.Context, a store.Agent) string {
	if m, ok := r.agentModes.Load(a.ID); ok {
		if s, _ := m.(string); s != "" {
			return s
		}
	}
	if a.Mode != "" {
		return a.Mode
	}
	x, err := r.d.Store.GetSession(ctx, a.SessionID)
	if err != nil {
		return ""
	}
	if a.Role != "" && x.Team != nil {
		if m, ok := x.Team.Member(a.Role); ok && m.Mode != "" {
			return m.Mode
		}
	}
	if x.Factory != nil && x.Factory.Enabled && a.Kind != "shell" {
		return "bypass"
	}
	return ""
}
