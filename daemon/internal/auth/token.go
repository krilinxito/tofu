// Package auth manages the bearer token and request authentication (DESIGN §12).
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Store reads the token file, reloading it when it changes on disk
// so `tofu token rotate` takes effect without a daemon restart.
type Store struct {
	path string

	mu      sync.Mutex
	token   string
	modTime time.Time
}

func NewStore(path string) *Store { return &Store{path: path} }

func (s *Store) Path() string { return s.path }

// Ensure creates the token file if it doesn't exist and returns the token.
func (s *Store) Ensure() (string, error) {
	t, err := s.Token()
	if err == nil {
		return t, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	return s.Rotate()
}

// Token returns the current token.
func (s *Store) Token() (string, error) {
	st, err := os.Stat(s.path)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.token != "" && st.ModTime().Equal(s.modTime) {
		return s.token, nil
	}
	b, err := os.ReadFile(s.path)
	if err != nil {
		return "", err
	}
	t := strings.TrimSpace(string(b))
	if len(t) < 32 {
		return "", fmt.Errorf("token file %s is too short", s.path)
	}
	s.token, s.modTime = t, st.ModTime()
	return t, nil
}

// Rotate writes a new random 256-bit token readable only by the current user.
func (s *Store) Rotate() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	t := hex.EncodeToString(buf)
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return "", err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, []byte(t+"\n"), 0o600); err != nil {
		return "", err
	}
	if err := restrictToUser(tmp); err != nil {
		os.Remove(tmp)
		return "", fmt.Errorf("restrict token file: %w", err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return "", err
	}
	s.mu.Lock()
	s.token, s.modTime = "", time.Time{}
	s.mu.Unlock()
	return t, nil
}

// Check compares a presented token in constant time.
func (s *Store) Check(presented string) bool {
	t, err := s.Token()
	if err != nil || presented == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(t), []byte(presented)) == 1
}
