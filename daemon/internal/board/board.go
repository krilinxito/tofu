// Package board reads and writes a project's board: one Markdown file per
// card in .tofu/cards and the milestones in .tofu/roadmap.md (DESIGN §10.3,
// §17). The files are the truth: they travel with git, so they are parsed
// loosely and written back keeping what Tofu doesn't know.
package board

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/files"
)

const (
	Todo    = "todo"
	Doing   = "doing"
	Review  = "review"
	Blocked = "blocked"
	Done    = "done"

	maxBody  = 64 << 10
	maxTitle = 200
	maxCards = 2000
)

var (
	Statuses = []string{Todo, Doing, Review, Blocked, Done}
	validID  = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z_-]{0,63}$`)
)

// Card is one file in .tofu/cards. Extra keeps front matter keys Tofu
// doesn't use, in their order, so a save doesn't drop them.
type Card struct {
	ID            string      `json:"id"`
	Title         string      `json:"title"`
	Status        string      `json:"status"`
	Milestone     string      `json:"milestone,omitempty"`
	Session       string      `json:"session,omitempty"`
	Device        string      `json:"device,omitempty"`
	Branch        string      `json:"branch,omitempty"`
	Created       string      `json:"created,omitempty"`
	DependsOn     []string    `json:"depends_on,omitempty"`
	Role          string      `json:"role,omitempty"`
	Owner         string      `json:"owner,omitempty"`
	VerifyCmd     string      `json:"verify_cmd,omitempty"`
	Attempts      int         `json:"attempts,omitempty"`
	MaxAttempts   int         `json:"max_attempts,omitempty"`
	BlockedReason string      `json:"blocked_reason,omitempty"`
	Base          string      `json:"base,omitempty"` // the commit the claiming agent's checkout was on (ADR 0047)
	Body          string      `json:"body"`
	ETag          string      `json:"etag"`
	Extra         [][2]string `json:"-"`
}

// Parse reads a card file. Anything it can't make sense of is kept as
// body; it never fails.
func Parse(id string, b []byte) Card {
	c := Card{ID: id, Status: Todo, ETag: etag(b)}
	// Windows PowerShell writes a BOM when an agent or the user edits a card.
	s := strings.TrimPrefix(strings.ReplaceAll(string(b), "\r\n", "\n"), "\ufeff")
	rest, ok := strings.CutPrefix(s, "---\n")
	head, body, closed := strings.Cut(rest, "\n---")
	if !ok || !closed {
		c.Body = strings.TrimSpace(s)
		c.Title = firstLine(c.Body)
		return c
	}
	_, body, _ = strings.Cut(body, "\n") // the rest of the closing line
	c.Body = strings.TrimSpace(body)
	for _, line := range strings.Split(head, "\n") {
		k, v, ok := strings.Cut(line, ":")
		k = strings.TrimSpace(k)
		if !ok || k == "" || strings.HasPrefix(k, "#") || strings.HasPrefix(line, " ") {
			continue
		}
		v = value(v)
		switch k {
		case "id":
			// The file name wins: it is what the API addresses.
		case "title":
			c.Title = v
		case "status":
			if slices.Contains(Statuses, v) {
				c.Status = v
			}
		case "milestone":
			c.Milestone = v
		case "session":
			c.Session = v
		case "device":
			c.Device = v
		case "branch":
			c.Branch = v
		case "created":
			c.Created = v
		case "depends_on":
			c.DependsOn = parseList(v)
		case "role":
			c.Role = v
		case "owner":
			c.Owner = v
		case "verify_cmd":
			c.VerifyCmd = v
		case "attempts":
			if n, err := strconv.Atoi(v); err == nil && n >= 0 {
				c.Attempts = n
			}
		case "max_attempts":
			if n, err := strconv.Atoi(v); err == nil && n >= 0 {
				c.MaxAttempts = n
			}
		case "blocked_reason":
			c.BlockedReason = v
		case "base":
			c.Base = v
		default:
			c.Extra = append(c.Extra, [2]string{k, v})
		}
	}
	if c.Title == "" {
		c.Title = firstLine(c.Body)
	}
	return c
}

// value reads a front matter value: "quoted", 'quoted' or plain with an
// optional "# comment".
func value(v string) string {
	v = strings.TrimSpace(v)
	switch {
	case strings.HasPrefix(v, `"`):
		var s string
		if end := strings.LastIndex(v, `"`); end > 0 && json.Unmarshal([]byte(v[:end+1]), &s) == nil {
			return s
		}
		return strings.Trim(v, `"`)
	case strings.HasPrefix(v, "'"):
		if end := strings.LastIndex(v, "'"); end > 0 {
			return strings.ReplaceAll(v[1:end], "''", "'")
		}
		return strings.Trim(v, "'")
	}
	if i := strings.Index(v, " #"); i >= 0 {
		v = v[:i]
	}
	return strings.TrimSpace(v)
}

