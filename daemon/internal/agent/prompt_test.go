package agent

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// label renders an option compactly: [x] checked, [ ] checkbox, _ free text.
func labels(p Prompt) []string {
	var out []string
	for _, o := range p.Options {
		s := o.Label
		if o.Input {
			s = "_" + s
		}
		if o.Checked {
			s = "[x]" + s
		} else if o.Check {
			s = "[ ]" + s
		}
		out = append(out, s)
	}
	return out
}

func TestPrompts(t *testing.T) {
	for _, c := range []struct {
		file, title string
		cursor      int
		options     []string
		submit      string
	}{
		{"claude/screen-bash", "Do you want to proceed?", 0, []string{
			"Yes", "Yes, and always allow access to", "Yes, and switch to auto mode · auto mode handles these prompts for you", "No"}, ""},
		{"claude/screen-bash-narrow", "Do you want to proceed?", 0, []string{
			"Yes", "Yes, and switch to auto mode · auto mode handles these prompts for you", "No"}, ""},
		{"claude/screen-edit", "Do you want to make this edit to notes.txt?", 0, []string{
			"Yes", "Yes, and switch to accept edits (auto-approve file edits and common file commands) for this session (shift+tab)", "No"}, ""},
		{"claude/screen-plan", "Would you like to proceed?", 0, []string{
			"Yes, and use auto mode", "Yes, manually approve edits", "_Tell Claude what to change"}, ""},
		{"claude/screen-question", "Do you prefer tea or coffee?", 0, []string{"Tea", "Coffee", "_Type something else"}, ""},
		{"claude/screen-question-multi", "Which fruits do you like?", 0, []string{"[ ]Apple", "[ ]Pear", "[ ]Plum", "[ ]_Type something else", "Next"}, ""},
		{"claude/screen-question-toggled", "Which fruits do you like?", 0, []string{"[x]Apple", "[ ]Pear", "[ ]Plum", "[ ]_Type something else", "Next"}, ""},
		{"claude/screen-question-typed", "Which fruits do you like?", 3, []string{"[x]Apple", "[ ]Pear", "[ ]Plum", "[x]_mango", "Next"}, ""},
		{"claude/screen-question-next", "Which fruits do you like?", 3, []string{"[ ]Apple", "[ ]Pear", "[ ]_Type something else", "Submit"}, ""},
		{"claude/screen-question-submit", "", 0, []string{"Submit answers", "Cancel"}, ""},
		{"claude/screen-trust", "", 0, []string{"No, exit", "Yes, I trust this folder"}, ""},
		{"claude/screen-model", "", 4, []string{"Default (recommended)", "Opus 5.5", "Sonnet 5.5", "Fable 5.2", "Haiku 5.5 ✔", "More models"}, ""},
		{"agy/screen-command", "Run this command?", 0, []string{
			"Yes, run command", "Yes, and always allow in this conversation for commands that start with 'git status --short'",
			"Yes, and always allow for commands that start with 'git status --short' (Persist to settings.json)", "No, cancel"}, ""},
		{"agy/screen-question", "Question 1/2: Do you prefer tea or coffee?", 0, []string{"Tea", "Coffee", "_Write-in..."}, ""},
		{"agy/screen-question-multi", "Question 2/2: Which fruits do you like?", 0, []string{"[ ]Apple", "[ ]Pear", "[ ]Plum", "_Write-in..."}, "Submit All"},
		{"agy/screen-question-toggled", "Question 2/2: Which fruits do you like?", 0, []string{"[x]Apple", "[ ]Pear", "[ ]Plum", "_Write-in..."}, "Submit All"},
		{"agy/screen-trust", "Do you trust the contents of this project?", 0, []string{"Yes, I trust this folder", "No, exit"}, ""},
	} {
		p, ok := ParsePrompt(string(sample(t, c.file+".txt")))
		if !ok || p.Title != c.title || p.Cursor != c.cursor || p.Submit != c.submit || !reflect.DeepEqual(labels(p), c.options) {
			t.Errorf("%s: %v cursor %d submit %q title %q\n%q", c.file, ok, p.Cursor, p.Submit, p.Title, labels(p))
		}
	}
}

// What is being approved has to be readable in the body.
func TestPromptBody(t *testing.T) {
	for file, want := range map[string]string{
		"claude/screen-bash":            "\n\nrm permtest.txt",
		"claude/screen-bash-narrow":     "&& rm out.txt && rm -f permtest.txt &&\nfor i in",
		"claude/screen-edit":            "2 -beta\n2 +gamma",
		"claude/screen-trust":           `C:\Users\you\code\demo`,
		"agy/screen-command-narrow":     "git log --oneline --all --decorate\n--graph --since=yesterday",
		"claude/screen-question-submit": "Fruits:  Apple, mango",
	} {
		p, _ := ParsePrompt(string(sample(t, file+".txt")))
		if !strings.Contains(p.Body, want) {
			t.Errorf("%s: %q", file, p.Body)
		}
	}
}

func TestNoPrompt(t *testing.T) {
	for _, s := range []string{
		string(sample(t, "claude/screen-idle.txt")), string(sample(t, "agy/screen-idle.txt")), "", "\n\n",
		// A quoted menu in the conversation, above the input box.
		"❯ 1. Yes\n  2. No\n\n enter to confirm · esc to cancel\n" + strings.Repeat("─", 60) + "\n❯ hi\n" + strings.Repeat("─", 60) + "\n  ⏸ manual mode on\n",
		"> 1. Yes\n  2. No\n", // no line of keys: not a live dialog
	} {
		if p, ok := ParsePrompt(s); ok {
			t.Errorf("found %+v in\n%s", p, s)
		}
	}
}

// The id follows the dialog, not the cursor.
func TestPromptID(t *testing.T) {
	s := string(sample(t, "claude/screen-bash.txt"))
	a, _ := ParsePrompt(s)
	moved := strings.Replace(strings.Replace(s, "❯ 1. Yes", "  1. Yes", 1), "  4. No", "❯ 4. No", 1)
	b, _ := ParsePrompt(moved)
	if a.ID == "" || a.ID != b.ID || b.Cursor != 3 {
		t.Errorf("%q %q cursor %d", a.ID, b.ID, b.Cursor)
	}
	c, _ := ParsePrompt(strings.ReplaceAll(s, "rm permtest.txt", "rm -rf /"))
	if c.ID == a.ID {
		t.Error("another command must have another id")
	}
	for _, f := range []string{"claude/screen-question-multi.txt", "agy/screen-question-multi.txt"} {
		p, _ := ParsePrompt(string(sample(t, f)))
		q, _ := ParsePrompt(string(sample(t, strings.Replace(f, "multi", "toggled", 1))))
		if p.ID == q.ID {
			t.Errorf("%s: toggling must change the id", filepath.Base(f))
		}
	}
}
