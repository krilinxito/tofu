package agent

import (
	"encoding/json"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// ACPRecord is one append-only JSONL entry written by Tofu's ACP runtime
// (ADR 0037). Keeping it self-contained lets transcript.Before/After,
// transcript.Progress, and usage.File read ACP agents identically to claude/agy.
type ACPRecord struct {
	TofuACP    int       `json:"tofu_acp"`
	At         int64     `json:"at,omitempty"`
	Item       *Item     `json:"item,omitempty"`
	ImagePaths []string  `json:"image_paths,omitempty"`
	Plan       []Step    `json:"plan,omitempty"`
	Usage      *ACPUsage `json:"usage,omitempty"`
}

// ACPUsage records one model turn's token consumption for usage accounting.
type ACPUsage struct {
	ID         string `json:"id"`
	Pool       string `json:"pool"`
	Input      int64  `json:"input"`
	Output     int64  `json:"output"`
	CacheRead  int64  `json:"cache_read"`
	CacheWrite int64  `json:"cache_write"`
}

func isACPLine(line []byte) bool {
	return len(line) > 0 && strings.Contains(string(line[:min(len(line), 64)]), `"tofu_acp"`)
}

func parseACPLine(line []byte) []Item {
	var rec ACPRecord
	if json.Unmarshal(line, &rec) != nil || rec.TofuACP == 0 || rec.Item == nil {
		return nil
	}
	it := *rec.Item
	if it.At == 0 {
		it.At = rec.At
	}
	if len(rec.ImagePaths) > 0 {
		it.Images = 0
		for _, p := range rec.ImagePaths {
			mime := imageMimeFromExt(p)
			if mime == "" {
				continue
			}
			rawURI, err := json.Marshal(p)
			if err != nil {
				continue
			}
			it.attach(mime, fields{"uri": rawURI})
		}
	}
	return []Item{it}
}

func imageMimeFromExt(p string) string {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	default:
		return ""
	}
}

func parseACPUsage(line []byte) (Call, bool) {
	var rec ACPRecord
	if json.Unmarshal(line, &rec) != nil || rec.TofuACP == 0 || rec.Usage == nil {
		return Call{}, false
	}
	u := rec.Usage
	t := Tokens{
		Input:      u.Input,
		Output:     u.Output,
		CacheRead:  u.CacheRead,
		CacheWrite: u.CacheWrite,
	}
	if t.Total() <= 0 {
		return Call{}, false
	}
	var at time.Time
	if rec.At > 0 {
		at = time.UnixMilli(rec.At)
	}
	return Call{ID: u.ID, Pool: u.Pool, At: at, Tokens: t}, true
}

func (p *Progress) readACP(line []byte) {
	var rec ACPRecord
	if json.Unmarshal(line, &rec) != nil || rec.TofuACP == 0 {
		return
	}
	if rec.Item != nil && rec.Item.Kind == ItemUser && p.stepsDone() {
		p.Steps = nil
	}
	if len(rec.Plan) > 0 {
		p.Steps = append([]Step(nil), rec.Plan...)
	}
}

// ParseAgyUsageJSON parses the stdout of `agy usage --json` into Quota buckets
// (ADR 0037). Tolerates missing or unknown fields.
func ParseAgyUsageJSON(raw []byte) []Quota {
	var doc struct {
		Command struct {
			Data struct {
				Groups []struct {
					Buckets []struct {
						ID                string   `json:"id"`
						Window            string   `json:"window"`
						RemainingFraction *float64 `json:"remaining_fraction"`
						ResetTime         string   `json:"reset_time"`
					} `json:"buckets"`
				} `json:"groups"`
			} `json:"data"`
		} `json:"command"`
	}
	if json.Unmarshal(raw, &doc) != nil {
		return nil
	}
	var out []Quota
	for _, g := range doc.Command.Data.Groups {
		for _, b := range g.Buckets {
			if b.RemainingFraction == nil {
				continue
			}
			group, w, ok := strings.Cut(b.ID, "-")
			if !ok || group == "" {
				continue
			}
			window := w
			if window == "" {
				window = b.Window
			}
			switch window {
			case "5h":
				window = Window5h
			case "weekly", "week":
				window = WindowWeek
			default:
				continue
			}
			left := min(max(*b.RemainingFraction, 0), 1)
			q := Quota{Pool: "agy-" + group, Window: window, Used: (1 - left) * 100}
			if t := when(b.ResetTime); !t.IsZero() {
				q.Resets = t.Unix()
			}
			out = append(out, q)
		}
	}
	return sorted(out)
}

