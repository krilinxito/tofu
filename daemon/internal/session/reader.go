package session

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/krilinxito/tofu/daemon/internal/agent"
	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/settings"
	"github.com/krilinxito/tofu/daemon/internal/store"
	"github.com/krilinxito/tofu/daemon/internal/transcript"
)

// --- transcript ---

const (
	defaultItems = 60
	maxItems     = 400
	// MaxTranscriptWait bounds a long poll.
	MaxTranscriptWait = 25 * time.Second
)

var transcriptPoll = 250 * time.Millisecond

// TranscriptQuery selects a page of a conversation. With neither Before nor
// After it is the most recent one.
type TranscriptQuery struct {
	Sub          string // a subagent's id, "" = the agent itself
	Conversation string // what Before and After refer to
	Before       int64  // < 0 = unset
	After        int64  // < 0 = unset
	Limit        int
	Wait         time.Duration // how long to wait for something after After
	Past         string        // an earlier conversation of the agent, by id
}

// TranscriptPage is a page plus the conversation it belongs to. Reset means
// the agent moved to another conversation, so the client starts over.
type TranscriptPage struct {
	transcript.Page
	Conversation string `json:"conversation"`
	Reset        bool   `json:"reset"`
	// Progress is where the conversation stands now; not in older pages.
	Progress *agent.Progress `json:"progress,omitempty"`
}

// Transcript reads a page of what an agent (or its subagent) said and did.
func (r *Registry) Transcript(ctx context.Context, sessionRef, agentRef string, q TranscriptQuery) (TranscriptPage, error) {
	if q.Limit <= 0 {
		q.Limit = defaultItems
	}
	q.Limit = min(q.Limit, maxItems)
	deadline := time.Now().Add(min(q.Wait, MaxTranscriptWait))
	for {
		a, err := r.Agent(ctx, sessionRef, agentRef)
		if err != nil {
			return TranscriptPage{}, err
		}
		src, conv, err := r.source(ctx, a, q.Sub)
		if q.Past != "" {
			conv = q.Past
			src, err = r.pastConversation(ctx, a, q.Past)
		}
		if err != nil {
			return TranscriptPage{}, err
		}
		p := TranscriptPage{Conversation: conv, Page: transcript.Page{Items: []agent.Item{}}}
		if conv != "" {
			if p, err = readPage(src, conv, q); err != nil {
				return p, err
			}
			if q.After >= 0 && !p.Reset {
				q.After = p.End // lines without items needn't be read again
			}
		}
		if len(p.Items) > 0 || p.Reset || q.After < 0 || !time.Now().Before(deadline) {
			if conv != "" && (q.Before < 0 || p.Reset) {
				if now, err := r.progress.Of(src); err == nil {
					p.Progress = &now
				}
			}
			return p, nil
		}
		select {
		case <-ctx.Done():
			return p, ctx.Err()
		case <-time.After(transcriptPoll):
		}
	}
}

func readPage(src transcript.Source, conv string, q TranscriptQuery) (TranscriptPage, error) {
	out := TranscriptPage{Conversation: conv}
	var err error
	if q.After >= 0 {
		size, serr := transcript.Size(src.Path)
		if serr != nil {
			return out, serr
		}
		if conv == q.Conversation && size >= q.After {
			out.Page, err = transcript.After(src, q.After)
			return out.filled(), err
		}
	}
	// Another conversation, or a file that was replaced: start over.
	end := q.Before
	if conv != q.Conversation {
		end, out.Reset = -1, q.Conversation != "" || q.After >= 0
	} else if q.After >= 0 {
		end, out.Reset = -1, true
	}
	out.Page, err = transcript.Before(src, end, q.Limit)
	return out.filled(), err
}

func (p TranscriptPage) filled() TranscriptPage {
	if p.Items == nil {
		p.Items = []agent.Item{}
	}
	return p
}

// Image returns an image of a conversation: the n-th of an item.
func (r *Registry) Image(ctx context.Context, sessionRef, agentRef, sub, conversation, item string, n int) (mime string, data []byte, err error) {
	a, err := r.Agent(ctx, sessionRef, agentRef)
	if err != nil {
		return "", nil, err
	}
	src, conv, err := r.source(ctx, a, sub)
	if err != nil {
		return "", nil, err
	}
	if conv == "" || conv != conversation {
		if sub != "" {
			return "", nil, fmt.Errorf("%w: the agent is in another conversation", errs.NotFound)
		}
		if src, err = r.pastConversation(ctx, a, conversation); err != nil {
			return "", nil, err
		}
	}
	return r.d.Transcripts.Image(src, item, n)
}

