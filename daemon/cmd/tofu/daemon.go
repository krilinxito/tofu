package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/krilinxito/tofu/daemon/internal/api"
	"github.com/krilinxito/tofu/daemon/internal/auth"
	"github.com/krilinxito/tofu/daemon/internal/config"
	"github.com/krilinxito/tofu/daemon/internal/cron"
	"github.com/krilinxito/tofu/daemon/internal/ext"
	"github.com/krilinxito/tofu/daemon/internal/integrate"
	"github.com/krilinxito/tofu/daemon/internal/mux"
	"github.com/krilinxito/tofu/daemon/internal/notify"
	"github.com/krilinxito/tofu/daemon/internal/paired"
	"github.com/krilinxito/tofu/daemon/internal/power"
	"github.com/krilinxito/tofu/daemon/internal/project"
	"github.com/krilinxito/tofu/daemon/internal/session"
	"github.com/krilinxito/tofu/daemon/internal/settings"
	"github.com/krilinxito/tofu/daemon/internal/store"
	"github.com/krilinxito/tofu/daemon/internal/sysinfo"
	"github.com/krilinxito/tofu/daemon/internal/tailnet"
	"github.com/krilinxito/tofu/daemon/internal/transcript"
)

var agentOrder = []string{"claude", "agy", "opencode", "codex", "shell"}

func newCLIProbe(cfg *config.Config, g integrate.Integrator) *integrate.CLIProbe {
	overrides := make(map[string]string, len(agentOrder))
	enabled := make(map[string]bool, len(agentOrder))
	for _, name := range agentOrder {
		enabled[name] = cfg.AgentEnabled(name)
		if a, ok := cfg.Agents[name]; ok && a.Command != "" {
			overrides[name] = a.Command
		}
	}
	return &integrate.CLIProbe{
		Integrator: g,
		Overrides:  overrides,
		Enabled:    enabled,
	}
}

type env struct {
	cfg     *config.Config
	confDir string
	dataDir string
	auth    *auth.Store
}

func loadEnv() (*env, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	confDir, err := config.ConfigDir()
	if err != nil {
		return nil, err
	}
	dataDir, err := config.DataDir()
	if err != nil {
		return nil, err
	}
	return &env{cfg: cfg, confDir: confDir, dataDir: dataDir, auth: auth.NewStore(filepath.Join(confDir, "token"))}, nil
}

func (e *env) backend() (mux.Backend, error) {
	return mux.New(mux.Options{
		Backend: e.cfg.Mux.Backend, Binary: e.cfg.Mux.Binary, ServerName: e.cfg.Mux.ServerName, ConfigDir: e.confDir,
	})
}

