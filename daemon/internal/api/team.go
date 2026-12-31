package api

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/board"
	"github.com/krilinxito/tofu/daemon/internal/ext"
	"github.com/krilinxito/tofu/daemon/internal/session"
	"github.com/krilinxito/tofu/daemon/internal/settings"
	"github.com/krilinxito/tofu/daemon/internal/store"
)

// HeaderKey carries TOFU_TEAM_KEY, which `tofu team` sends with its agent id
// (ADR 0024).
const HeaderKey = "X-Tofu-Key"

// HeaderConversation says which conversation calls, from an MCP server that
// several agents share (OpenCode, ADR 0051).
const HeaderConversation = "X-Tofu-Conversation"

// Model is one model an agent can be started with.
type Model struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Base and Effort, for a model that is one effort of another: agy lists
	// "Gemini 4 Neon (High)" and its other efforts as models of their own.
	Base   string `json:"base,omitempty"`
	Effort string `json:"effort,omitempty"`
}

// caller is who an internal call says it is; the registry checks the key.
func (s *Server) caller(r *http.Request) (string, string) {
	id, key := r.Header.Get(HeaderAgent), r.Header.Get(HeaderKey)
	if id == "" {
		id = s.Registry.SharedCaller(r.Context(), r.Header.Get(HeaderConversation))
	}
	return id, key
}

// teamList is `tofu team list`.
func (s *Server) teamList(w http.ResponseWriter, r *http.Request) {
	id, key := s.caller(r)
	v, err := s.Registry.Team(r.Context(), id, key)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// teamAsk is `tofu team ask [--fresh] [--worktree W] <role|agent> <task>`.
func (s *Server) teamAsk(w http.ResponseWriter, r *http.Request) {
	var body struct {
		To       string `json:"to"`
		Text     string `json:"text"`
		Fresh    bool   `json:"fresh"`
		Continue bool   `json:"continue"`
		Worktree string `json:"worktree"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	id, key := s.caller(r)
	h, err := s.Registry.AskWithOpts(r.Context(), id, key, session.AskOpts{
		To: body.To, Text: body.Text, Fresh: body.Fresh, Continue: body.Continue, Worktree: body.Worktree,
	})
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h)
}

// teamWait is `tofu team wait <handoff...> [--any]`.
func (s *Server) teamWait(w http.ResponseWriter, r *http.Request) {
	timeout := 5 * time.Minute
	if v, err := strconv.Atoi(r.URL.Query().Get("timeout")); err == nil && v > 0 {
		timeout = time.Duration(v) * time.Second
	}
	id, key := s.caller(r)
	q := r.URL.Query()
	if raw := strings.TrimSpace(q.Get("ids")); raw != "" {
		ids := strings.Split(raw, ",")
		anyDone := q.Get("any") == "1" || strings.EqualFold(q.Get("any"), "true")
		res, err := s.Registry.WaitMany(r.Context(), id, key, ids, anyDone, timeout)
		if err != nil {
			writeFail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"results": res})
		return
	}
	h, reply, err := s.Registry.Wait(r.Context(), id, key, q.Get("id"), timeout)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"handoff": h, "reply": reply})
}

// teamClear is `tofu team clear <agent>`.
func (s *Server) teamClear(w http.ResponseWriter, r *http.Request) {
	var body struct{ Agent string }
	if !readJSON(w, r, &body) {
		return
	}
	id, key := s.caller(r)
	if err := s.Registry.ClearMember(r.Context(), id, key, body.Agent); err != nil {
		writeFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// teamCancel is `tofu team cancel <handoff>`.
func (s *Server) teamCancel(w http.ResponseWriter, r *http.Request) {
	var body struct{ ID string }
	if !readJSON(w, r, &body) {
		return
	}
	id, key := s.caller(r)
	h, err := s.Registry.CancelHandoff(r.Context(), id, key, body.ID)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h)
}

// teamDiff is `tofu team diff <handoff|agent|worktree> [path]`.
func (s *Server) teamDiff(w http.ResponseWriter, r *http.Request) {
	id, key := s.caller(r)
	q := r.URL.Query()
	res, err := s.Registry.TeamDiff(r.Context(), id, key, q.Get("target"), q.Get("path"))
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// teamMerge is `tofu team merge <handoff|agent|worktree> [--remove] [--skip-checks]`.
func (s *Server) teamMerge(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Target     string `json:"target"`
		Remove     bool   `json:"remove"`
		SkipChecks bool   `json:"skip_checks"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	id, key := s.caller(r)
	res, err := s.Registry.TeamMergeWithOpts(r.Context(), id, key, body.Target, body.Remove, body.SkipChecks)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// teamVerify is `tofu team verify <id>`: the project's checks, on a finished task.
func (s *Server) teamVerify(w http.ResponseWriter, r *http.Request) {
	var body struct{ ID string }
	if !readJSON(w, r, &body) {
		return
	}
	id, key := s.caller(r)
	h, err := s.Registry.VerifyMember(r.Context(), id, key, body.ID)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h)
}

// verifyHandoff is the same for the user.
func (s *Server) verifyHandoff(w http.ResponseWriter, r *http.Request) {
	h, err := s.Registry.VerifyHandoff(r.Context(), r.PathValue("s"), r.PathValue("h"))
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h)
}

// teamAddNote is `tofu team note "<text>"`.
func (s *Server) teamAddNote(w http.ResponseWriter, r *http.Request) {
	var body struct{ Text string }
	if !readJSON(w, r, &body) {
		return
	}
	id, key := s.caller(r)
	n, err := s.Registry.AddTeamNote(r.Context(), id, key, body.Text)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, n)
}

