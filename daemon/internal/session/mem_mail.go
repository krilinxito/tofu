package session

import (
	"context"
	"fmt"
	"strings"

	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

const (
	maxMemTopic = 40
	maxMemTitle = 160
	maxMemBody  = 2000
	maxMsgBody  = 2000
)

// CallerInfo identifies a live coding agent authenticating with TOFU_TEAM_KEY.
type CallerInfo struct {
	Agent   store.Agent
	Session store.Session
	Project store.Project
	Role    string
}

// VerifyCaller authenticates an internal CLI/MCP call from a live Tofu agent.
func (r *Registry) VerifyCaller(ctx context.Context, agentID, key string) (CallerInfo, error) {
	if agentID == "" || key == "" {
		return CallerInfo{}, fmt.Errorf("%w: missing agent credentials", errs.Forbidden)
	}
	a, err := r.d.Store.GetAgent(ctx, agentID)
	if err != nil {
		return CallerInfo{}, fmt.Errorf("%w: unknown agent", errs.Forbidden)
	}
	if a.EndedAt != 0 || !keyMatches(a, key) {
		return CallerInfo{}, fmt.Errorf("%w: invalid team key", errs.Forbidden)
	}
	x, err := r.d.Store.GetSession(ctx, a.SessionID)
	if err != nil {
		return CallerInfo{}, err
	}
	proj, err := r.d.Store.GetProject(ctx, x.ProjectID)
	if err != nil {
		return CallerInfo{}, err
	}
	role := a.Role
	if role == "" {
		role = a.Kind
	}
	return CallerInfo{Agent: a, Session: x, Project: proj, Role: role}, nil
}

// --- Persistent Project Memory (tofu mem, ADR 0031) ---

func (r *Registry) AddMemory(ctx context.Context, projectID, topic, key, title, body, author string) (store.Memory, error) {
	if _, err := r.d.Store.GetProject(ctx, projectID); err != nil {
		return store.Memory{}, fmt.Errorf("%w: unknown project %q", errs.NotFound, projectID)
	}
	topic = strings.ToLower(strings.TrimSpace(topic))
	if topic == "" {
		topic = "general"
	}
	if len(topic) > maxMemTopic {
		topic = topic[:maxMemTopic]
	}
	title = strings.TrimSpace(title)
	body = strings.TrimSpace(body)
	if title == "" {
		return store.Memory{}, fmt.Errorf("%w: title is required", errs.BadRequest)
	}
	if body == "" {
		return store.Memory{}, fmt.Errorf("%w: body is required", errs.BadRequest)
	}
	if len(title) > maxMemTitle {
		title = title[:maxMemTitle]
	}
	if len(body) > maxMemBody {
		return store.Memory{}, fmt.Errorf("%w: memory body max %d chars (keep decisions crisp)", errs.BadRequest, maxMemBody)
	}
	now := r.d.Now()
	m := store.Memory{
		ID:        "m-" + Short(NewULID(now)),
		ProjectID: projectID,
		Topic:     topic,
		Key:       store.NormalizeMemoryKey(key),
		Revisions: 1,
		Title:     title,
		Body:      body,
		Author:    strings.TrimSpace(author),
		CreatedAt: now.Unix(),
		UpdatedAt: now.Unix(),
	}
	return r.d.Store.UpsertMemory(ctx, m)
}

func (r *Registry) GetMemory(ctx context.Context, projectID, ref string) (store.Memory, error) {
	if _, err := r.d.Store.GetProject(ctx, projectID); err != nil {
		return store.Memory{}, fmt.Errorf("%w: unknown project %q", errs.NotFound, projectID)
	}
	return r.d.Store.GetMemory(ctx, projectID, ref)
}

func (r *Registry) SearchMemories(ctx context.Context, projectID, query, topic string, limit int) ([]store.Memory, error) {
	if _, err := r.d.Store.GetProject(ctx, projectID); err != nil {
		return nil, fmt.Errorf("%w: unknown project %q", errs.NotFound, projectID)
	}
	if strings.TrimSpace(query) != "" {
		return r.d.Store.SearchMemories(ctx, projectID, query, strings.TrimSpace(topic), limit)
	}
	return r.d.Store.ListMemories(ctx, projectID, strings.TrimSpace(topic), limit)
}

func (r *Registry) DeleteMemory(ctx context.Context, projectID, id string) error {
	return r.d.Store.DeleteMemory(ctx, projectID, id)
}

// --- Async Team Mailbox (tofu team msg / inbox, ADR 0031) ---

func (r *Registry) SendTeamMessage(ctx context.Context, sessionRef, from, to, body string) (store.TeamMessage, error) {
	x, err := r.resolveSession(ctx, sessionRef)
	if err != nil {
		return store.TeamMessage{}, err
	}
	to = strings.ToLower(strings.TrimSpace(to))
	if to == "" {
		to = "all"
	}
	body = strings.TrimSpace(body)
	if body == "" {
		return store.TeamMessage{}, fmt.Errorf("%w: message body is empty", errs.BadRequest)
	}
	if len(body) > maxMsgBody {
		return store.TeamMessage{}, fmt.Errorf("%w: message too long (max %d chars)", errs.BadRequest, maxMsgBody)
	}
	now := r.d.Now()
	msg := store.TeamMessage{
		ID:      "msg-" + Short(NewULID(now)),
		Session: x.ID,
		From:    from,
		To:      to,
		Body:    body,
		At:      now.Unix(),
	}
	if err := r.d.Store.AddTeamMessage(ctx, msg); err != nil {
		return store.TeamMessage{}, err
	}
	r.publish(ctx, EventUpdated, x.ID)
	return msg, nil
}

func (r *Registry) ReadTeamInbox(ctx context.Context, sessionRef, toRole string, unreadOnly, ack bool, limit int) ([]store.TeamMessage, error) {
	x, err := r.resolveSession(ctx, sessionRef)
	if err != nil {
		return nil, err
	}
	msgs, err := r.d.Store.ListTeamMessages(ctx, x.ID, strings.ToLower(strings.TrimSpace(toRole)), unreadOnly, limit)
	if err != nil {
		return nil, err
	}
	if ack && len(msgs) > 0 {
		ids := make([]string, 0, len(msgs))
		for _, m := range msgs {
			if m.ReadAt == 0 {
				ids = append(ids, m.ID)
			}
		}
		if len(ids) > 0 {
			_ = r.d.Store.MarkTeamMessagesRead(ctx, x.ID, ids, r.d.Now().Unix())
		}
	}
	return msgs, nil
}