// source finds the file to read. conv is "" while there isn't one yet.
func (r *Registry) source(ctx context.Context, a store.Agent, sub string) (src transcript.Source, conv string, err error) {
	src = transcript.Source{Path: a.Transcript, Kind: a.Kind, Opts: agent.LineOpts{Cwd: a.Cwd}}
	conv = a.Conversation
	if sub != "" {
		x, err := r.d.Store.GetSubagent(ctx, a.ID, sub)
		if errors.Is(err, store.ErrNotFound) {
			return src, "", fmt.Errorf("%w: subagent %s", errs.NotFound, sub)
		} else if err != nil {
			return src, "", err
		}
		src.Path, src.Opts.Sub, conv = x.Transcript, true, sub
		if a.Kind == "agy" {
			src.Path = agent.AgySubTranscript(a.Transcript, sub)
		}
	}
	if src.Path == "" {
		return src, "", nil
	}
	if err := r.d.Transcripts.Check(src.Path); errors.Is(err, errs.NotFound) && a.EndedAt == 0 {
		return src, "", nil // Claude creates it with the first message
	} else if err != nil {
		return src, "", err
	}
	return src, conv, nil
}

// --- typing ---

const (
	maxMessage = 20_000
	// typeChunk stays below the size from which Claude takes a burst of text
	// for a paste; it marks pastes as "not the user's own words" (ADR 0008).
	typeChunk = 500
)

var (
	enterDelay  = 120 * time.Millisecond // so Enter isn't taken as part of the text
	screenPoll  = 60 * time.Millisecond
	trustSteady = 600 * time.Millisecond  // the trust dialog is redrawn as the agent starts
	screenWait  = 1500 * time.Millisecond // for a key to show its effect
	answerDelay = 250 * time.Millisecond  // for the next dialog to appear
)

func (r *Registry) typingLock(agentID string) func() {
	m, _ := r.typing.LoadOrStore(agentID, &sync.Mutex{})
	m.(*sync.Mutex).Lock()
	return m.(*sync.Mutex).Unlock
}

// Input types a message into an agent, then presses Enter if submit. It is
// refused while the agent shows a dialog, which would take the keys as an
// answer.
func (r *Registry) Input(ctx context.Context, sessionRef, agentRef, text string, submit bool) error {
	return r.inputInternal(ctx, sessionRef, agentRef, text, submit, true)
}

func (r *Registry) inputInternal(ctx context.Context, sessionRef, agentRef, text string, submit, fromUser bool) (err error) {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	if len(text) > maxMessage {
		return fmt.Errorf("%w: the message is too long (%d characters at most)", errs.BadRequest, maxMessage)
	}
	if strings.ContainsFunc(text, func(c rune) bool { return c < ' ' && c != '\n' && c != '\t' || c == 0x7f }) {
		return fmt.Errorf("%w: control characters are not allowed", errs.BadRequest)
	}
	a, err := r.liveAgent(ctx, sessionRef, agentRef)
	if err != nil {
		return err
	}
	if err := r.refused(ctx, a); err != nil {
		return err
	}
	if fromUser {
		r.mu.Lock()
		now := r.d.Now().Unix()
		if r.lastUserAt == nil {
			r.lastUserAt = map[string]int64{}
		}
		r.lastUserAt[a.SessionID] = now
		if r.resurfaceSessionLocked(ctx, a.SessionID, true) {
			r.publish(ctx, EventUpdated, a.SessionID)
		}
		r.mu.Unlock()
	}
	rawText := text
	if submit && isClear(a, text) {
		if isACP(a) {
			return r.clearACP(ctx, a)
		}
		defer func() {
			if err == nil {
				err = r.forgetsRole(ctx, a)
			}
		}()
	} else if submit {
		var told bool
		if text, told = r.withIdentity(ctx, a, text); told {
			r.told.Store(a.ID, r.d.Now())
			defer func() {
				if err == nil {
					err = r.d.Store.Briefed(ctx, a.ID, a.Conversation)
				}
			}()
		}
	}
	if isACP(a) {
		return r.inputACP(ctx, a, text, rawText, submit)
	}
	defer r.typingLock(a.ID)()
	newline := "Enter"
	if a.Kind != "shell" {
		newline = "C-j" // a line break inside the message
		if _, open, err := r.prompt(ctx, a); err != nil {
			return err
		} else if open {
			return fmt.Errorf("%w: the agent is waiting for an answer", errs.Conflict)
		}
		if submit && !isClear(a, rawText) {
			r.captureTurnCheckpoint(ctx, a, rawText)
		}
		// Enter right after "@file" would pick a suggestion instead.
		if words := strings.Fields(text); submit && len(words) > 0 && strings.Contains(words[len(words)-1], "@") {
			text += " "
		}
	}
	for i, line := range strings.Split(text, "\n") {
		if i > 0 {
			if err := r.d.Mux.SendKeys(ctx, a.MuxSession, newline); err != nil {
				return err
			}
		}
		if err := r.typeText(ctx, a, line); err != nil {
			return err
		}
	}
	if !submit {
		return nil
	}
	time.Sleep(enterDelay)
	return r.d.Mux.SendKeys(ctx, a.MuxSession, "Enter")
}