func runDaemon(args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("daemon takes no arguments")
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo})))
	e, err := loadEnv()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	if _, err := e.auth.Ensure(); err != nil {
		return fmt.Errorf("token: %w", err)
	}
	st, err := store.Open(filepath.Join(e.dataDir, "tofu.db"))
	if err != nil {
		return err
	}
	defer st.Close()
	projects := project.NewManager(st, filepath.Join(e.dataDir, "scratch"))
	if err := projects.Bootstrap(ctx, e.cfg.Projects); err != nil {
		return err
	}
	// Before touching any agent: a second daemon must leave the first one's alone.
	ln, err := net.Listen("tcp", e.cfg.Listen)
	if err != nil {
		return fmt.Errorf("listen %s (is another daemon running?): %w", e.cfg.Listen, err)
	}
	defer ln.Close()
	mx, err := e.backend()
	if err != nil {
		return err
	}
	if err := mx.EnsureServer(ctx); err != nil {
		return err
	}

	exePath, _ := os.Executable()
	// Agents run `tofu` in their shells; the installer doesn't put it on PATH (ADR 0047).
	os.Setenv("PATH", pathWithTofu(os.Getenv("PATH"), exePath))
	mcpIntegrator := integrate.Integrator{Home: userHome(), Exe: exePath, ClaudeDir: os.Getenv("CLAUDE_CONFIG_DIR")}
	cliProbe := newCLIProbe(e.cfg, mcpIntegrator)
	agents := cliProbe.InstalledAgents(true)
	cmds := cliProbe.Commands(false)
	if installed := integrate.EnsureDefaultSkills(userHome(), os.Getenv("CLAUDE_CONFIG_DIR"), agents); len(installed) > 0 {
		for _, ch := range installed {
			slog.Info("installed default tofu skill", "path", ch.Path)
		}
	}
	set, err := settings.New(ctx, st, e.cfg)
	if err != nil {
		return err
	}
	tDirs := append(transcript.DefaultDirs(userHome(), os.Getenv("CLAUDE_CONFIG_DIR")), filepath.Join(e.dataDir, "acp-transcripts"))
	reg := session.New(session.Deps{
		Store: st, Mux: mx, Device: e.cfg.Device.Name, Tags: e.cfg.Device.Tags, APIURL: e.cfg.APIURL(),
		Commands:        cmds,
		DynamicCommands: func() map[string]string { return cliProbe.Commands(false) },
		Transcripts: tDirs,
		DataDir:     e.dataDir,
		TofuExe:     exePath,
		Runtime:     func() settings.RuntimeSettings { return set.Get().Runtime },
		Budget: func() store.Budget {
			b := set.Get().Budget
			return store.Budget{
				WarnPct:     b.WarnPct,
				StopPct:     b.StopPct,
				SubWarnPct:  b.SubWarnPct,
				WeekWarnPct: b.WeekWarnPct,
				WeekStopPct: b.WeekStopPct,

				AccountWeekStopPct: b.AccountWeekStopPct,
			}
		},
		TeamAutoStart:     func() bool { return set.Get().Teams.AutoStart },
		AutoTrustProjects: func() bool { return set.Get().AutoTrustProjects },
		Fallback:          func() settings.Fallback { return set.Get().Fallback },
	})
	defer reg.CloseACP()
	if err := reg.Reconcile(ctx); err != nil {
		slog.Warn("initial reconcile", "err", err)
	}
	go reg.Watch(ctx, 2*time.Second,
		func() int { return set.Get().SessionsRetentionDays },
		func() int { return set.Get().AttachmentsRetentionDays },
	)
	sched := cron.New(st, reg, nil)
	go sched.Watch(ctx)

	// Remote access (§12 S3) is limited to owner_login; by default that's the
	// Tailscale login this device is signed in with. Refresh dynamically if the
	// daemon booted before Tailscale finished connecting.
	tsCache := newTailnetCache(ctx, e.cfg.OwnerLogin)
	if tsCache.Owner() == "" {
		slog.Warn("no owner_login and no Tailscale login yet: will re-probe Tailscale automatically once connected")
	} else if e.cfg.OwnerLogin == "" {
		slog.Info("owner_login not set; using this device's Tailscale login")
	}
	phones, err := notify.NewBook(ctx, st)
	if err != nil {
		return err
	}
	vapid, err := notify.LoadOrCreateVAPID(ctx, st, tsCache.URL())
	if err != nil {
		slog.Warn("vapid key init failed; PWA web push disabled", "err", err)
	} else {
		vapid.SubjectFunc = tsCache.URL
	}
	notifier := notify.New(notify.Deps{
		Settings: set.Get, Sender: notify.Ntfy{VAPID: vapid}, Device: e.cfg.Device.Name,
		URL: tsCache.URL(), URLFunc: tsCache.URL,
		Phones: phones.List, Forget: phones.Forget,
	})
	sched.Notify = notifier.SendAlert
	devices, err := paired.New(ctx, st)
	if err != nil {
		return err
	}
	// A revoked device's phone stops getting notifications (ADR 0019).
	devices.OnRevoke = func(ctx context.Context, id string) {
		if err := phones.ForgetDevice(ctx, id); err != nil {
			slog.Warn("forget a revoked device's phone", "err", err)
		}
	}
	keeper := power.NewKeeper(power.New(), set.Get, nil)
	defer keeper.Stop()
	go watchSessions(ctx, reg, notifier, keeper)

	vapidPub := ""
	if vapid != nil {
		vapidPub = vapid.PublicKey
	}
	srv := &api.Server{
		Settings: set, Notifier: notifier, Phones: phones, VAPIDPublic: vapidPub, Power: keeper,
		Registry: reg, Projects: projects, Auth: e.auth, Paired: devices,
		OwnerLogin: e.cfg.OwnerLogin, OwnerFunc: tsCache.Owner, URLFunc: tsCache.URL, Ctx: ctx,
		Origins: api.OriginPolicy{Extra: e.cfg.CORSOrigins},
		Home:      userHome(),
		Ext:       extensions(e.dataDir),
		Cron:      sched,
		Resources: sysinfo.NewSampler(),
		Models:    (&modelList{}).get,
		DeviceAgents: func() []string {
			return cliProbe.InstalledAgents(false)
		},
		CLIStatus:  cliProbe.Status,
		CLIConnect: cliProbe.Connect,
		MCPStatus: func(c context.Context) []integrate.MCPStatus {
			out := make([]integrate.MCPStatus, 0, len(integrate.MCPAgents))
			for _, k := range integrate.MCPAgents {
				st := mcpIntegrator.CheckMCP(c, k, integrate.MCPOpts{})
				if st.Installed {
					out = append(out, st)
				}
			}
			return out
		},
		MCPReconnect: func(c context.Context) []integrate.MCPStatus {
			out := make([]integrate.MCPStatus, 0, len(integrate.MCPAgents))
			for _, k := range integrate.MCPAgents {
				st := mcpIntegrator.EnsureMCP(c, k, false, true, integrate.MCPOpts{})
				if st.Installed {
					out = append(out, st)
				}
			}
			return out
		},
		Peers:   tailnet.Peers,
		Stop:    stop,
		Device: api.DeviceInfo{
			Name: e.cfg.Device.Name, Version: Version, Tags: e.cfg.Device.Tags, Mux: mx.Name(), Agents: agents, URL: tsCache.URL(),
		},
	}
	hs := &http.Server{Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		hs.Shutdown(sctx)
	}()
	slog.Info("tofu daemon", "version", Version, "listen", e.cfg.Listen, "mux", mx.Name(),
		"retention_days", e.cfg.Retention(), "config", e.confDir, "data", e.dataDir)
	if err := hs.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	// Agents keep running in the multiplexer (AGENTS.md hard rule 3).
	slog.Info("daemon stopped; agent sessions left running")
	return nil
}