// teamDeleteNote is `tofu team note rm <id>`.
func (s *Server) teamDeleteNote(w http.ResponseWriter, r *http.Request) {
	id, key := s.caller(r)
	if err := s.Registry.DeleteTeamNote(r.Context(), id, key, r.PathValue("id")); err != nil {
		writeFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// addSessionNote lets the user pin a note on a team session's shared board.
func (s *Server) addSessionNote(w http.ResponseWriter, r *http.Request) {
	var body struct{ Text string }
	if !readJSON(w, r, &body) {
		return
	}
	n, err := s.Registry.AddSessionNote(r.Context(), r.PathValue("s"), body.Text)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, n)
}

// deleteSessionNote lets the user remove a note from a team session's board.
func (s *Server) deleteSessionNote(w http.ResponseWriter, r *http.Request) {
	if err := s.Registry.DeleteSessionNote(r.Context(), r.PathValue("s"), r.PathValue("id")); err != nil {
		writeFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// teamStop is `tofu team stop <agent>`.
func (s *Server) teamStop(w http.ResponseWriter, r *http.Request) {
	var body struct{ Agent string }
	if !readJSON(w, r, &body) {
		return
	}
	id, key := s.caller(r)
	if err := s.Registry.StopMember(r.Context(), id, key, body.Agent); err != nil {
		writeFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// approveHandoff lets the user send (maybe edited) or refuse a handoff to a
// Claude agent.
func (s *Server) approveHandoff(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Approve *bool  `json:"approve"`
		Text    string `json:"text"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if body.Approve == nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "approve is required")
		return
	}
	h, err := s.Registry.Approve(r.Context(), r.PathValue("s"), r.PathValue("h"), *body.Approve, body.Text)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h)
}

// relayHandoff updates a cross-device remote handoff from the user's client
// (ADR 0027): links the remote session/agent, updates status and delivers the
// remote reply back to `tofu team wait`.
func (s *Server) relayHandoff(w http.ResponseWriter, r *http.Request) {
	var body session.RelayUpdate
	if !readJSON(w, r, &body) {
		return
	}
	h, err := s.Registry.RelayHandoff(r.Context(), r.PathValue("s"), r.PathValue("h"), body)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h)
}

// teamStart is `tofu team start <blueprint> [--reason "..."]` (ADR 0029).
func (s *Server) teamStart(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Blueprint string `json:"blueprint"`
		Reason    string `json:"reason"`
		Timeout   int    `json:"timeout"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	timeout := 5 * time.Minute
	if body.Timeout > 0 {
		timeout = time.Duration(body.Timeout) * time.Second
	}
	id, key := s.caller(r)
	res, err := s.Registry.StartTeam(r.Context(), id, key, body.Blueprint, body.Reason, timeout)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// teamDisband is `tofu team disband` (ADR 0029).
func (s *Server) teamDisband(w http.ResponseWriter, r *http.Request) {
	id, key := s.caller(r)
	if err := s.Registry.DisbandTeam(r.Context(), id, key); err != nil {
		writeFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// approveTeamStart lets the user approve or decline a pending temporary team
// activation request, optionally enabling auto-start for future requests.
func (s *Server) approveTeamStart(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Approve    *bool `json:"approve"`
		AlwaysAuto bool  `json:"always_auto"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if body.Approve == nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "approve is required")
		return
	}
	if *body.Approve && body.AlwaysAuto && s.Settings != nil {
		var p settings.Patch
		on := true
		p.Teams.AutoStart = &on
		if _, err := s.Settings.Update(r.Context(), p); err != nil {
			writeFail(w, err)
			return
		}
	}
	v, err := s.Registry.ApproveTeamStart(r.Context(), r.PathValue("s"), *body.Approve)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// disbandSessionTeam lets the user disband a temporary team from the UI.
func (s *Server) disbandSessionTeam(w http.ResponseWriter, r *http.Request) {
	v, err := s.Registry.DisbandSessionTeam(r.Context(), r.PathValue("s"))
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// updateTeam edits a running orchestra session's org chart, hot-syncing live
// ACP workers and optionally relaying live PTY workers when apply_live is true.
func (s *Server) updateTeam(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Team      *store.Team       `json:"team"`
		Renames   map[string]string `json:"renames"`
		ApplyLive bool              `json:"apply_live"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if body.Team == nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "team is required")
		return
	}
	v, err := s.Registry.UpdateTeam(r.Context(), r.PathValue("s"), *body.Team, body.Renames, body.ApplyLive)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// spawnTeamRole starts a live worker for one role in an active orchestra.
func (s *Server) spawnTeamRole(w http.ResponseWriter, r *http.Request) {
	a, err := s.Registry.SpawnTeamRole(r.Context(), r.PathValue("s"), r.PathValue("role"))
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, a)
}

// pauseTeam toggles soft pause on an orchestra session so the user can
// intervene with a worker without orchestrator/lead interruptions.
func (s *Server) pauseTeam(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Paused *bool `json:"paused"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if body.Paused == nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "paused is required")
		return
	}
	v, err := s.Registry.SetTeamPaused(r.Context(), r.PathValue("s"), *body.Paused)
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// listModels lists what an agent kind can be started with.
func (s *Server) listModels(w http.ResponseWriter, r *http.Request) {
	if s.Models == nil {
		writeJSON(w, http.StatusOK, map[string]any{"models": []Model{}})
		return
	}
	ms, err := s.Models(r.Context(), r.PathValue("kind"))
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"models": ms})
}

// WorkspaceSelf describes the calling agent for MCP `workspace_info`.
type WorkspaceSelf struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
	Role   string `json:"role,omitempty"`
}

// WorkspaceInstalledAgent lists an actually installed coding CLI and its models.
type WorkspaceInstalledAgent struct {
	Kind   string   `json:"kind"`
	Models []string `json:"models,omitempty"`
}

// WorkspaceRole summarizes one project role from .tofu/roles/*.md.
type WorkspaceRole struct {
	Slug string `json:"slug"`
	Kind string `json:"kind,omitempty"`
	Note string `json:"note,omitempty"`
}

// WorkspaceInfo is the ground-truth environment report returned by
// GET /internal/workspace (and MCP tool `workspace_info`, ADR 0040).
type WorkspaceInfo struct {
	Mode            string                    `json:"mode"`
	Project         string                    `json:"project"`
	ProjectName     string                    `json:"project_name,omitempty"`
	Device          string                    `json:"device"`
	IsGit           bool                      `json:"is_git"`
	Self            WorkspaceSelf             `json:"self"`
	InstalledAgents []WorkspaceInstalledAgent `json:"installed_agents"`
	Skills          []string                  `json:"skills,omitempty"`
	Roles           []WorkspaceRole           `json:"roles,omitempty"`
	Note            string                    `json:"note"`
}

func (s *Server) installedCodingKinds() []string {
	var raw []string
	if s.DeviceAgents != nil {
		raw = s.DeviceAgents()
	} else if len(s.Device.Agents) > 0 {
		raw = s.Device.Agents
	} else if s.Registry != nil {
		raw = s.Registry.InstalledCodingAgents()
	}
	out := make([]string, 0, len(raw))
	for _, k := range raw {
		if k != "" && k != "shell" && !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	return out
}

// internalWorkspace answers GET /internal/workspace for both Solo and Orchestra
// sessions so agents know the exact local CLIs, models, skills, and roles.
func (s *Server) internalWorkspace(w http.ResponseWriter, r *http.Request) {
	id, key := s.caller(r)
	ci, err := s.Registry.VerifyCaller(r.Context(), id, key)
	if err != nil {
		writeFail(w, err)
		return
	}
	mode := "solo"
	if ci.Session.Team != nil {
		mode = "orchestra"
	}

	kinds := s.installedCodingKinds()
	installed := make([]WorkspaceInstalledAgent, 0, len(kinds))
	for _, kind := range kinds {
		wa := WorkspaceInstalledAgent{Kind: kind}
		if s.Models != nil {
			if ms, err := s.Models(r.Context(), kind); err == nil {
				for _, m := range ms {
					if m.ID != "" {
						wa.Models = append(wa.Models, m.ID)
					}
				}
			}
		}
		installed = append(installed, wa)
	}

	var skillNames []string
	if s.Ext != nil {
		if items, err := s.Ext.List(r.Context(), nil); err == nil {
			seen := map[string]bool{}
			for _, it := range items {
				if it.Type == ext.Skill && it.Name != "" && !seen[it.Name] {
					seen[it.Name] = true
					skillNames = append(skillNames, it.Name)
				}
			}
			slices.Sort(skillNames)
		}
	}

	var roleList []WorkspaceRole
	if ci.Project.Root != "" {
		if rfs, err := board.ListRoles(ci.Project.Root); err == nil {
			for _, rf := range rfs {
				roleList = append(roleList, WorkspaceRole{Slug: rf.Slug, Kind: rf.Kind, Note: rf.Note})
			}
		}
	}

	info := WorkspaceInfo{
		Mode:        mode,
		Project:     ci.Project.ID,
		ProjectName: ci.Project.Name,
		Device:      s.Device.Name,
		IsGit:       ci.Project.VCS == "git",
		Self: WorkspaceSelf{
			ID:     ci.Agent.ID,
			Kind:   ci.Agent.Kind,
			Model:  ci.Agent.Model,
			Effort: ci.Agent.Effort,
			Role:   ci.Agent.Role,
		},
		InstalledAgents: installed,
		Skills:          skillNames,
		Roles:           roleList,
		Note: fmt.Sprintf(
			"You only run as your own CLI (%s). Other providers (e.g. Antigravity/Gemini Neon, Claude Code, Codex, OpenCode) are separate agents that Tofu can launch via team_compose only when listed in installed_agents.",
			ci.Agent.Kind,
		),
	}
	writeJSON(w, http.StatusOK, info)
}

// teamCompose handles POST /internal/team/compose for MCP tool `team_compose` (ADR 0040).
func (s *Server) teamCompose(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name           string                `json:"name"`
		Reason         string                `json:"reason"`
		Roles          []session.ComposeRole `json:"roles"`
		MaxReviewLoops *int                  `json:"max_review_loops"`
		Timeout        int                   `json:"timeout"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	timeout := 5 * time.Minute
	if body.Timeout > 0 {
		timeout = time.Duration(body.Timeout) * time.Second
	}
	id, key := s.caller(r)
	res, err := s.Registry.ComposeTeam(r.Context(), id, key, session.ComposeTeamOpts{
		Name:           body.Name,
		Reason:         body.Reason,
		Roles:          body.Roles,
		MaxReviewLoops: body.MaxReviewLoops,
		Timeout:        timeout,
	})
	if err != nil {
		writeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
