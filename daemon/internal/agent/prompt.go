package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Prompt is a question an agent shows in its terminal: a permission, a plan
// to approve, a multiple choice. No payload or transcript has the options it
// offers, so they are read from the screen (ADR 0008).
type Prompt struct {
	// ID changes whenever the dialog does, so an answer can't land on
	// another question than the one the user saw.
	ID      string   `json:"id"`
	Title   string   `json:"title,omitempty"` // the question itself
	Body    string   `json:"body,omitempty"`  // what comes before it, e.g. the command
	Multi   bool     `json:"multi"`           // options are checkboxes
	Options []Option `json:"options"`
	// Submit is what Enter does from a checkbox, in menus without a button
	// for it (agy).
	Submit string `json:"submit,omitempty"`
	Cursor int    `json:"-"` // index of the highlighted option
}

type Option struct {
	Label   string `json:"label"`
	Detail  string `json:"detail,omitempty"`
	Check   bool   `json:"check,omitempty"` // a checkbox: choosing it toggles
	Checked bool   `json:"checked,omitempty"`
	Input   bool   `json:"input,omitempty"` // takes free text
}

var (
	// Both agents draw dialogs below a rule that starts in the first column;
	// rules inside a dialog are indented.
	dialogRule = regexp.MustCompile(`^[─▔]{20,}\s*$`)
	innerRule  = regexp.MustCompile(`^\s*[─▔╌]{10,}\s*$`)
	// The last line of a dialog lists its keys.
	dialogKeys = regexp.MustCompile(`(?i)(?:↑/↓|\b(?:enter|space|tab)\b) .*\b(?:navigate|confirm|select|cancel|amend|toggle|skip|back|save)\b|\besc to cancel$`)
	cursorLine = regexp.MustCompile(`^(\s*)([❯>])\s+\S`)
	numbered   = regexp.MustCompile(`^(\s*)([❯>▸])?(\s*)(\d{1,2})\.\s+(\[[^\]]?\]\s+)?(\S.*)$`)
	enterKey   = regexp.MustCompile(`\benter (?:to )?([A-Za-z][A-Za-z ]*[a-z])`)
	quoteBar   = regexp.MustCompile(`^\s*│ ?`)
	columns    = regexp.MustCompile(`\s{2,}`)
	// The row of tabs above Claude's questions.
	askTabs  = regexp.MustCompile(`^Ask(?:  | · )`)
	freeText = regexp.MustCompile(`^(?:Type something else|Write-in|Tell Claude what to change)`)
)

// ParsePrompt finds the dialog on an agent's screen, if it shows one.
func ParsePrompt(screen string) (Prompt, bool) {
	lines := strings.Split(strings.ReplaceAll(screen, "\r", ""), "\n")
	width, start := 0, 0
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " ")
		if dialogRule.MatchString(l) {
			start, width = i+1, max(width, utf8.RuneCountInString(lines[i]))
		}
	}
	lines = lines[start:]
	// The menu is the last cursor with a line of keys somewhere below it.
	cur, end := -1, -1
	for i, l := range lines {
		switch {
		case cursorLine.MatchString(l):
			cur, end = i, -1
		case cur >= 0 && end < 0 && dialogKeys.MatchString(l):
			end = i
		}
	}
	if end < 0 {
		return Prompt{}, false
	}
	keys := lines[end]
	lines = lines[:end]
	if width == 0 {
		for _, l := range lines {
			width = max(width, utf8.RuneCountInString(l))
		}
	}
	p := Prompt{Cursor: -1}
	first := p.options(lines, cur, width)
	if len(p.Options) < 2 || p.Cursor < 0 {
		return Prompt{}, false
	}
	p.Title, p.Body = question(lines[:first])
	p.ID = p.hash()
	if p.Multi && !p.hasButton() {
		p.Submit = "Submit"
		if m := enterKey.FindStringSubmatch(keys); m != nil && p.Options[p.Cursor].Check {
			p.Submit = m[1]
		}
	}
	return p, true
}

// options reads the menu and returns the line it starts at.
func (p *Prompt) options(lines []string, cur, width int) int {
	// The menu starts at the last "1." from which the numbers reach the
	// cursor; a numbered list in the text before it doesn't count.
	for i := cur; i >= 0; i-- {
		if m := numbered.FindStringSubmatch(lines[i]); m != nil && m[4] == "1" {
			p.numbered(lines[i:], width)
			if p.Cursor >= 0 {
				return i
			}
			break
		}
	}
	p.Options, p.Multi = nil, false
	return p.plain(lines, cur)
}

func (p *Prompt) numbered(lines []string, width int) {
	want, label, gap := 1, 0, false
	for i, l := range lines {
		m := numbered.FindStringSubmatch(l)
		if m != nil && m[4] == strconv.Itoa(want) {
			o := option(m[6])
			o.Check = m[5] != ""
			if o.Check {
				o.Checked = strings.TrimSpace(strings.Trim(strings.TrimSpace(m[5]), "[]")) != ""
				p.Multi = true
			}
			label = column(l, m[6])
			p.add(o, isCursor(m[2]))
			want, gap = want+1, false
			continue
		}
		if l == "" {
			gap = true
			continue
		}
		if len(p.Options) == 0 {
			return
		}
		// Claude puts buttons such as "Next" under the checkboxes.
		text := strings.TrimSpace(l)
		mark := cursorLine.FindStringSubmatch(l)
		bare := strings.TrimSpace(strings.TrimLeft(text, "❯>▸ "))
		last := &p.Options[len(p.Options)-1]
		button := p.Multi && last.Check && column(l, bare) < label || p.Multi && !last.Check && mark != nil
		switch {
		case button || strings.HasPrefix(text, "▸"):
			p.markInput()
			p.add(Option{Label: bare}, mark != nil)
		case gap:
			return // text after the menu
		case last.Detail == "" && wrapped(lines[i-1], text, width):
			last.Label += " " + text
		case last.Detail != "" && wrapped(lines[i-1], text, width):
			last.Detail += " " + text
		case last.Detail != "":
			last.Detail += "\n" + text
		default:
			last.Detail = text
		}
	}
}

