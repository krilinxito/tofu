package agent

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// Item kinds of a conversation, as the reader view shows it (DESIGN §9.6).
const (
	ItemUser     = "user"     // what the user said
	ItemText     = "text"     // what the agent said (markdown)
	ItemThinking = "thinking" // reasoning, when the agent records it
	ItemTool     = "tool"     // a tool call
	ItemResult   = "result"   // what a tool call returned
	ItemNote     = "note"     // anything else worth a line
)

// Item is one entry of a conversation. Calls and results are separate items
// joined by Ref, because the result is written (much) later.
type Item struct {
	ID     string `json:"id"` // set by the transcript reader
	Kind   string `json:"kind"`
	At     int64  `json:"at,omitempty"` // unix ms
	Text   string `json:"text,omitempty"`
	Cut    bool   `json:"cut,omitempty"`    // Text was shortened
	Images int    `json:"images,omitempty"` // how many images it has (see Image)
	Files  int    `json:"files,omitempty"`  // attachments that can't be shown, e.g. PDFs
	Ref    string `json:"ref,omitempty"`    // tool call id
	Error  bool   `json:"error,omitempty"`
	Tool   *Tool  `json:"tool,omitempty"`

	pics []fields
}

// Tool describes a call in the same terms for every agent.
type Tool struct {
	Name      string     `json:"name"` // the agent's own name for it
	Kind      string     `json:"kind"` // run | read | edit | write | search | web | agent | ask | plan | steps | internal | other
	Title     string     `json:"title,omitempty"`
	Detail    string     `json:"detail,omitempty"`
	Edits     []Edit     `json:"edits,omitempty"`
	Questions []Question `json:"questions,omitempty"`
	Steps     []Step     `json:"-"` // shown through Progress
}

type Edit struct {
	Old string `json:"old"`
	New string `json:"new"`
}

type Question struct {
	Text    string   `json:"text"`
	Options []string `json:"options"`
}

type Step struct {
	ID    string `json:"-"` // Claude's task number
	Title string `json:"title"`
	State string `json:"state"` // pending | in_progress | completed
}

// LineOpts is what a line alone doesn't say.
type LineOpts struct {
	Cwd string // paths below it are shown relative
	Sub bool   // the transcript belongs to a subagent
}

// ParseLine turns one transcript line into items. The formats are
// undocumented, so anything unknown is skipped, never an error.
func ParseLine(kind string, line []byte, o LineOpts) []Item {
	if isACPLine(line) {
		return parseACPLine(line)
	}
	f, err := parseFields(line)
	if err != nil {
		return nil
	}
	switch kind {
	case "claude":
		return claudeLine(f, o)
	case "agy":
		return agyLine(f, o)
	}
	return nil
}

// Size limits per field. A phone shows this; the terminal has the rest.
const (
	maxText   = 100_000
	maxDetail = 8_000
	maxResult = 6_000
)

// clip shortens s to about max bytes, on a character boundary.
func clip(s string, max int) (string, bool) {
	if len(s) <= max {
		return s, false
	}
	for max > 0 && !utf8.RuneStart(s[max]) {
		max--
	}
	return s[:max], true
}

// clipMiddle keeps both ends: errors are usually at the bottom.
func clipMiddle(s string, max int) (string, bool) {
	if len(s) <= max {
		return s, false
	}
	head, _ := clip(s, max/2)
	i := len(s) - max/2
	for i < len(s) && !utf8.RuneStart(s[i]) {
		i++
	}
	return fmt.Sprintf("%s\n… %d characters hidden …\n%s", head, i-len(head), s[i:]), true
}

func textItem(kind, text string, at int64) Item {
	text, cut := clip(strings.TrimSpace(text), maxText)
	return Item{Kind: kind, Text: text, Cut: cut, At: at}
}

func resultItem(ref, text string, isErr bool, at int64) Item {
	text, cut := clipMiddle(strings.Trim(stripANSI(text), "\r\n"), maxResult)
	return Item{Kind: ItemResult, Ref: ref, Text: text, Cut: cut, Error: isErr, At: at}
}

// refused replaces the instructions an agent gets when the user says no.
const refused = "You said no"

func millis(rfc3339 string) int64 {
	t, err := time.Parse(time.RFC3339, rfc3339)
	if err != nil {
		return 0
	}
	return t.UnixMilli()
}

var ansi = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)

func stripANSI(s string) string {
	if strings.IndexByte(s, 0x1b) < 0 {
		return s
	}
	return ansi.ReplaceAllString(s, "")
}

// rel shortens a path below cwd. Agents write paths with either slash.
func (o LineOpts) rel(p string) string {
	slash := func(s string) string { return strings.TrimSuffix(strings.ReplaceAll(s, `\`, "/"), "/") }
	dir, path := slash(o.Cwd), slash(p)
	if dir == "" || len(path) <= len(dir) || path[len(dir)] != '/' || !strings.EqualFold(path[:len(dir)], dir) {
		return p
	}
	return path[len(dir)+1:]
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	s, cut := clip(strings.TrimSpace(s), 200)
	if cut {
		s += "…"
	}
	return s
}

func detail(s string) string {
	s, cut := clip(s, maxDetail)
	if cut {
		s += "\n…"
	}
	return s
}

// otherTool describes a call of a tool Tofu doesn't know: the first telling
// argument as its title, all of them as the detail.
func otherTool(name string, in fields) *Tool {
	t := &Tool{Name: name, Kind: "other"}
	for _, k := range []string{"description", "toolSummary", "title", "query", "prompt", "message", "Message", "name", "path", "url", "Action", "action"} {
		if v := in.str(k); v != "" {
			t.Title = firstLine(v)
			break
		}
	}
	if len(in) > 0 {
		if b, err := json.MarshalIndent(in, "", "  "); err == nil {
			t.Detail = detail(string(b))
		}
	}
	return t
}
