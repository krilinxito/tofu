package agent

import (
	"bytes"
	"slices"
)

// Goal is what the user told an agent to keep working toward (Claude's
// /goal command). The agent itself decides when it is met.
type Goal struct {
	Text   string `json:"text"`
	State  string `json:"state"` // active | met | failed
	Reason string `json:"reason,omitempty"`
}

// Progress is where a conversation stands: its goal and the agent's own list
// of steps. It only observes what the transcript says (DESIGN §9.6).
type Progress struct {
	Goal  *Goal  `json:"goal,omitempty"`
	Steps []Step `json:"steps,omitempty"`
}

// Clone returns a copy that further lines don't change.
func (p Progress) Clone() Progress {
	p.Steps = slices.Clone(p.Steps)
	return p
}

const (
	goalActive    = "active"
	stepCompleted = "completed"
)

func (p *Progress) stepsDone() bool {
	return len(p.Steps) > 0 && !slices.ContainsFunc(p.Steps, func(s Step) bool { return s.State != stepCompleted })
}

func (p *Progress) goalOver() bool { return p.Goal != nil && p.Goal.State != goalActive }

// Lines without any of these can't change the progress. Most of a transcript
// is skipped this way, without parsing it.
var (
	progressMarks = map[string][][]byte{
		"claude": {[]byte(`"goal_status"`), []byte(`"subject"`), []byte(`"TaskUpdate"`), []byte(`"TodoWrite"`)},
		"agy":    {[]byte(`"update_steps"`)},
	}
	userMarks = map[string][]byte{"claude": []byte(`"user"`), "agy": []byte(`"USER_INPUT"`)}
)

// Read takes in one transcript line. What is finished stays until the user
// says something else.
func (p *Progress) Read(kind string, line []byte, o LineOpts) {
	if isACPLine(line) {
		p.readACP(line)
		return
	}
	if (p.stepsDone() || p.goalOver()) && bytes.Contains(line, userMarks[kind]) && saidByUser(ParseLine(kind, line, o)) {
		if p.stepsDone() {
			p.Steps = nil
		}
		if p.goalOver() {
			p.Goal = nil
		}
	}
	if !slices.ContainsFunc(progressMarks[kind], func(m []byte) bool { return bytes.Contains(line, m) }) {
		return
	}
	f, err := parseFields(line)
	if err != nil || get[bool](f, "isSidechain") && !o.Sub {
		return
	}
	switch kind {
	case "claude":
		p.readClaude(f)
	case "agy":
		for _, c := range f.list("tool_calls") {
			if c.str("name") == "update_steps" {
				p.Steps = agyTool("update_steps", agyArgs(c.obj("args")), o).Steps
			}
		}
	}
}

func saidByUser(items []Item) bool {
	return slices.ContainsFunc(items, func(it Item) bool { return it.Kind == ItemUser })
}

func (p *Progress) readClaude(f fields) {
	switch f.str("type") {
	case "attachment":
		if a := f.obj("attachment"); a.str("type") == "goal_status" {
			p.Goal = claudeGoal(a)
		}
	case "user":
		// A new task's id is only in the result of TaskCreate.
		t := f.obj("toolUseResult").obj("task")
		id, title := t.str("id"), t.str("subject")
		if id != "" && title != "" && p.step(id) == nil {
			p.Steps = append(p.Steps, Step{ID: id, Title: firstLine(title), State: either(t.str("status"), "pending")})
		}
	case "assistant":
		for _, b := range f.obj("message").list("content") {
			in := b.obj("input")
			switch {
			case b.str("type") != "tool_use":
			case b.str("name") == "TodoWrite":
				p.Steps = claudeTool("TodoWrite", in, LineOpts{}).Steps
			case b.str("name") == "TaskUpdate":
				p.updateTask(in)
			}
		}
	}
}

// claudeGoal reads a goal_status attachment. "sentinel" marks what the user
// did (set or clear); without it, it's a verdict after a turn.
func claudeGoal(a fields) *Goal {
	g := &Goal{Text: a.str("condition"), State: goalActive, Reason: a.str("reason")}
	switch {
	case get[bool](a, "sentinel") && get[bool](a, "met"), g.Text == "":
		return nil
	case get[bool](a, "met"):
		g.State = "met"
	case get[bool](a, "failed"):
		g.State = "failed"
	}
	return g
}

func (p *Progress) step(id string) *Step {
	for i := range p.Steps {
		if p.Steps[i].ID == id {
			return &p.Steps[i]
		}
	}
	return nil
}

func (p *Progress) updateTask(in fields) {
	id := in.str("taskId")
	s := p.step(id)
	if s == nil {
		return
	}
	if t := firstLine(in.str("subject")); t != "" {
		s.Title = t
	}
	switch st := in.str("status"); st {
	case "":
	case "deleted":
		p.Steps = slices.DeleteFunc(p.Steps, func(s Step) bool { return s.ID == id })
	default:
		s.State = st
	}
}