// FormatACPTool maps an ACP tool_call (name, kind, title, rawInput) into
// Tofu's normalized Tool representation for Reader.svelte.
func FormatACPTool(name, acpKind, title string, rawInput map[string]any, o LineOpts) *Tool {
	in := make(fields, len(rawInput))
	for k, v := range rawInput {
		if b, err := json.Marshal(v); err == nil {
			in[k] = b
		}
	}
	// Reuse agyTool for known agy tool names so diffs/commands render richly.
	switch name {
	case "run_command", "read_file", "write_file", "edit_file", "search_web", "invoke_subagent", "ask_question", "update_steps":
		t := agyTool(name, in, o)
		if t.Title == "" && title != "" {
			t.Title = firstLine(title)
		}
		return t
	}
	if t := openCodeTool(name, in, o); t != nil {
		return t
	}
	// Map standard ACP tool kind values (read, edit, delete, move, search, execute, think, fetch, other).
	k := "other"
	switch strings.ToLower(acpKind) {
	case "execute":
		k = "run"
	case "read":
		k = "read"
	case "edit", "delete", "move":
		k = "edit"
	case "search":
		k = "search"
	case "fetch":
		k = "web"
	case "think":
		k = "internal"
	}
	t := otherTool(name, in)
	if k != "other" {
		t.Kind = k
	}
	if title != "" {
		t.Title = firstLine(o.rel(title))
	}
	return t
}

var tofuCall = regexp.MustCompile(`tools\.tofu\.([a-z_]+)`)

// openCodeTool shows OpenCode's own tools like the other agents'; nil for
// any other tool, or one without the input it is known by.
func openCodeTool(name string, in fields, o LineOpts) *Tool {
	path := o.rel(in.str("path"))
	t := &Tool{Name: name, Title: path}
	switch {
	case name == "shell" && in.str("command") != "":
		t.Kind, t.Title, t.Detail = "run", firstLine(in.str("command")), detail(in.str("command"))
	case name == "read" && path != "":
		t.Kind = "read"
	case name == "write" && path != "":
		t.Kind, t.Edits = "write", []Edit{{New: detail(in.str("content"))}}
	case name == "edit" && path != "":
		t.Kind, t.Edits = "edit", []Edit{{detail(in.str("oldString")), detail(in.str("newString"))}}
	case (name == "grep" || name == "glob") && in.str("pattern") != "":
		t.Kind, t.Title = "search", firstLine(in.str("pattern"))
	case name == "execute" && in.str("code") != "":
		// A script that calls connected tools: name Tofu's.
		t.Kind, t.Title, t.Detail = "other", firstLine(in.str("code")), detail(in.str("code"))
		var own []string
		for _, m := range tofuCall.FindAllStringSubmatch(in.str("code"), -1) {
			if !slices.Contains(own, m[1]) {
				own = append(own, m[1])
			}
		}
		if len(own) > 0 {
			t.Title = "tofu: " + strings.Join(own, ", ")
		}
	default:
		return nil
	}
	return t
}

// ClipResult formats tool result text consistently with claude/agy parsers.
func ClipResult(ref, text string, isErr bool, at int64) Item {
	return resultItem(ref, text, isErr, at)
}

// ClipText formats user/assistant/thinking text consistently with claude/agy parsers.
func ClipText(kind, text string, at int64) Item {
	return textItem(kind, text, at)
}
