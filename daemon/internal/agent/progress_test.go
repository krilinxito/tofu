package agent

import (
	"bytes"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func (p Progress) brief() string {
	s := ""
	if p.Goal != nil {
		s = p.Goal.State + ":" + strings.Fields(p.Goal.Text)[2] + " "
	}
	for _, x := range p.Steps {
		s += map[string]string{"pending": "o", "in_progress": "~", "completed": "x"}[x.State]
	}
	return s
}

// The distinct states each recorded conversation goes through.
func TestProgress(t *testing.T) {
	for _, c := range []struct {
		file, kind string
		want       []string
	}{
		{"claude/transcript-tasks.jsonl", "claude", []string{"", "o", "oo", "ooo", "~oo", "xoo", "x~o", "xxo", "xx~", "xxx"}},
		// Met, set again, checked twice, cleared; then one that can't be met.
		{"claude/transcript-goal.jsonl", "claude", []string{"", "active:goal.txt ", "met:goal.txt ", "active:later.txt ", "", "active:5 ", "failed:5 "}},
		{"agy/transcript-steps.jsonl", "agy", []string{"", "~oo", "x~o", "xx~", "xxx"}},
	} {
		var p Progress
		got := []string{""}
		for _, l := range bytes.Split(sample(t, c.file), []byte("\n")) {
			p.Read(c.kind, l, LineOpts{})
			if s := p.brief(); s != got[len(got)-1] {
				got = append(got, s)
			}
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %q\nwant %q", c.file, got, c.want)
		}
		if strings.HasSuffix(c.file, "goal.jsonl") && !strings.Contains(p.Goal.Reason, "4 False") {
			t.Errorf("reason %q", p.Goal.Reason)
		}
		// Finished: it goes away when the user says something, not before.
		said := map[string]string{"claude": `{"type":"user","message":{"content":"next"}}`, "agy": `{"type":"USER_INPUT","content":"next"}`}[c.kind]
		p.Read(c.kind, []byte(`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t","content":"ok"}]}}`), LineOpts{})
		if p.brief() == "" {
			t.Errorf("%s: gone too early", c.file)
		}
		p.Read(c.kind, []byte(said), LineOpts{})
		if s := p.brief(); s != "" {
			t.Errorf("%s: %q after a new message", c.file, s)
		}
	}
}

func TestProgressLines(t *testing.T) {
	use := func(name, in string) string {
		return fmt.Sprintf(`{"type":"assistant","message":{"content":[{"type":"tool_use","name":%q,"input":%s}]}}`, name, in)
	}
	made := func(id, title string) string {
		return fmt.Sprintf(`{"type":"user","toolUseResult":{"task":{"id":%q,"subject":%q}}}`, id, title)
	}
	var p Progress
	read := func(lines ...string) string {
		for _, l := range lines {
			p.Read("claude", []byte(l), LineOpts{})
		}
		s := []string{}
		for _, x := range p.Steps {
			s = append(s, x.Title+"="+x.State)
		}
		return strings.Join(s, " ")
	}
	if s := read(made("1", "a"), made("2", "b"), made("1", "a")); s != "a=pending b=pending" {
		t.Error(s)
	}
	before := p.Clone()
	if s := read(use("TaskUpdate", `{"taskId":"1","status":"deleted"}`), use("TaskUpdate", `{"taskId":"2","subject":"c"}`), use("TaskUpdate", `{"taskId":"9","status":"completed"}`)); s != "c=pending" {
		t.Error(s)
	}
	if before.brief() != "oo" || before.Steps[1].Title != "b" {
		t.Errorf("the copy changed: %+v", before)
	}
	// An unfinished list stays through new messages.
	if s := read(`{"type":"user","message":{"content":"hi"}}`); s != "c=pending" {
		t.Error(s)
	}
	if s := read(use("TodoWrite", `{"todos":[{"content":"x","status":"completed"},{"content":"y","status":"in_progress"}]}`)); s != "x=completed y=in_progress" {
		t.Error(s)
	}
	for _, odd := range []string{`{"type":"attachment","attachment":{"type":"goal_status"}}`, `{"subject"`, `["goal_status"]`, `{"type":"assistant","isSidechain":true,"message":{"content":[{"type":"tool_use","name":"TodoWrite","input":{}}]}}`} {
		if s := read(odd); s != "x=completed y=in_progress" || p.Goal != nil {
			t.Errorf("%s: %s", odd, s)
		}
	}
}

func TestImages(t *testing.T) {
	const b64 = `{"type":"image","source":{"type":"base64","media_type":"%s","data":"aGk="}}`
	png, svg := fmt.Sprintf(b64, "image/png"), fmt.Sprintf(b64, "image/svg+xml")
	pdf := `{"type":"document","source":{"type":"base64","media_type":"application/pdf","data":"aGk="}}`
	for _, c := range []struct {
		kind, line    string
		images, files int
	}{
		{"claude", `{"type":"user","message":{"content":[{"type":"text","text":"look"},` + png + `,` + svg + `,` + pdf + `,` + png + `]}}`, 2, 2},
		{"claude", `{"type":"user","message":{"content":[` + png + `]}}`, 1, 0},
		{"claude", `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t","content":[{"type":"text","text":"x"},` + png + `]}]}}`, 1, 0},
		{"agy", `{"type":"GENERIC","media":[{"mime_type":"application/pdf","uri":"file:///C:/a.pdf"},{"mime_type":"image/jpeg","uri":"file:///C:/a%20b.jpg"}]}`, 1, 1},
		{"agy", `{"type":"USER_INPUT","media":[{"mime_type":"image/png","uri":"file:///tmp/a.png"}]}`, 1, 0},
	} {
		its := ParseLine(c.kind, []byte(c.line), LineOpts{})
		if len(its) != 1 || its[0].Images != c.images || its[0].Files != c.files {
			t.Fatalf("%s\n%+v", c.line, its)
		}
		img, ok := its[0].Image(c.images - 1)
		if !ok || c.kind == "claude" && string(img.Data) != "hi" || c.kind == "agy" && img.Path == "" {
			t.Errorf("%s\n%+v %v", c.line, img, ok)
		}
		for _, n := range []int{-1, c.images} {
			if _, ok := its[0].Image(n); ok {
				t.Errorf("image %d of %d", n, c.images)
			}
		}
	}
	for uri, want := range map[string]string{"file:///C:/a%20b.png": "C:/a b.png", "file:///home/x.png": "/home/x.png", "file://host/share/x.png": "", "https://x/a.png": "", "C:\\a.png": "C:/a.png", "C:/a.png": "C:/a.png", "/a.png": "/a.png", "//host/a.png": "", `\\host\a.png`: "", "file:////host/a.png": "", "a.png": "", "file:": "", "": ""} {
		if p, ok := filePath(uri); strings.ReplaceAll(p, `\`, "/") != want || ok != (want != "") {
			t.Errorf("%s: %q %v", uri, p, ok)
		}
	}
}