// markInput flags Claude's last checkbox, where the user can type an answer
// of their own: once typed, it no longer has its telling label.
func (p *Prompt) markInput() {
	for _, o := range p.Options {
		if o.Input || !o.Check {
			return
		}
	}
	p.Options[len(p.Options)-1].Input = true
}

// option splits a label from a description in a second column.
func option(text string) Option {
	parts := columns.Split(strings.TrimSpace(text), 2)
	o := Option{Label: parts[0], Input: freeText.MatchString(text)}
	if len(parts) > 1 {
		o.Detail = parts[1]
	}
	return o
}

// column is where text starts in line, in characters.
func column(line, text string) int {
	return utf8.RuneCountInString(line[:max(strings.Index(line, text), 0)])
}

// plain reads a menu without numbers: the lines around the cursor whose text
// starts in the same column.
func (p *Prompt) plain(lines []string, cur int) int {
	m := cursorLine.FindStringSubmatch(lines[cur])
	col := utf8.RuneCountInString(m[1]) + 2
	at := func(i int) bool {
		if i < 0 || i >= len(lines) || lines[i] == "" {
			return false
		}
		r := []rune(lines[i])
		return i == cur || (len(r) > col && strings.TrimSpace(string(r[:col])) == "" && r[col] != ' ')
	}
	first := cur
	for at(first - 1) {
		first--
	}
	for i := first; at(i); i++ {
		p.add(option(string([]rune(lines[i])[col:])), i == cur)
	}
	return first
}

func (p *Prompt) hasButton() bool {
	for _, o := range p.Options {
		if !o.Check && !o.Input {
			return true
		}
	}
	return false
}

func (p *Prompt) add(o Option, cursor bool) {
	if cursor {
		p.Cursor = len(p.Options)
	}
	p.Options = append(p.Options, o)
}

func isCursor(s string) bool { return s == "❯" || s == ">" }

// wrapped reports whether next continues prev because it didn't fit.
func wrapped(prev, next string, width int) bool {
	word, _, _ := strings.Cut(next, " ")
	return utf8.RuneCountInString(prev)+1+utf8.RuneCountInString(word) > width-4
}

// question splits what comes before the menu: the last paragraph that ends
// in a question mark is the title, the rest is the body.
func question(lines []string) (title, body string) {
	var paras [][]string
	fresh := true
	for _, l := range lines {
		text := strings.TrimSpace(quoteBar.ReplaceAllString(l, ""))
		if text == "" || innerRule.MatchString(l) || askTabs.MatchString(text) {
			fresh = true
			continue
		}
		if fresh {
			paras = append(paras, nil)
		}
		fresh = false
		paras[len(paras)-1] = append(paras[len(paras)-1], text)
	}
	asks := -1
	for i, x := range paras {
		if strings.HasSuffix(x[len(x)-1], "?") {
			asks = i
		}
	}
	var b []string
	for i, x := range paras {
		if i == asks {
			title = strings.Join(x, " ")
		} else {
			b = append(b, strings.Join(x, "\n"))
		}
	}
	return title, strings.Join(b, "\n\n")
}

func (p Prompt) hash() string {
	b, _ := json.Marshal([]any{p.Title, p.Body, p.Options})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}

// IsTrustFolderPrompt strictly identifies an agent CLI's startup "Do you trust
// this folder/workspace?" dialog (claude / agy) and returns the index of the
// affirmative trust option. It never matches tool/command/edit permissions or
// multi-choice questions.
func IsTrustFolderPrompt(p Prompt) (int, bool) {
	if p.Multi || len(p.Options) < 2 {
		return -1, false
	}
	text := strings.ToLower(p.Title + "\n" + p.Body)
	if !strings.Contains(text, "trust") {
		return -1, false
	}
	hasTarget := strings.Contains(text, "folder") ||
		strings.Contains(text, "workspace") ||
		strings.Contains(text, "directory") ||
		strings.Contains(text, "project")
	if !hasTarget {
		return -1, false
	}
	// Refuse anything that looks like a tool/command/edit permission dialog.
	for _, reject := range []string{"run this command", "make this edit", "allow access to", "always allow"} {
		if strings.Contains(text, reject) {
			return -1, false
		}
	}
	confirmIdx := -1
	hasReject := false
	for i, o := range p.Options {
		if o.Check || o.Input {
			return -1, false
		}
		l := strings.ToLower(strings.TrimSpace(o.Label))
		if strings.HasPrefix(l, "no") || strings.Contains(l, "exit") || strings.Contains(l, "cancel") || strings.Contains(l, "don't trust") || strings.Contains(l, "do not trust") {
			hasReject = true
			continue
		}
		isAffirmative := (strings.HasPrefix(l, "yes") && (strings.Contains(l, "trust") || strings.Contains(l, "proceed"))) ||
			strings.HasPrefix(l, "trust ") || l == "trust"
		if isAffirmative && confirmIdx < 0 {
			confirmIdx = i
		}
	}
	if confirmIdx < 0 || !hasReject {
		return -1, false
	}
	return confirmIdx, true
}
