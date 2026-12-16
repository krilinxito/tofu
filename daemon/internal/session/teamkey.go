package session

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"

	"github.com/krilinxito/tofu/daemon/internal/store"
)

// newTeamKey is the secret an agent of a team proves itself with when it
// runs `tofu team` (ADR 0024). Only its hash is kept.
func newTeamKey() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func hashKey(key string) string {
	h := sha256.Sum256([]byte(key))
	return hex.EncodeToString(h[:])
}

// keyMatches compares in constant time; an agent without a key never matches.
func keyMatches(a store.Agent, key string) bool {
	return a.TeamKey != "" && key != "" && subtle.ConstantTimeCompare([]byte(a.TeamKey), []byte(hashKey(key))) == 1
}

// modeOf is the mode an agent of a team starts in again: its role's.
func (r *Registry) modeOf(ctx context.Context, a store.Agent) string {
	if a.Role == "" {
		return ""
	}
	x, err := r.d.Store.GetSession(ctx, a.SessionID)
	if err != nil || x.Team == nil {
		return ""
	}
	m, _ := x.Team.Member(a.Role)
	return m.Mode
}
