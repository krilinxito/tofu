// Package notify tells the user's phone when an agent needs them, through
// ntfy (DESIGN §14).
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// ntfy priorities.
const (
	PriorityDefault = 3
	PriorityHigh    = 4
)

// Message is one notification. A later one with the same Seq replaces it.
type Message struct {
	Title    string
	Body     string
	Priority int
	Tag      string // an emoji short code
	Click    string // opened when tapped, if not ""
	Seq      string
	Kind     string // the most urgent event: needs, auth, limit, error, budget, done
}

// Target is where notifications go.
type Target struct{ URL, Topic string }

// Sender delivers notifications; a fake in tests.
type Sender interface {
	Send(ctx context.Context, to Target, m Message) error
	// Clear takes a delivered notification off the phone.
	Clear(ctx context.Context, to Target, seq string) error
	// Push sends a note, encrypted, to the Tofu app on a phone.
	Push(ctx context.Context, p Phone, n PushNote) error
}

// Ntfy talks to an ntfy server, and to phones' push endpoints (UnifiedPush or
// standard VAPID browser Web Push, ADR 0031).
type Ntfy struct {
	VAPID *VAPID
}

func (n Ntfy) Push(ctx context.Context, p Phone, note PushNote) error {
	return sendPushWithVAPID(ctx, p, note, n.VAPID)
}

var client = &http.Client{
	Timeout: 10 * time.Second,
	// The topic is a secret: it goes to the chosen server and nowhere else.
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func (Ntfy) Send(ctx context.Context, to Target, m Message) error {
	body := map[string]any{"topic": to.Topic, "title": m.Title, "message": m.Body, "priority": m.Priority}
	if m.Tag != "" {
		body["tags"] = []string{m.Tag}
	}
	if m.Click != "" {
		body["click"] = m.Click
	}
	if m.Seq != "" {
		body["sequence_id"] = m.Seq
	}
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	return do(ctx, http.MethodPost, to.URL, bytes.NewReader(b))
}

func (Ntfy) Clear(ctx context.Context, to Target, seq string) error {
	return do(ctx, http.MethodPut, to.URL+"/"+url.PathEscape(to.Topic)+"/"+url.PathEscape(seq)+"/clear", nil)
}

func do(ctx context.Context, method, u string, body io.Reader) error {
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "tofu")
	res, err := client.Do(req)
	if err != nil {
		// The error names the URL, which can contain the topic.
		if ue, ok := err.(*url.Error); ok {
			err = ue.Err
		}
		return fmt.Errorf("can't reach the ntfy server: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode/100 == 2 {
		return nil
	}
	var e struct{ Error string }
	json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&e)
	if e.Error == "" {
		e.Error = "not accepted"
	}
	return fmt.Errorf("the ntfy server answered %d: %s", res.StatusCode, e.Error)
}
