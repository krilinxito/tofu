// Package api serves Tofu's REST and WebSocket API (DESIGN §11).
package api

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"runtime"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/krilinxito/tofu/daemon/internal/agent"
	"github.com/krilinxito/tofu/daemon/internal/auth"
	"github.com/krilinxito/tofu/daemon/internal/cron"
	"github.com/krilinxito/tofu/daemon/internal/errs"
	"github.com/krilinxito/tofu/daemon/internal/ext"
	"github.com/krilinxito/tofu/daemon/internal/files"
	"github.com/krilinxito/tofu/daemon/internal/integrate"
	"github.com/krilinxito/tofu/daemon/internal/notify"
	"github.com/krilinxito/tofu/daemon/internal/paired"
	"github.com/krilinxito/tofu/daemon/internal/power"
	"github.com/krilinxito/tofu/daemon/internal/project"
	"github.com/krilinxito/tofu/daemon/internal/ptybridge"
	"github.com/krilinxito/tofu/daemon/internal/session"
	"github.com/krilinxito/tofu/daemon/internal/settings"
	"github.com/krilinxito/tofu/daemon/internal/sysinfo"
	"github.com/krilinxito/tofu/daemon/internal/tailnet"
)

type Server struct {
	Registry *session.Registry
	Projects *project.Manager
	Auth     *auth.Store
	// Paired is the devices paired with this daemon (ADR 0019); nil = only
	// the token file works, and only from this computer.
	Paired     *paired.Registry
	OwnerLogin string
	// OwnerFunc and URLFunc resolve live Tailscale owner login and https URL
	// dynamically when the daemon started before Tailscale finished connecting.
	OwnerFunc func() string
	URLFunc   func() string
	Device    DeviceInfo
	Origins    OriginPolicy
	Settings   *settings.Manager
	Notifier   *notify.Watcher
	// Phones get notifications by push (ADR 0014); nil = none.
	Phones *notify.Book
	// VAPIDPublic is the daemon's base64url P-256 public key for PWA Web Push (ADR 0031).
	VAPIDPublic string
	Power       *power.Keeper
	// Peers lists the owner's other machines; nil = none.
	Peers func(context.Context) []tailnet.Peer
	// Stop ends the daemon; nil = it can't be asked to.
	Stop func()
	// Home is the folder the picker may browse (ADR 0006); "" disables it.
	Home string
	// Ext reads and installs the agents' extensions (ADR 0013); nil = off.
	Ext *ext.Manager
	// Cron manages user-scheduled crons and recipes (ADR 0027); nil = off.
	Cron *cron.Scheduler
	// Resources reports cached CPU/RAM/GPU metrics; created on demand if nil.
	Resources *sysinfo.Sampler
	// Models lists the models an agent kind can start with; nil = none known.
	Models func(ctx context.Context, kind string) ([]Model, error)
	// MCPStatus and MCPReconnect inspect or re-register `tofu mcp` via official CLIs (ADR 0036).
	MCPStatus    func(ctx context.Context) []integrate.MCPStatus
	MCPReconnect func(ctx context.Context) []integrate.MCPStatus
	// DeviceAgents returns the live list of installed & enabled agents for GET /device.
	DeviceAgents func() []string
	// CLIStatus and CLIConnect inspect installed CLIs (binary, version, hooks, MCP)
	// and perform 1-click onboarding (ADR 0040).
	CLIStatus  func(ctx context.Context, refresh bool) []integrate.CLIStatus
	CLIConnect func(ctx context.Context, agents []string) []integrate.CLIStatus
	// Ctx ends PTY bridges when the daemon shuts down.
	Ctx context.Context
	// Attach serves a PTY bridge; replaced in tests.
	Attach func(ctx context.Context, conn *websocket.Conn, argv []string, cols, rows int) error
	// TokenRecheck is how often open WebSockets check their token; 0 = 2 s.
	TokenRecheck time.Duration

	links    links
	previews previewStore
	changes  files.ChangeTracker
}