// pathWithTofu puts the folder of this tofu first on PATH, so the agents the
// daemon starts run the version it speaks with. A binary by another name (a
// development build) adds nothing: `tofu` wouldn't find it.
func pathWithTofu(path, exe string) string {
	name := strings.ToLower(filepath.Base(exe))
	if name != "tofu" && name != "tofu.exe" {
		return path
	}
	dir := filepath.Dir(exe)
	if list := filepath.SplitList(path); len(list) > 0 && strings.EqualFold(filepath.Clean(list[0]), dir) {
		return path
	} else if len(list) == 0 {
		return dir
	}
	return dir + string(os.PathListSeparator) + path
}

// watchSessions keeps notifications and the device's sleep in step with what
// the agents do.
func watchSessions(ctx context.Context, reg *session.Registry, n *notify.Watcher, k *power.Keeper) {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		live, err := reg.List(ctx, "", false)
		if err == nil {
			k.Look(live)
			n.Look(ctx, live)
		} else if ctx.Err() == nil {
			slog.Warn("watch sessions", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// extensions reads and installs the agents' extensions (ADR 0013).
func extensions(dataDir string) *ext.Manager {
	h := userHome()
	if h == "" {
		return nil
	}
	return &ext.Manager{
		Home: h, ClaudeDir: os.Getenv("CLAUDE_CONFIG_DIR"), Run: ext.Exec, Installed: ext.HasCommand,
		BackupDir: filepath.Join(dataDir, "backups"), MarksFile: filepath.Join(dataDir, "extensions-local.json"),
	}
}

// tailnetCache caches this machine's Tailscale URL and owner login and
// automatically re-probes Tailscale (throttled to every 5s) when the daemon
// booted before tailscaled came online.
type tailnetCache struct {
	mu           sync.Mutex
	ctx          context.Context
	staticOwner  string
	self         tailnet.Self
	lastProbe    time.Time
}

func newTailnetCache(ctx context.Context, staticOwner string) *tailnetCache {
	c := &tailnetCache{ctx: ctx, staticOwner: staticOwner}
	c.probe()
	return c
}

func (c *tailnetCache) probe() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.self.URL() != "" && (c.staticOwner != "" || c.self.Login != "") {
		return
	}
	if !c.lastProbe.IsZero() && time.Since(c.lastProbe) < 5*time.Second {
		return
	}
	c.lastProbe = time.Now()
	pctx, cancel := context.WithTimeout(c.ctx, 2*time.Second)
	defer cancel()
	if s, ok := tailnet.Status(pctx); ok {
		c.self = s
	}
}

func (c *tailnetCache) URL() string {
	c.probe()
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.self.URL()
}

func (c *tailnetCache) Owner() string {
	if c.staticOwner != "" {
		return c.staticOwner
	}
	c.probe()
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.self.Login
}

// userHome is the folder the project picker may browse (ADR 0006).
func userHome() string {
	h, err := os.UserHomeDir()
	if err != nil {
		slog.Warn("no home folder: the project folder picker is disabled", "err", err)
		return ""
	}
	return h
}
