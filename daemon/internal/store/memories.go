package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/krilinxito/tofu/daemon/internal/errs"
)

// Memory is one persistent project decision, spec, contract, or asset note
// indexed in SQLite FTS5 (`tofu mem`, ADR 0031 / Engram v2 upsert).
type Memory struct {
	ID        string `json:"id"`
	ProjectID string `json:"project"`
	Topic     string `json:"topic"`
	Key       string `json:"key,omitempty"`
	Revisions int    `json:"revisions,omitempty"`
	Title     string `json:"title"`
	Body      string `json:"body"`
	Author    string `json:"author"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
}

// TeamMessage is one non-blocking mailbox message sent between roles inside a
// session (`tofu team msg` / `tofu team inbox`, ADR 0031).
type TeamMessage struct {
	ID      string `json:"id"`
	Session string `json:"session"`
	From    string `json:"from"`
	To      string `json:"to"` // role name or "all"
	Body    string `json:"body"`
	ReadAt  int64  `json:"read_at,omitempty"`
	At      int64  `json:"at"`
}

// NormalizeMemoryKey turns a topic key like "Auth / JWT Strategy" into a
// stable upsert key ("auth/jwt-strategy") so updating a decision replaces the
// prior revision instead of creating duplicates.
func NormalizeMemoryKey(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(strings.ReplaceAll(raw, `\`, "/")))
	if raw == "" {
		return ""
	}
	rawParts := strings.Split(raw, "/")
	parts := make([]string, 0, len(rawParts))
	for _, seg := range rawParts {
		var b strings.Builder
		prevSep := false
		for _, r := range seg {
			switch {
			case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
				b.WriteRune(r)
				prevSep = false
			case r == '-' || r == '_' || r == '.':
				if b.Len() > 0 && !prevSep {
					b.WriteRune(r)
					prevSep = true
				}
			case r == ' ':
				if b.Len() > 0 && !prevSep {
					b.WriteRune('-')
					prevSep = true
				}
			}
		}
		if clean := strings.Trim(b.String(), "-_."); clean != "" {
			parts = append(parts, clean)
		}
	}
	out := strings.Join(parts, "/")
	if len(out) > 80 {
		out = strings.Trim(out[:80], "/-_.")
	}
	return out
}

func (s *Store) AddMemory(ctx context.Context, m Memory) error {
	_, err := s.UpsertMemory(ctx, m)
	return err
}

// UpsertMemory inserts a new memory, or updates the existing row in place
// (incrementing Revisions) when m.Key matches an existing project topic_key.
func (s *Store) UpsertMemory(ctx context.Context, m Memory) (Memory, error) {
	if m.Topic == "" {
		m.Topic = "general"
	}
	if m.Author == "" {
		m.Author = "user"
	}
	m.Key = NormalizeMemoryKey(m.Key)
	if m.Key != "" {
		var existing Memory
		err := s.db.QueryRowContext(ctx, `
SELECT id, project_id, topic, topic_key, revisions, title, body, author, created_at, updated_at
FROM memories WHERE project_id = ? AND topic_key = ?`, m.ProjectID, m.Key).Scan(
			&existing.ID, &existing.ProjectID, &existing.Topic, &existing.Key, &existing.Revisions,
			&existing.Title, &existing.Body, &existing.Author, &existing.CreatedAt, &existing.UpdatedAt,
		)
		if err == nil {
			existing.Topic = m.Topic
			existing.Title = m.Title
			existing.Body = m.Body
			existing.Author = m.Author
			existing.UpdatedAt = m.UpdatedAt
			existing.Revisions++
			if _, err := s.db.ExecContext(ctx, `
UPDATE memories SET topic = ?, title = ?, body = ?, author = ?, updated_at = ?, revisions = ?
WHERE project_id = ? AND id = ?`,
				existing.Topic, existing.Title, existing.Body, existing.Author, existing.UpdatedAt, existing.Revisions,
				existing.ProjectID, existing.ID); err != nil {
				return Memory{}, err
			}
			return existing, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return Memory{}, err
		}
	}
	if m.Revisions <= 0 {
		m.Revisions = 1
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO memories (id, project_id, topic, topic_key, revisions, title, body, author, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.ID, m.ProjectID, m.Topic, m.Key, m.Revisions, m.Title, m.Body, m.Author, m.CreatedAt, m.UpdatedAt)
	return m, err
}

// GetMemory looks up a single project memory by exact ID or normalized topic_key.
func (s *Store) GetMemory(ctx context.Context, projectID, ref string) (Memory, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return Memory{}, fmt.Errorf("%w: memory id or key is required", errs.BadRequest)
	}
	var m Memory
	key := NormalizeMemoryKey(ref)
	err := s.db.QueryRowContext(ctx, `
SELECT id, project_id, topic, topic_key, revisions, title, body, author, created_at, updated_at
FROM memories WHERE project_id = ? AND (id = ? OR (topic_key != '' AND topic_key = ?))
LIMIT 1`, projectID, ref, key).Scan(
		&m.ID, &m.ProjectID, &m.Topic, &m.Key, &m.Revisions,
		&m.Title, &m.Body, &m.Author, &m.CreatedAt, &m.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Memory{}, fmt.Errorf("%w: no memory %s", errs.NotFound, ref)
	}
	return m, err
}

func (s *Store) ListMemories(ctx context.Context, projectID, topic string, limit int) ([]Memory, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id, project_id, topic, topic_key, revisions, title, body, author, created_at, updated_at
FROM memories
WHERE project_id = ? AND (? = '' OR topic = ?)
ORDER BY updated_at DESC, rowid DESC LIMIT ?`, projectID, topic, topic, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Memory{}
	for rows.Next() {
		var m Memory
		if err := rows.Scan(&m.ID, &m.ProjectID, &m.Topic, &m.Key, &m.Revisions, &m.Title, &m.Body, &m.Author, &m.CreatedAt, &m.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// SearchMemories queries project memories using SQLite FTS5, falling back to
// case-insensitive LIKE if the query contains FTS syntax characters.
func (s *Store) SearchMemories(ctx context.Context, projectID, query, topic string, limit int) ([]Memory, error) {
	query = strings.TrimSpace(query)
	topic = strings.TrimSpace(topic)
	if query == "" {
		return s.ListMemories(ctx, projectID, topic, limit)
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	fts := ftsQuery(query)
	rows, err := s.db.QueryContext(ctx, `
SELECT m.id, m.project_id, m.topic, m.topic_key, m.revisions, m.title, m.body, m.author, m.created_at, m.updated_at
FROM memories m
JOIN memories_fts f ON f.rowid = m.rowid
WHERE m.project_id = ? AND (? = '' OR m.topic = ?) AND memories_fts MATCH ?
ORDER BY bm25(memories_fts), m.updated_at DESC LIMIT ?`, projectID, topic, topic, fts, limit)
	if err != nil {
		like := "%" + query + "%"
		rows, err = s.db.QueryContext(ctx, `
SELECT id, project_id, topic, topic_key, revisions, title, body, author, created_at, updated_at
FROM memories
WHERE project_id = ? AND (? = '' OR topic = ?) AND (title LIKE ? OR body LIKE ? OR topic LIKE ? OR topic_key LIKE ?)
ORDER BY updated_at DESC LIMIT ?`, projectID, topic, topic, like, like, like, like, limit)
		if err != nil {
			return nil, err
		}
	}
	defer rows.Close()
	out := []Memory{}
	for rows.Next() {
		var m Memory
		if err := rows.Scan(&m.ID, &m.ProjectID, &m.Topic, &m.Key, &m.Revisions, &m.Title, &m.Body, &m.Author, &m.CreatedAt, &m.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// ftsQuery quotes whitespace-separated terms safely for FTS5 prefix search.
func ftsQuery(q string) string {
	fields := strings.Fields(q)
	parts := make([]string, 0, len(fields))
	for _, f := range fields {
		clean := strings.ReplaceAll(f, `"`, "")
		if clean == "" {
			continue
		}
		parts = append(parts, `"`+clean+`"*`)
	}
	if len(parts) == 0 {
		return `""`
	}
	return strings.Join(parts, " ")
}

func (s *Store) DeleteMemory(ctx context.Context, projectID, ref string) error {
	key := NormalizeMemoryKey(ref)
	res, err := s.db.ExecContext(ctx, `DELETE FROM memories WHERE project_id = ? AND (id = ? OR (topic_key != '' AND topic_key = ?))`, projectID, ref, key)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("%w: no memory %s", errs.NotFound, ref)
	}
	return nil
}

func (s *Store) AddTeamMessage(ctx context.Context, m TeamMessage) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO team_messages (id, session_id, from_role, to_role, body, read_at, at)
VALUES (?, ?, ?, ?, ?, ?, ?)`,
		m.ID, m.Session, m.From, m.To, m.Body, m.ReadAt, m.At)
	return err
}

func (s *Store) ListTeamMessages(ctx context.Context, sessionID, toRole string, unreadOnly bool, limit int) ([]TeamMessage, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var q strings.Builder
	args := []any{sessionID}
	q.WriteString(`SELECT id, session_id, from_role, to_role, body, read_at, at FROM team_messages WHERE session_id = ?`)
	if toRole != "" {
		q.WriteString(` AND (to_role = ? OR to_role = 'all')`)
		args = append(args, toRole)
	}
	if unreadOnly {
		q.WriteString(` AND read_at = 0`)
	}
	q.WriteString(` ORDER BY at ASC, rowid ASC LIMIT ?`)
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, q.String(), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TeamMessage{}
	for rows.Next() {
		var m TeamMessage
		if err := rows.Scan(&m.ID, &m.Session, &m.From, &m.To, &m.Body, &m.ReadAt, &m.At); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) MarkTeamMessagesRead(ctx context.Context, sessionID string, ids []string, now int64) error {
	for _, id := range ids {
		if _, err := s.db.ExecContext(ctx, `UPDATE team_messages SET read_at = ? WHERE session_id = ? AND id = ? AND read_at = 0`, now, sessionID, id); err != nil {
			return err
		}
	}
	return nil
}