// agyInput replaces characters agy 1.5.30 drops from its input box, which
// phone keyboards like to insert, with the closest ones it keeps.
var agyInput = strings.NewReplacer("“", `"`, "”", `"`, "‘", "'", "’", "'", "—", "-", "–", "-", "…", "...", "•", "-", "→", "->", "€", "EUR")

func (r *Registry) typeText(ctx context.Context, a store.Agent, line string) error {
	if a.Kind == "agy" {
		line = agyInput.Replace(line)
	}
	for len(line) > 0 {
		n := min(typeChunk, len(line))
		for n < len(line) && !utf8.RuneStart(line[n]) {
			n--
		}
		if err := r.d.Mux.SendText(ctx, a.MuxSession, line[:n]); err != nil {
			return err
		}
		line = line[n:]
	}
	return nil
}

// --- dialogs ---

func (r *Registry) prompt(ctx context.Context, a store.Agent) (agent.Prompt, bool, error) {
	if a.Kind == "shell" {
		return agent.Prompt{}, false, nil
	}
	if a.Runtime == settings.RuntimeACP {
		p, ok := r.promptACP(a)
		return p, ok, nil
	}
	screen, err := r.d.Mux.Capture(ctx, a.MuxSession, 0)
	if err != nil {
		return agent.Prompt{}, false, err
	}
	p, ok := agent.ParsePrompt(screen)
	return p, ok, nil
}

// Prompt returns the question an agent shows right now, nil if none.
func (r *Registry) Prompt(ctx context.Context, sessionRef, agentRef string) (*agent.Prompt, error) {
	a, err := r.liveAgent(ctx, sessionRef, agentRef)
	if err != nil {
		return nil, err
	}
	p, ok, err := r.prompt(ctx, a)
	if err != nil || !ok {
		return nil, err
	}
	return &p, nil
}

// Answer is the user's choice in a dialog.
type Answer struct {
	ID     string `json:"id"`     // Prompt.ID the user saw
	Option int    `json:"option"` // index into its options
	Text   string `json:"text"`   // for options that take text
	Submit bool   `json:"submit"` // done choosing checkboxes (Prompt.Submit)
	Cancel bool   `json:"cancel"` // Escape instead of choosing
	// steady is how long the cursor must stay on the option before Enter.
	steady time.Duration
}

var errDialogChanged = fmt.Errorf("%w: the question changed; look again", errs.Conflict)

// Answer chooses an option the way the user would: arrow keys to it, then
// Enter. Nothing is confirmed unless the screen still shows the dialog the
// user saw, with the cursor on their choice. It returns the dialog that
// follows, if there is one.
func (r *Registry) Answer(ctx context.Context, sessionRef, agentRef string, ans Answer) (*agent.Prompt, error) {
	a, err := r.liveAgent(ctx, sessionRef, agentRef)
	if err != nil {
		return nil, err
	}
	next, err := r.answer(ctx, a, ans)
	if err == nil && next == nil && a.Runtime != settings.RuntimeACP {
		r.answered(context.WithoutCancel(ctx), a.ID)
	}
	return next, err
}