type DeviceInfo struct {
	Name    string   `json:"name"`
	OS      string   `json:"os"`
	Version string   `json:"version"`
	Tags    []string `json:"tags"`
	Mux     string   `json:"mux"`
	Agents  []string `json:"agents"`
	URL     string   `json:"url"` // tailnet https address, "" if unknown
}

// ui holds the built web app (web/dist, copied by scripts/build). Only a
// .gitkeep is committed, so a daemon built without the web app serves a hint.
//
//go:embed all:ui
var uiFS embed.FS

func (s *Server) Handler() http.Handler {
	if s.Ctx == nil {
		s.Ctx = context.Background()
	}
	if s.Attach == nil {
		s.Attach = ptybridge.Serve
	}
	const v1 = "/api/v1"
	const agentPath = v1 + "/sessions/{s}/agents/{a}"
	api := http.NewServeMux()
	api.HandleFunc("GET "+v1+"/device", s.device)
	api.HandleFunc("GET "+v1+"/device/resources", s.deviceResources)
	api.HandleFunc("POST "+v1+"/wol", s.sendWOL)
	api.HandleFunc("GET "+v1+"/peers", s.peers)
	api.HandleFunc("GET "+v1+"/usage", s.usage)
	api.HandleFunc("POST "+v1+"/usage/refresh", s.usageRefresh)
	api.HandleFunc("GET "+v1+"/usage/audit", s.usageAudit)
	api.Handle("POST "+v1+"/stop", loopbackOnly(http.HandlerFunc(s.stop)))
	api.HandleFunc("GET "+v1+"/settings", s.getSettings)
	api.HandleFunc("PATCH "+v1+"/settings", s.patchSettings)
	api.HandleFunc("GET "+v1+"/mcp/status", s.mcpStatus)
	api.HandleFunc("POST "+v1+"/mcp/reconnect", s.mcpReconnect)
	api.HandleFunc("GET "+v1+"/cli/status", s.cliStatus)
	api.HandleFunc("POST "+v1+"/cli/connect", s.cliConnect)
	api.HandleFunc("POST "+v1+"/notify/test", s.testNotify)
	api.HandleFunc("POST "+v1+"/pair/codes", s.newPairCode)
	api.HandleFunc("GET "+v1+"/devices", s.listDevices)
	api.HandleFunc("PATCH "+v1+"/devices/{id}", s.renameDevice)
	api.HandleFunc("DELETE "+v1+"/devices/{id}", s.revokeDevice)
	api.HandleFunc("GET "+v1+"/phones", s.listPhones)
	api.HandleFunc("POST "+v1+"/phones", s.addPhone)
	api.HandleFunc("DELETE "+v1+"/phones/{id}", s.removePhone)
	api.HandleFunc("GET "+v1+"/push/vapid", s.vapidKey)

	api.HandleFunc("GET "+v1+"/projects", s.listProjects)
	api.HandleFunc("POST "+v1+"/projects", s.addProject)
	api.HandleFunc("PATCH "+v1+"/projects/{p}", s.patchProject)
	api.HandleFunc("GET "+v1+"/models/{kind}", s.listModels)
	api.HandleFunc("GET "+v1+"/blueprints", s.listBlueprints)
	api.HandleFunc("POST "+v1+"/blueprints", s.saveBlueprint)
	api.HandleFunc("PUT "+v1+"/blueprints/{id}", s.saveBlueprint)
	api.HandleFunc("DELETE "+v1+"/blueprints/{id}", s.deleteBlueprint)
	api.HandleFunc("GET "+v1+"/projects/{p}/blueprints", s.projectBlueprints)
	api.HandleFunc("POST "+v1+"/projects/{p}/blueprints", s.exportBlueprint)
	api.HandleFunc("GET "+v1+"/crons", s.listCrons)
	api.HandleFunc("POST "+v1+"/crons", s.saveCron)
	api.HandleFunc("PUT "+v1+"/crons/{id}", s.saveCron)
	api.HandleFunc("DELETE "+v1+"/crons/{id}", s.deleteCron)
	api.HandleFunc("POST "+v1+"/crons/{id}/run", s.runCron)
	api.HandleFunc("GET "+v1+"/crons/{id}/runs", s.listCronRuns)
	api.HandleFunc("GET "+v1+"/recipes", s.listRecipes)
	api.HandleFunc("POST "+v1+"/recipes", s.saveRecipe)
	api.HandleFunc("PUT "+v1+"/recipes/{id}", s.saveRecipe)
	api.HandleFunc("DELETE "+v1+"/recipes/{id}", s.deleteRecipe)
	api.HandleFunc("POST "+v1+"/sessions/{s}/handoffs/{h}", s.approveHandoff)
	api.HandleFunc("POST "+v1+"/sessions/{s}/handoffs/{h}/relay", s.relayHandoff)
	api.HandleFunc("POST "+v1+"/sessions/{s}/handoffs/{h}/verify", s.verifyHandoff)
	api.HandleFunc("GET "+v1+"/sessions/{s}/history", s.history)
	api.HandleFunc("POST "+v1+"/sessions/{s}/notes", s.addSessionNote)
	api.HandleFunc("DELETE "+v1+"/sessions/{s}/notes/{id}", s.deleteSessionNote)
	api.HandleFunc("GET "+v1+"/sessions/{s}/messages", s.listSessionMessages)
	api.HandleFunc("POST "+v1+"/sessions/{s}/messages", s.addSessionMessage)
	api.HandleFunc("GET "+v1+"/projects/{p}/specs", s.listSpecs)
	api.HandleFunc("GET "+v1+"/projects/{p}/specs/{slug}", s.getSpec)
	api.HandleFunc("PUT "+v1+"/projects/{p}/specs/{slug}", s.putSpec)
	api.HandleFunc("DELETE "+v1+"/projects/{p}/specs/{slug}", s.deleteSpec)
	api.HandleFunc("GET "+v1+"/projects/{p}/checks", s.listChecks)
	api.HandleFunc("GET "+v1+"/projects/{p}/checks/{name}", s.getCheck)
	api.HandleFunc("PUT "+v1+"/projects/{p}/checks/{name}", s.putCheck)
	api.HandleFunc("DELETE "+v1+"/projects/{p}/checks/{name}", s.deleteCheck)
	api.HandleFunc("POST "+v1+"/projects/{p}/checks/run", s.runChecks)
	api.HandleFunc("GET "+v1+"/projects/{p}/roles", s.listRoles)
	api.HandleFunc("GET "+v1+"/projects/{p}/roles/{slug}", s.getRole)
	api.HandleFunc("PUT "+v1+"/projects/{p}/roles/{slug}", s.putRole)
	api.HandleFunc("DELETE "+v1+"/projects/{p}/roles/{slug}", s.deleteRole)
	api.HandleFunc("GET "+v1+"/projects/{p}/memories", s.listMemories)
	api.HandleFunc("POST "+v1+"/projects/{p}/memories", s.addMemory)
	api.HandleFunc("GET "+v1+"/projects/{p}/memories/{id}", s.getMemory)
	api.HandleFunc("DELETE "+v1+"/projects/{p}/memories/{id}", s.deleteMemory)
	api.HandleFunc("PATCH "+v1+"/sessions/{s}/team", s.updateTeam)
	api.HandleFunc("POST "+v1+"/sessions/{s}/team/roles/{role}/start", s.spawnTeamRole)
	api.HandleFunc("POST "+v1+"/sessions/{s}/team/pause", s.pauseTeam)
	api.HandleFunc("POST "+v1+"/sessions/{s}/team/approve", s.approveTeamStart)
	api.HandleFunc("POST "+v1+"/sessions/{s}/team/disband", s.disbandSessionTeam)
	api.HandleFunc("DELETE "+v1+"/projects/{p}", s.removeProject)
	api.HandleFunc("GET "+v1+"/projects/{p}/bundle", s.exportProjectBundle)
	api.HandleFunc("POST "+v1+"/projects/import", s.importProjectBundle)
	api.HandleFunc("GET "+v1+"/projects/{p}/diff", s.projectDiff)
	api.HandleFunc("POST "+v1+"/projects/{p}/git-init", s.initProjectGit)
	api.HandleFunc("GET "+v1+"/projects/{p}/tree", s.tree)
	api.HandleFunc("GET "+v1+"/projects/{p}/files", s.searchFiles)
	api.HandleFunc("GET "+v1+"/projects/{p}/changes", s.projectChanges)
	api.HandleFunc("POST "+v1+"/projects/{p}/changes/reset", s.resetProjectChanges)
	api.HandleFunc("GET "+v1+"/projects/{p}/worktrees", s.listWorktrees)
	api.HandleFunc("POST "+v1+"/projects/{p}/worktrees", s.addWorktree)
	api.HandleFunc("POST "+v1+"/projects/{p}/worktrees/{name}/merge", s.mergeWorktree)
	api.HandleFunc("DELETE "+v1+"/projects/{p}/worktrees/{name}", s.removeWorktree)
	api.HandleFunc("GET "+v1+"/projects/{p}/cards", s.listCards)
	api.HandleFunc("POST "+v1+"/projects/{p}/cards", s.addCard)
	api.HandleFunc("GET "+v1+"/projects/{p}/cards/{id}", s.getCard)
	api.HandleFunc("PUT "+v1+"/projects/{p}/cards/{id}", s.putCard)
	api.HandleFunc("DELETE "+v1+"/projects/{p}/cards/{id}", s.deleteCard)
	api.HandleFunc("POST "+v1+"/projects/{p}/cards/{id}/start", s.startCard)
	api.HandleFunc("GET "+v1+"/projects/{p}/roadmap", s.getRoadmap)
	api.HandleFunc("PUT "+v1+"/projects/{p}/roadmap", s.putRoadmap)
	api.HandleFunc("GET "+v1+"/extensions", s.listExtensions)
	api.HandleFunc("GET "+v1+"/extensions/{agent}/{type}/{name}", s.getExtension)
	api.HandleFunc("PUT "+v1+"/extensions/{agent}/{type}/{name}", s.putExtension)
	api.HandleFunc("PUT "+v1+"/extensions/{agent}/{type}/{name}/local", s.markExtension)
	api.HandleFunc("GET "+v1+"/projects/{p}/file", s.file)
	api.HandleFunc("PUT "+v1+"/projects/{p}/file", s.writeFile)
	api.HandleFunc("POST "+v1+"/projects/{p}/file/link", s.linkFile)
	api.HandleFunc("POST "+v1+"/projects/{p}/attachments", s.uploadProjectAttachment)
	api.HandleFunc("GET "+v1+"/projects/{p}/secrets", s.secrets)
	api.HandleFunc("PATCH "+v1+"/projects/{p}/secrets", s.changeSecret)
	api.HandleFunc("POST "+v1+"/projects/{p}/secrets/reveal", s.revealSecret)
	api.HandleFunc("GET "+v1+"/fs/dirs", s.dirs)
	api.HandleFunc("GET "+v1+"/preview/targets", s.previewTargets)
	api.HandleFunc("POST "+v1+"/preview/sessions", s.createPreviewSession)

	api.HandleFunc("GET "+v1+"/sessions", s.listSessions)
	api.HandleFunc("POST "+v1+"/sessions", s.createSession)
	api.HandleFunc("GET "+v1+"/sessions/{s}", s.getSession)
	api.HandleFunc("PATCH "+v1+"/sessions/{s}", s.patchSession)
	api.HandleFunc("POST "+v1+"/sessions/{s}/end", s.endSession)
	api.HandleFunc("DELETE "+v1+"/sessions/{s}", s.deleteSession)
	api.HandleFunc("POST "+v1+"/sessions/{s}/seen", s.seen)
	api.HandleFunc("GET "+v1+"/sessions/{s}/catchup", s.catchUp)
	api.HandleFunc("GET "+v1+"/events", s.events)

	api.HandleFunc("POST "+v1+"/sessions/{s}/agents", s.addAgent)
	api.HandleFunc("GET "+agentPath, s.getAgent)
	api.HandleFunc("DELETE "+agentPath, s.killAgent)
	api.HandleFunc("PATCH "+agentPath, s.patchAgent)
	api.HandleFunc("POST "+agentPath+"/input", s.input)
	api.HandleFunc("POST "+agentPath+"/images", s.uploadImage)
	api.HandleFunc("POST "+agentPath+"/attachments", s.uploadAttachment)
	api.HandleFunc("POST "+agentPath+"/keys", s.keys)
	api.HandleFunc("GET "+agentPath+"/screen", s.screen)
	api.HandleFunc("GET "+agentPath+"/transcript", s.transcript)
	api.HandleFunc("GET "+agentPath+"/transcript/image", s.transcriptImage)
	api.HandleFunc("GET "+agentPath+"/history", s.history)
	api.HandleFunc("GET "+agentPath+"/checkpoints", s.listCheckpoints)
	api.HandleFunc("POST "+agentPath+"/checkpoints", s.createCheckpoint)
	api.HandleFunc("GET "+agentPath+"/checkpoints/{id}/diff", s.previewCheckpoint)
	api.HandleFunc("POST "+agentPath+"/checkpoints/{id}/restore", s.restoreCheckpoint)
	api.HandleFunc("GET "+agentPath+"/prompt", s.prompt)
	api.HandleFunc("POST "+agentPath+"/prompt", s.answer)
	api.HandleFunc("POST "+agentPath+"/resume", s.resume)
	api.HandleFunc("POST "+agentPath+"/relay", s.relayAgent)
	api.HandleFunc("GET "+agentPath+"/pty", s.pty)

	api.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, http.StatusNotFound, "not_found", "no such endpoint")
	})

	// Called by the agents' hooks, at TOFU_API/internal/... (§9.4, §12 S7).
	internal := http.NewServeMux()
	internal.HandleFunc("POST /internal/hook/{kind}", s.report(agent.SourceHook))
	internal.HandleFunc("POST /internal/statusline/{kind}", s.report(agent.SourceStatusline))
	internal.HandleFunc("GET /internal/usage", s.agentUsage)
	internal.HandleFunc("GET /internal/workspace", s.internalWorkspace)
	internal.HandleFunc("GET /internal/team", s.teamList)
	internal.HandleFunc("POST /internal/team/compose", s.teamCompose)
	internal.HandleFunc("POST /internal/team/ask", s.teamAsk)
	internal.HandleFunc("GET /internal/team/wait", s.teamWait)
	internal.HandleFunc("POST /internal/team/clear", s.teamClear)
	internal.HandleFunc("POST /internal/team/cancel", s.teamCancel)
	internal.HandleFunc("GET /internal/team/diff", s.teamDiff)
	internal.HandleFunc("POST /internal/team/merge", s.teamMerge)
	internal.HandleFunc("POST /internal/team/verify", s.teamVerify)
	internal.HandleFunc("POST /internal/team/note", s.teamAddNote)
	internal.HandleFunc("DELETE /internal/team/note/{id}", s.teamDeleteNote)
	internal.HandleFunc("POST /internal/team/stop", s.teamStop)
	internal.HandleFunc("POST /internal/team/start", s.teamStart)
	internal.HandleFunc("POST /internal/team/disband", s.teamDisband)
	internal.HandleFunc("POST /internal/team/msg", s.teamSendMsg)
	internal.HandleFunc("GET /internal/team/inbox", s.teamInbox)
	internal.HandleFunc("GET /internal/mem", s.internalMemList)
	internal.HandleFunc("POST /internal/mem", s.internalMemAdd)
	internal.HandleFunc("GET /internal/mem/{id}", s.internalMemGet)
	internal.HandleFunc("DELETE /internal/mem/{id}", s.internalMemDelete)
	internal.HandleFunc("GET /internal/specs", s.internalSpecsList)
	internal.HandleFunc("GET /internal/specs/{slug}", s.internalSpecGet)
	internal.HandleFunc("PUT /internal/specs/{slug}", s.internalSpecPut)
	internal.HandleFunc("POST /internal/checks/run", s.internalChecksRun)
	internal.HandleFunc("GET /internal/roles", s.internalRolesList)
	internal.HandleFunc("GET /internal/roles/{slug}", s.internalRoleGet)
	internal.HandleFunc("PUT /internal/roles/{slug}", s.internalRolePut)
	internal.HandleFunc("DELETE /internal/roles/{slug}", s.internalRoleDelete)
	internal.HandleFunc("GET /internal/tasks", s.internalTasksList)
	internal.HandleFunc("POST /internal/tasks", s.internalTasksAdd)
	internal.HandleFunc("POST /internal/tasks/{id}/claim", s.internalTasksClaim)
	internal.HandleFunc("POST /internal/tasks/{id}/done", s.internalTasksDone)
	internal.HandleFunc("POST /internal/tasks/{id}/block", s.internalTasksBlock)

	ownerFn := func() string {
		if s.OwnerLogin != "" {
			return s.OwnerLogin
		}
		if s.OwnerFunc != nil {
			return s.OwnerFunc()
		}
		return ""
	}
	root := http.NewServeMux()
	root.Handle("/internal/", loopbackOnly(internal))
	root.Handle("GET "+linkPath+"{link}/{name}", auth.OwnerOnlyFunc(ownerFn, http.HandlerFunc(s.linkedFile)))
	root.Handle(previewFramePath+"{id}", auth.OwnerOnlyFunc(ownerFn, http.HandlerFunc(s.servePreviewRoot)))
	root.Handle(previewFramePath+"{id}/{rest...}", auth.OwnerOnlyFunc(ownerFn, http.HandlerFunc(s.servePreview)))
	// The pairing code is the credential here, so no token (ADR 0019).
	root.Handle("POST "+v1+"/pair/redeem", s.Origins.cors(auth.OwnerOnlyFunc(ownerFn, http.HandlerFunc(s.redeem))))
	root.Handle("/api/", s.Origins.cors(auth.MiddlewareFunc(s.gate(), ownerFn, api)))
	// The web app holds no data; everything it shows comes from the
	// authenticated API.
	root.Handle("/", uiHandler(s.Origins.CSP()))
	return securityHeaders(root)
}

