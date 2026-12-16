package session

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

// How an agent is started: its model, effort and, for agy, its mode. They
// become the agents' own flags (--model, --effort, --mode), so they are
// checked strictly before reaching a command line.
var (
	modelName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:\[\]-]{0,79}$`)
	roleName  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,23}$`)
	efforts   = map[string][]string{
		"claude": {"low", "medium", "high", "xhigh", "max"},
		"agy":    {"none", "low", "medium", "high", "xhigh", "max"},
	}
	modes = []string{"accept-edits", "auto", "plan"}
)

const (
	maxMembers = 8
	maxPerRole = 4
	maxNote    = 400
)

// checkSpec refuses a model, effort or mode the agent doesn't take.
func checkSpec(kind, model, effort, mode string) error {
	if kind == "shell" && model+effort+mode != "" {
		return fmt.Errorf("%w: a shell has no model", errs.BadRequest)
	}
	if model != "" && !modelName.MatchString(model) {
		return fmt.Errorf("%w: %q is not a model name", errs.BadRequest, model)
	}
	if effort != "" && !slices.Contains(efforts[kind], effort) {
		return fmt.Errorf("%w: %s takes effort %s", errs.BadRequest, kind, strings.Join(efforts[kind], ", "))
	}
	if mode != "" && (kind != "agy" || !slices.Contains(modes, mode)) {
		return fmt.Errorf("%w: only agy has a mode (%s)", errs.BadRequest, strings.Join(modes, ", "))
	}
	return nil
}

// FixedEffort is the effort an agy model id fixes by itself: agy lists one
// model per effort ("gemini-4-neon-high", Gemini 4 Neon (High)), so
// `--effort` next to it would say something else. "" when the id fixes none.
func FixedEffort(kind, model string) string {
	if kind != "agy" {
		return ""
	}
	for _, e := range efforts["agy"] {
		if strings.HasSuffix(model, "-"+e) && len(model) > len(e)+1 {
			return e
		}
	}
	return ""
}

// specEffort is the effort to start with: none when the model fixes it.
func specEffort(kind, model, effort string) string {
	if FixedEffort(kind, model) != "" {
		return ""
	}
	return effort
}

// flags are the command-line flags for a model, effort and mode, quoted
// for the shell the command runs in. An effort the model fixes isn't sent.
func flags(kind, model, effort, mode string) string {
	effort = specEffort(kind, model, effort)
	var b strings.Builder
	for _, f := range [][2]string{{"--model", model}, {"--effort", effort}, {"--mode", mode}} {
		if f[1] != "" {
			fmt.Fprintf(&b, " %s '%s'", f[0], f[1]) // checked: no quotes in them
		}
	}
	return b.String()
}

// checkTeam refuses an org chart Tofu can't run: one orchestrator, roles
// named once, agents Tofu can start.
func (r *Registry) checkTeam(t *store.Team) error {
	if t == nil {
		return nil
	}
	if len(t.Members) < 2 || len(t.Members) > maxMembers {
		return fmt.Errorf("%w: a team has an orchestrator and 1 to %d other roles", errs.BadRequest, maxMembers-1)
	}
	seen := map[string]bool{}
	for i := range t.Members {
		m := &t.Members[i]
		m.Role, m.Note = strings.ToLower(strings.TrimSpace(m.Role)), strings.TrimSpace(m.Note)
		if !roleName.MatchString(m.Role) {
			return fmt.Errorf("%w: a role is a short name of letters, digits and - (%q)", errs.BadRequest, m.Role)
		}
		if seen[m.Role] {
			return fmt.Errorf("%w: the role %q is there twice", errs.BadRequest, m.Role)
		}
		seen[m.Role] = true
		if m.Kind == "shell" {
			return fmt.Errorf("%w: a shell can't be in a team", errs.BadRequest)
		}
		if err := r.checkKind(m.Kind); err != nil {
			return err
		}
		if err := checkSpec(m.Kind, m.Model, m.Effort, m.Mode); err != nil {
			return err
		}
		m.Effort = specEffort(m.Kind, m.Model, m.Effort)
		if m.Max < 0 || m.Max > maxPerRole || (m.Role == store.Orchestrator && m.Max > 1) {
			return fmt.Errorf("%w: up to %d agents per role, one orchestrator", errs.BadRequest, maxPerRole)
		}
		if len(m.Note) > maxNote {
			return fmt.Errorf("%w: a role's note is too long", errs.BadRequest)
		}
	}
	if !seen[store.Orchestrator] {
		return fmt.Errorf("%w: a team needs an orchestrator", errs.BadRequest)
	}
	return nil
}

// clip shortens what an agent reports to n bytes, on a rune boundary.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