func firstLine(s string) string {
	l, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	l = strings.TrimSpace(strings.TrimLeft(l, "# "))
	if len(l) > maxTitle {
		l = l[:maxTitle]
	}
	return l
}

// Bytes writes the card back as a file.
func (c Card) Bytes() []byte {
	var b strings.Builder
	b.WriteString("---\n")
	line := func(k, v string) {
		if v != "" {
			b.WriteString(k + ": " + quote(v) + "\n")
		}
	}
	line("id", c.ID)
	line("title", c.Title)
	line("status", c.Status)
	line("milestone", c.Milestone)
	line("session", c.Session)
	line("device", c.Device)
	line("branch", c.Branch)
	line("created", c.Created)
	if len(c.DependsOn) > 0 {
		line("depends_on", strings.Join(c.DependsOn, ", "))
	}
	line("role", c.Role)
	line("owner", c.Owner)
	line("verify_cmd", c.VerifyCmd)
	if c.Attempts > 0 {
		line("attempts", strconv.Itoa(c.Attempts))
	}
	if c.MaxAttempts > 0 {
		line("max_attempts", strconv.Itoa(c.MaxAttempts))
	}
	line("blocked_reason", c.BlockedReason)
	line("base", c.Base)
	for _, kv := range c.Extra {
		line(kv[0], kv[1])
	}
	b.WriteString("---\n")
	if c.Body != "" {
		b.WriteString(c.Body + "\n")
	}
	return []byte(b.String())
}