func (r *Registry) answer(ctx context.Context, a store.Agent, ans Answer) (*agent.Prompt, error) {
	if err := r.refused(ctx, a); err != nil && !ans.Cancel {
		return nil, err
	}
	if a.Runtime == settings.RuntimeACP {
		return r.answerACP(ctx, a, ans)
	}
	defer r.typingLock(a.ID)()
	p, ok, err := r.prompt(ctx, a)
	if err != nil {
		return nil, err
	}
	if !ok || p.ID != ans.ID {
		return nil, errDialogChanged
	}
	if ans.Cancel {
		if err := r.d.Mux.SendKeys(ctx, a.MuxSession, "Escape"); err != nil {
			return nil, err
		}
		return r.nextPrompt(ctx, a, p.ID)
	}
	if ans.Submit {
		if p.Submit == "" {
			return nil, fmt.Errorf("%w: nothing to submit", errs.BadRequest)
		}
		if err := r.moveTo(ctx, a, p, 0); err != nil {
			return nil, err
		}
		if err := r.d.Mux.SendKeys(ctx, a.MuxSession, "Enter"); err != nil {
			return nil, err
		}
		return r.nextPrompt(ctx, a, p.ID)
	}
	if ans.Option < 0 || ans.Option >= len(p.Options) {
		return nil, fmt.Errorf("%w: no such option", errs.BadRequest)
	}
	opt := p.Options[ans.Option]
	text := strings.Join(strings.Fields(ans.Text), " ")
	if opt.Input && text == "" {
		return nil, fmt.Errorf("%w: this option needs a text", errs.BadRequest)
	}
	if err := r.moveTo(ctx, a, p, ans.Option); err != nil {
		return nil, err
	}
	if err := r.holdOn(ctx, a, p, ans.Option, ans.steady); err != nil {
		return nil, err
	}
	switch {
	case opt.Input:
		err = r.answerText(ctx, a, p, text)
	case opt.Check:
		err = r.d.Mux.SendKeys(ctx, a.MuxSession, "Space")
	default:
		err = r.d.Mux.SendKeys(ctx, a.MuxSession, "Enter")
	}
	if err != nil {
		return nil, err
	}
	return r.nextPrompt(ctx, a, p.ID)
}

// moveTo puts the cursor on an option and waits until the screen shows it.
func (r *Registry) moveTo(ctx context.Context, a store.Agent, p agent.Prompt, option int) error {
	key, n := "Down", option-p.Cursor
	if n < 0 {
		key, n = "Up", -n
	}
	for ; n > 0; n-- {
		if err := r.d.Mux.SendKeys(ctx, a.MuxSession, key); err != nil {
			return err
		}
	}
	for deadline := time.Now().Add(screenWait); ; time.Sleep(screenPoll) {
		now, ok, err := r.prompt(ctx, a)
		switch {
		case err != nil:
			return err
		case !ok || now.ID != p.ID:
			return errDialogChanged
		case now.Cursor == option:
			return nil
		case time.Now().After(deadline):
			return fmt.Errorf("%w: couldn't select that option; use the terminal", errs.Conflict)
		}
	}
}

// holdOn waits until the cursor stayed on an option for a while, moving it
// back if the dialog is drawn anew: Claude does so while it starts, with the
// cursor on "No, exit" again (ADR 0047).
func (r *Registry) holdOn(ctx context.Context, a store.Agent, p agent.Prompt, option int, steady time.Duration) error {
	since := time.Now()
	for deadline := since.Add(steady + 2*screenWait); time.Since(since) < steady; time.Sleep(screenPoll) {
		now, ok, err := r.prompt(ctx, a)
		switch {
		case err != nil:
			return err
		case !ok:
			since = time.Now() // between two drawings
		case now.ID != p.ID:
			return errDialogChanged
		case now.Cursor != option:
			if err := r.moveTo(ctx, a, now, option); err != nil {
				return err
			}
			since = time.Now()
		}
		if time.Now().After(deadline) {
			return errDialogChanged
		}
	}
	return nil
}

// answerText fills in an option that takes free text. Claude types into the
// option itself; agy opens a field with Enter.
func (r *Registry) answerText(ctx context.Context, a store.Agent, p agent.Prompt, text string) error {
	if a.Kind == "agy" {
		if err := r.d.Mux.SendKeys(ctx, a.MuxSession, "Enter"); err != nil {
			return err
		}
		time.Sleep(answerDelay)
	}
	if err := r.typeText(ctx, a, text); err != nil {
		return err
	}
	if a.Kind == "claude" && p.Multi {
		return nil // one of several answers; the user goes on with "Next"
	}
	time.Sleep(enterDelay)
	return r.d.Mux.SendKeys(ctx, a.MuxSession, "Enter")
}

// nextPrompt waits for the dialog to react and returns what it shows then.
func (r *Registry) nextPrompt(ctx context.Context, a store.Agent, old string) (*agent.Prompt, error) {
	for deadline := time.Now().Add(screenWait); ; {
		time.Sleep(screenPoll)
		p, ok, err := r.prompt(ctx, a)
		if err != nil {
			return nil, nil // the answer was given; e.g. "No, exit" ended the agent
		}
		if ok && p.ID != old {
			return &p, nil
		}
		if !ok {
			// Between two questions the screen can be without one.
			time.Sleep(answerDelay)
			if p, ok, err = r.prompt(ctx, a); err == nil && ok {
				return &p, nil
			}
			return nil, nil
		}
		if time.Now().After(deadline) {
			return &p, nil
		}
	}
}
