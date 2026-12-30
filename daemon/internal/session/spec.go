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

// How an agent is started: its model, effort and permission mode. They
// become the agents' own flags (--model, --effort, --mode / --permission-mode),
// so they are checked strictly before reaching a command line (ADR 0031).
var (
	modelName  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/\[\]-]{0,119}$`)
	roleName   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,23}$`)
	agentFlagRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
	deviceName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,39}$`)
	efforts    = map[string][]string{
		"claude": {"low", "medium", "high", "xhigh", "max"},
		"agy":    {"none", "low", "medium", "high", "xhigh", "max"},
		// Each OpenCode model takes some of them (ADR 0051).
		"opencode": {"none", "minimal", "low", "medium", "high", "xhigh", "max"},
		// Each Codex model takes some of them (ADR 0052).
		"codex": {"minimal", "low", "medium", "high", "xhigh", "max"},
	}
	modesByKind = map[string][]string{
		"agy":    {"default", "accept-edits", "auto", "plan", "bypass"},
		"claude": {"default", "accept-edits", "auto", "plan", "bypass"},
		"codex":  {"default", "auto", "plan", "bypass"},
		// OpenCode asks by its own configuration; Tofu only answers for it in bypass.
		"opencode": {"default", "plan", "bypass"},
	}
	claudeModeFlag = map[string]string{
		"accept-edits": "acceptEdits",
		"auto":         "auto",
		"plan":         "plan",
		"bypass":       "bypassPermissions",
	}
)

const (
	maxMembers = 16
	maxPerRole = 6
	maxNote    = 400
	maxOwns    = 200
	maxContext = 6000  // a role's instructions
	maxBrief   = 10000 // what a new agent of a role is told first
	maxDepth   = 4     // levels of leads under the orchestrator
)

// isCodingAgent reports whether kind is a supported coding agent CLI.
func isCodingAgent(kind string) bool {
	switch kind {
	case "claude", "agy", "opencode", "codex":
		return true
	}
	return false
}

// checkSpec refuses a model, effort or mode the agent doesn't take.
func checkSpec(kind, model, effort, mode string) error {
	if kind == "shell" && model+effort+mode != "" {
		return fmt.Errorf("%w: a shell has no model", errs.BadRequest)
	}
	if model != "" && (!modelName.MatchString(model) || strings.Contains(model, "..")) {
		return fmt.Errorf("%w: %q is not a model name", errs.BadRequest, model)
	}
	if effort != "" && !slices.Contains(efforts[kind], effort) {
		if len(efforts[kind]) == 0 {
			return fmt.Errorf("%w: %s does not take --effort", errs.BadRequest, kind)
		}
		return fmt.Errorf("%w: %s takes effort %s", errs.BadRequest, kind, strings.Join(efforts[kind], ", "))
	}
	if mode != "" {
		allowed := modesByKind[kind]
		if len(allowed) == 0 {
			return fmt.Errorf("%w: %s does not take a permission mode", errs.BadRequest, kind)
		}
		if !slices.Contains(allowed, mode) {
			return fmt.Errorf("%w: %s takes mode %s", errs.BadRequest, kind, strings.Join(allowed, ", "))
		}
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

// flags are the command-line flags for a model, effort and permission mode,
// quoted for the shell the command runs in. An effort the model fixes isn't sent.
func flags(kind, model, effort, mode string) string {
	if kind == "opencode" { // in a terminal it takes no model or effort
		if mode == "bypass" {
			return " --auto"
		}
		return ""
	}
	effort = specEffort(kind, model, effort)
	var b strings.Builder
	if kind == "codex" && effort != "" { // it has no --effort
		fmt.Fprintf(&b, " -c model_reasoning_effort='%s'", effort)
		effort = ""
	}
	for _, f := range [][2]string{{"--model", model}, {"--effort", effort}} {
		if f[1] != "" {
			fmt.Fprintf(&b, " %s '%s'", f[0], f[1]) // checked: no quotes in them
		}
	}
	if kind == "claude" && mode != "bypass" {
		b.WriteString(claudeAllowed(mode))
	}
	if mode != "" && mode != "default" {
		switch kind {
		case "claude":
			if mode == "bypass" {
				b.WriteString(" --dangerously-skip-permissions")
			} else if mapped := claudeModeFlag[mode]; mapped != "" {
				fmt.Fprintf(&b, " --permission-mode '%s'", mapped)
			}
		case "agy":
			if mode == "bypass" {
				b.WriteString(" --dangerously-skip-permissions")
			} else {
				fmt.Fprintf(&b, " --mode '%s'", mode)
			}
		case "codex":
			if mode == "bypass" {
				b.WriteString(" --dangerously-bypass-approvals-and-sandbox")
			} else if mode == "auto" {
				b.WriteString(" -a never")
			} else if mode == "plan" {
				b.WriteString(" -s read-only")
			}
		default:
			fmt.Fprintf(&b, " --mode '%s'", mode)
		}
	}
	return b.String()
}

// agentFlag returns the CLI `--agent` flag for claude/agy when a project-local
// native agent file has been synced for a team role (ADR 0036).
func agentFlag(kind, name string) string {
	if name == "" || (kind != "claude" && kind != "agy") || !agentFlagRe.MatchString(name) {
		return ""
	}
	return fmt.Sprintf(" --agent '%s'", name)
}

// isLocalDevice reports whether target refers to this daemon: empty, this
// daemon's configured Device name, or one of its configured Tags
// (case-insensitive).
func (r *Registry) isLocalDevice(target string) bool {
	target = strings.TrimSpace(target)
	if target == "" {
		return true
	}
	if r.d.Device != "" && strings.EqualFold(target, r.d.Device) {
		return true
	}
	for _, tag := range r.d.Tags {
		if t := strings.TrimSpace(tag); t != "" && strings.EqualFold(target, t) {
			return true
		}
	}
	return false
}

// checkTeam refuses an org chart Tofu can't run: CheckTeam's shape, with
// agents this device can start for roles that run locally.
func (r *Registry) checkTeam(t *store.Team) error {
	if t == nil {
		return nil
	}
	if err := CheckTeam(t); err != nil {
		return err
	}
	for _, m := range t.Members {
		if !r.isLocalDevice(m.Device) {
			continue
		}
		if err := r.checkKind(m.Kind); err != nil {
			return err
		}
	}
	return nil
}

// CheckTeam refuses a team (or a blueprint's) of the wrong shape: one
// orchestrator, roles named once, each reporting to a role of the team, no
// loops, at most maxDepth levels under the orchestrator. It tidies what it
// checks (names lowercased, efforts the model fixes dropped). Which agents
// a device has is not its business: a blueprint may be used elsewhere.
func CheckTeam(t *store.Team) error {
	if t.MaxReviewLoops != nil && (*t.MaxReviewLoops < 0 || *t.MaxReviewLoops > 10) {
		return fmt.Errorf("%w: max_review_loops must be between 0 (unlimited) and 10", errs.BadRequest)
	}
	if len(t.Members) < 2 || len(t.Members) > maxMembers {
		return fmt.Errorf("%w: a team has an orchestrator and 1 to %d other roles", errs.BadRequest, maxMembers-1)
	}
	seen := map[string]bool{}
	for i := range t.Members {
		m := &t.Members[i]
		m.Role, m.Note, m.Owns = strings.ToLower(strings.TrimSpace(m.Role)), strings.TrimSpace(m.Note), strings.TrimSpace(m.Owns)
		m.Device = strings.ToLower(strings.TrimSpace(m.Device))
		m.ReportsTo = strings.ToLower(strings.TrimSpace(m.ReportsTo))
		m.Context, m.Brief = strings.TrimSpace(m.Context), strings.TrimSpace(m.Brief)
		if !roleName.MatchString(m.Role) {
			return fmt.Errorf("%w: a role is a short name of letters, digits and - (%q)", errs.BadRequest, m.Role)
		}
		if m.Device != "" && !deviceName.MatchString(m.Device) {
			return fmt.Errorf("%w: device %q must be 1 to 40 letters, digits, ., _ or -", errs.BadRequest, m.Device)
		}
		if seen[m.Role] {
			return fmt.Errorf("%w: the role %q is there twice", errs.BadRequest, m.Role)
		}
		seen[m.Role] = true
		if m.Kind == "shell" {
			return fmt.Errorf("%w: a shell can't be in a team", errs.BadRequest)
		}
		if !isCodingAgent(m.Kind) {
			return fmt.Errorf("%w: unknown agent %q", errs.BadRequest, m.Kind)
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
		if len(m.Owns) > maxOwns {
			return fmt.Errorf("%w: a role's owns/scope is too long", errs.BadRequest)
		}
		if len(m.Context) > maxContext || len(m.Brief) > maxBrief {
			return fmt.Errorf("%w: the instructions of %s are too long", errs.BadRequest, m.Role)
		}
		for _, v := range []*float64{m.WarnPct, m.StopPct, m.WeekWarnPct, m.WeekStopPct} {
			if v != nil && (*v < 0 || *v > 1000 || *v != *v) {
				return fmt.Errorf("%w: budget of %s must be between 0 and 1000", errs.BadRequest, m.Role)
			}
		}
		if m.X != m.X || m.Y != m.Y || m.X < -1e5 || m.X > 1e5 || m.Y < -1e5 || m.Y > 1e5 {
			m.X, m.Y = 0, 0
		}
	}
	if !seen[store.Orchestrator] {
		return fmt.Errorf("%w: a team needs an orchestrator", errs.BadRequest)
	}
	for i := range t.Members {
		m := &t.Members[i]
		if m.Role == store.Orchestrator {
			if m.ReportsTo != "" {
				return fmt.Errorf("%w: the orchestrator reports to nobody", errs.BadRequest)
			}
			if m.Worktree {
				return fmt.Errorf("%w: the orchestrator works in the session's folder, not its own worktree", errs.BadRequest)
			}
			continue
		}
		if m.ReportsTo == store.Orchestrator {
			m.ReportsTo = "" // the usual lead is left implicit
		}
		if m.ReportsTo != "" && (!seen[m.ReportsTo] || m.ReportsTo == m.Role) {
			return fmt.Errorf("%w: %s reports to %q, which is not another role of the team", errs.BadRequest, m.Role, m.ReportsTo)
		}
	}
	// Every role reaches the orchestrator, in a few steps.
	for _, m := range t.Members {
		cur, steps := m, 0
		for cur.Role != store.Orchestrator {
			if steps++; steps > maxDepth {
				return fmt.Errorf("%w: %s is more than %d levels under the orchestrator, or in a loop", errs.BadRequest, m.Role, maxDepth)
			}
			cur, _ = t.Member(cur.Lead())
		}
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