// uiHandler serves the web app with its CSP. Only here: file links and
// images (S13, S15) keep their own `sandbox` policy.
func uiHandler(csp string) http.Handler {
	ui, _ := fs.Sub(uiFS, "ui")
	if _, err := fs.Stat(ui, "index.html"); err != nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Security-Policy", csp)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			io.WriteString(w, `<!doctype html><title>Tofu</title><p style="font:16px system-ui;margin:3em">`+
				`The web app isn't built into this daemon. Run <code>scripts/build.sh</code>, or <code>pnpm dev</code> in <code>web/</code>.`)
		})
	}
	files := http.FileServerFS(ui)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", csp)
		// Hashed assets are immutable; index.html must always be fresh.
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		files.ServeHTTP(w, r)
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) device(w http.ResponseWriter, r *http.Request) {
	d := s.Device
	if s.DeviceAgents != nil {
		d.Agents = nonNil(s.DeviceAgents())
	}
	if d.URL == "" && s.URLFunc != nil {
		d.URL = s.URLFunc()
	}
	d.OS = runtime.GOOS
	writeJSON(w, http.StatusOK, d)
}

// --- helpers ---

func nonNil[T any](xs []T) []T {
	if xs == nil {
		return []T{}
	}
	return xs
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if err := dec.Decode(v); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "invalid JSON body: "+err.Error())
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": msg}})
}

func writeFail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errs.NotFound):
		writeErr(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, errs.BadRequest):
		writeErr(w, http.StatusBadRequest, "bad_request", err.Error())
	case errors.Is(err, errs.Conflict):
		writeErr(w, http.StatusConflict, "conflict", err.Error())
	case errors.Is(err, errs.Forbidden):
		code := "forbidden"
		if strings.Contains(err.Error(), "secret file") {
			code = "secret_file"
		}
		writeErr(w, http.StatusForbidden, code, err.Error())
	default:
		slog.Error("api", "err", err)
		writeErr(w, http.StatusInternalServerError, "internal", err.Error())
	}
}