var plain = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} ._/@+()-]*$`)

func quote(v string) string {
	if plain.MatchString(v) && !strings.HasSuffix(v, " ") {
		return v
	}
	q, _ := json.Marshal(v)
	return string(q)
}

func etag(b []byte) string {
	h := sha256.Sum256(b)
	return `"` + hex.EncodeToString(h[:8]) + `"`
}

// check refuses what would make a bad file.
func (c *Card) check() error {
	c.Title = strings.TrimSpace(c.Title)
	switch {
	case c.Title == "":
		return fmt.Errorf("%w: a card needs a title", errs.BadRequest)
	case len(c.Title) > maxTitle || strings.ContainsAny(c.Title, "\r\n"):
		return fmt.Errorf("%w: the title must be one line of at most %d characters", errs.BadRequest, maxTitle)
	case len(c.Body) > maxBody:
		return fmt.Errorf("%w: the notes are too long", errs.BadRequest)
	case !slices.Contains(Statuses, c.Status):
		return fmt.Errorf("%w: status must be one of %s", errs.BadRequest, strings.Join(Statuses, ", "))
	}
	for _, v := range []string{c.Milestone, c.Session, c.Device, c.Branch, c.Created} {
		if len(v) > maxTitle || strings.ContainsAny(v, "\r\n") {
			return fmt.Errorf("%w: card fields are one short line each", errs.BadRequest)
		}
	}
	c.Body = strings.TrimSpace(strings.ReplaceAll(c.Body, "\r\n", "\n"))
	return nil
}

// dir returns .tofu/<sub> inside root, creating it when asked, and refuses
// links that leave the project (S5).
func dir(root, sub string, create bool) (string, error) {
	rel := ".tofu"
	for _, seg := range append([]string{""}, strings.Split(sub, "/")...) {
		if seg != "" {
			rel += "/" + seg
		}
		p, err := files.Resolve(root, rel)
		if errors.Is(err, errs.NotFound) && create {
			parent, perr := files.Resolve(root, filepath.ToSlash(filepath.Dir(rel)))
			if perr != nil {
				return "", perr
			}
			if err := os.Mkdir(filepath.Join(parent, filepath.Base(rel)), 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
				return "", err
			}
			p, err = files.Resolve(root, rel)
		}
		if err != nil {
			return "", err
		}
		if st, err := os.Stat(p); err != nil || !st.IsDir() {
			return "", fmt.Errorf("%w: %s is not a folder", errs.Conflict, rel)
		}
	}
	return files.Resolve(root, rel)
}

func cardPath(root, id string, create bool) (string, error) {
	if !validID.MatchString(id) {
		return "", fmt.Errorf("%w: invalid card id", errs.BadRequest)
	}
	d, err := dir(root, "cards", create)
	if err != nil {
		return "", err
	}
	return filepath.Join(d, id+".md"), nil
}

// List reads every card, oldest id first. A project without a board has
// none.
func List(root string) ([]Card, error) {
	d, err := dir(root, "cards", false)
	if errors.Is(err, errs.NotFound) {
		return []Card{}, nil
	}
	if err != nil {
		return nil, err
	}
	ents, err := os.ReadDir(d)
	if err != nil {
		return nil, err
	}
	out := []Card{}
	for _, e := range ents {
		id, ok := strings.CutSuffix(e.Name(), ".md")
		if !ok || !e.Type().IsRegular() || !validID.MatchString(id) {
			continue // links, folders and odd names are not cards
		}
		if len(out) == maxCards {
			break
		}
		b, err := read(filepath.Join(d, e.Name()))
		if err != nil {
			continue
		}
		out = append(out, Parse(id, b))
	}
	return out, nil
}

func read(p string) ([]byte, error) {
	st, err := os.Lstat(p)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() > maxBody*2 {
		return nil, fmt.Errorf("%w: not a card", errs.BadRequest)
	}
	return os.ReadFile(p)
}

// Get reads one card.
func Get(root, id string) (Card, error) {
	p, err := cardPath(root, id, false)
	if err != nil {
		return Card{}, err
	}
	b, err := read(p)
	if errors.Is(err, fs.ErrNotExist) {
		return Card{}, fmt.Errorf("%w: card %s", errs.NotFound, id)
	}
	if err != nil {
		return Card{}, err
	}
	return Parse(id, b), nil
}

// Create writes a new card with the given id.
func Create(root, id string, c Card) (Card, error) {
	c.ID = id
	if c.Status == "" {
		c.Status = Todo
	}
	if err := c.check(); err != nil {
		return c, err
	}
	p, err := cardPath(root, id, true)
	if err != nil {
		return c, err
	}
	b := c.Bytes()
	f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			return c, fmt.Errorf("%w: card %s exists", errs.Conflict, id)
		}
		return c, err
	}
	_, err = f.Write(b)
	if err = errors.Join(err, f.Close()); err != nil {
		os.Remove(p)
		return c, err
	}
	c.ETag = etag(b)
	return c, nil
}

// Update changes a card. ifMatch, when given, must be the card's current
// ETag: someone may have changed it on another device and pulled.
func Update(root, id, ifMatch string, change func(*Card)) (Card, error) {
	old, err := Get(root, id)
	if err != nil {
		return old, err
	}
	if ifMatch != "" && ifMatch != old.ETag {
		return old, fmt.Errorf("%w: the card changed; reload it", errs.Conflict)
	}
	c := old
	change(&c)
	c.ID = id
	if err := c.check(); err != nil {
		return old, err
	}
	p, err := cardPath(root, id, false)
	if err != nil {
		return old, err
	}
	b := c.Bytes()
	if err := save(p, b); err != nil {
		return old, err
	}
	c.ETag = etag(b)
	return c, nil
}

// Delete removes a card.
func Delete(root, id, ifMatch string) error {
	c, err := Get(root, id)
	if err != nil {
		return err
	}
	if ifMatch != "" && ifMatch != c.ETag {
		return fmt.Errorf("%w: the card changed; reload it", errs.Conflict)
	}
	p, err := cardPath(root, id, false)
	if err != nil {
		return err
	}
	return os.Remove(p)
}

// save replaces a file in one step.
func save(p string, b []byte) error {
	tmp := filepath.Join(filepath.Dir(p), ".tofu-"+strings.ToLower(rand.Text()[:10])+".tmp")
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, p); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
