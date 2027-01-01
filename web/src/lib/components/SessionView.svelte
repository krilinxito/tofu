<script lang="ts">
  import { dialog } from '../dialog.svelte'
  import { ApiError } from '../api'
  import type { IconName } from '../icons'
  import Resizer from './Resizer.svelte'
  import { widths } from '../widths.svelte'
  import { teamLayout } from '../teamLayout.svelte'
  import { app } from '../state.svelte'
  import { ROW } from '../keys'
  import { agentStateText, ago, hasReader, inBackground, kindLabel, quietSince, sessionTitle, since, waitingLabel } from '../sessions'
  import type { Agent, Card, FactoryConfig, FallbackSettings, FallbackTarget, QuotaWindow, RoleFile, TeamMessage } from '../types'
  import { buildAgentMentions, type ParsedMention } from '../mentions'
  import { allRolePresets } from '../roles'
  import { FALLBACK_KINDS, formatTargetLabel, nextFallbackTarget, normalizeFallback } from '../fallback'
  import { codexModes, efforts, modeForKind, modelsOf, opencodeModes } from '../models.svelte'
  import { modelText, pct, poolName, raiseTarget, saveBudget, sessionUse, stopReason } from '../usage'
  import { pick, recall, remember, target } from '../tabs'
  import { canClear, clearAsk, clearCommand } from '../clear'
  import { downloadMarkdown, exportFilename, transcriptToMarkdown } from '../exportChat'
  import { messageQueue } from '../queue'
  import AddAgent from './AddAgent.svelte'
  import AgentIcon from './AgentIcon.svelte'
  import AgentSpec from './AgentSpec.svelte'
  import BudgetMeter from './BudgetMeter.svelte'
  import Cat from './Cat.svelte'
  import CatchUpBar from './CatchUpBar.svelte'
  import CheckpointsPanel from './CheckpointsPanel.svelte'
  import ContextMeter from './ContextMeter.svelte'
  import DiffViewer, { type ReviewTarget } from './DiffViewer.svelte'
  import TeamAlertsFloat from './TeamAlertsFloat.svelte'
  import TeamBar from './TeamBar.svelte'
  import TeamProposalCard from './TeamProposalCard.svelte'
  import Dot from './Dot.svelte'
  import DesignCanvas from './DesignCanvas.svelte'
  import Files from './Files.svelte'
  import Icon from './Icon.svelte'
  import MemoryPanel from './MemoryPanel.svelte'
  import Reader from './Reader.svelte'
  import TeamPlace from './TeamPlace.svelte'
  import Subagents from './Subagents.svelte'
  import TerminalPane from './TerminalPane.svelte'
  import WorkDone from './WorkDone.svelte'

  let { device, id }: { device: string; id: string } = $props()

  const dev = $derived(app.dev(device))
  const s = $derived(app.session(device, id))
  const ended = $derived(!!s?.ended_at)
  // Its computer doesn't answer: what is shown is the last thing it said.
  const away = $derived(!ended && dev?.online === false)
  const willEnd = $derived(!!s && app.willEnd(device, s.id))
  let retrying = $state(false)
  async function retry() {
    retrying = true
    try {
      await app.retry(device)
    } finally {
      retrying = false
    }
  }
  async function endWhenBack() {
    const ok = await dialog.confirm({
      title: `End it when ${dev?.name ?? 'it'} is back?`,
      body: 'Its agents can’t be stopped while their computer is off or off the network. This app ends the session as soon as it reaches the computer again, if it is open then.',
      ok: 'End when back',
      mood: 'sleepy',
    })
    if (ok) app.endWhenBack(device, s?.id ?? id)
  }
  function hideHere() {
    app.hideHere(device, s?.id ?? id)
    app.route = { name: 'home' }
  }
  // Live agents; in an ended session, the ones with something to read.
  const agents = $derived((s?.agents ?? []).filter((a) => (ended ? a.kind !== 'shell' : a.state !== 'ended')))
  const resumable = $derived(ended ? [] : (s?.agents ?? []).filter((a) => a.resumable))

  let tab = $state('')
  let splitTab = $state('')
  let showFiles = $state(false)
  let showDiff = $state(false)
  let showCheckpoints = $state(false)
  let showMemory = $state(false)
  let showDone = $state(false) // what the agents have done
  let showCanvas = $state(false)
  let prefillTarget = $state<{ agentId: string; text: string; nonce: number } | null>(null)
  let showCatchUp = $state(false)
  let catchUpCheckedFor = ''
  let canvasExpanded = $state(false)
  let modeOpen = $state(false)
  let modeBusy = $state(false)
  let modeVerify = $state('')
  let modeQuiet = $state(true)
  let modeClaudeCap = $state(65)
  let modeAgyCap = $state(80)
  let modePerm = $state<'bypass' | 'auto' | 'accept-edits'>('bypass')
  let modeAutoClaude = $state(true)
  let modeSendHandoff = $state(true)
  let modeHandoffText = $state('')
  let factoryCards = $state<Card[]>([])
  let factoryMessages = $state<TeamMessage[]>([])
  let factoryWindows = $state<QuotaWindow[]>([])
  let resumingId = $state('')
  let resumingAgentId = $state('')
  let fallbackCfg = $state<FallbackSettings | null>(null)
  let relayingId = $state('')
  let relayModalAgent = $state<Agent | null>(null)
  let relayKind = $state('agy')
  let relayModel = $state<string | undefined>(undefined)
  let relayEffort = $state<string | undefined>(undefined)
  let relayMode = $state<string | undefined>(undefined)
  let acpCfgOpen = $state(false)
  let acpCfgBusy = $state(false)
  let acpCfgModel = $state('')
  let acpCfgEffort = $state('')
  let acpCfgMode = $state('')
  let roleFiles = $state<RoleFile[]>([])
  let openFileTarget = $state<{ path: string; nonce: number } | null>(null)
  let addOpen = $state(false)
  let moreOpen = $state(false)
  let agentMenuOpen = $state(false)
  let adding = $state('') // the kind in the Add agent dialog
  let editing = $state(false)
  let title = $state('')
  let ctrl = $state(false)
  let error = $state('')
  let exporting = $state(false)
  let panes: Record<string, TerminalPane> = $state({})
  let dismissedRot = $state<Record<string, boolean>>({})
  let dismissedQuiet = $state<Record<string, number>>({}) // agent id → the quiet it was hidden for
  const effectiveDock = $derived(app.narrow ? 'top' : teamLayout.dock)
  const catNavOpen = $derived(Boolean(s?.team && !app.narrow && teamLayout.open))

  function contextRatio(a: Agent): number {
    return a.context && a.context.size > 0 ? a.context.used / a.context.size : 0
  }

  $effect(() => {
    for (const a of agents) {
      if (dismissedRot[a.id] && contextRatio(a) < 0.4) {
        delete dismissedRot[a.id]
      }
    }
  })

  // Session-level fallback queue drainer: delivers queued messages to idle agents
  // whose Reader is NOT currently mounted (terminal view, background tabs, or codex/opencode).
  let queueTick = $state(0)
  const drainingBg = new Set<string>()
  $effect(() => messageQueue.subscribe(() => queueTick++))
  $effect(() => {
    void queueTick
    if (!dev || !s || ended || away) return
    const readerActive = (a: Agent) =>
      hasReader(a) &&
      view(a) === 'reader' &&
      !reading[a.id] &&
      (a.id === tab || (splitting && a.id === splitTab))
    for (const a of agents) {
      if (a.state !== 'idle' || a.stopped || readerActive(a) || drainingBg.has(a.id)) continue
      if (messageQueue.pausedError(a.id) || !messageQueue.list(a.id).length) continue
      const next = messageQueue.shift(a.id)
      if (!next) continue
      drainingBg.add(a.id)
      const sessionId = s.id
      const api = dev.api
      api
        .send(sessionId, a.id, next.text)
        .catch((e) => {
          const msg = e instanceof Error ? e.message : String(e)
          messageQueue.unshift(a.id, next)
          messageQueue.pause(a.id, msg)
        })
        .finally(() => {
          drainingBg.delete(a.id)
        })
    }
  })

  // The subagent being read, per agent.
  let reading = $state<Record<string, string>>({})
  const view = (a: Agent) => (a.state === 'ended' ? 'reader' : app.view(a))
  const current = $derived(agents.find((a) => a.id === tab))

  function toggle(a: Agent) {
    app.views[a.id] = view(a) === 'reader' ? 'terminal' : 'reader'
    delete reading[a.id]
  }

  // One tab per agent (DESIGN §13.1); the one shown is remembered per session.
  const ids = $derived(agents.map((a) => a.id))
  $effect(() => {
    // A fallback is not remembered: while the daemon restarts an agent can be
    // missing for a moment, and its tab comes back with it.
    const t = pick(ids, tab, recall(device, id))
    if (t !== tab) tab = t
  })
  function show(agentId: string) {
    remember(device, id, agentId)
    tab = agentId
  }
  $effect(() => {
    if (splitTab && (!ids.includes(splitTab) || splitTab === tab || app.narrow)) splitTab = ''
  })
  const splitting = $derived(!app.narrow && !!splitTab && splitTab !== tab && ids.includes(splitTab))
  // Two agents of a kind are told apart by a number.
  const names = $derived.by(() => {
    const n: Record<string, number> = {}
    const out: Record<string, string> = {}
    // In an orchestra an agent goes by its role.
    const key = (a: Agent) => a.role || a.kind
    for (const a of agents) {
      n[key(a)] = (n[key(a)] ?? 0) + 1
      const label = a.role ? a.role[0].toUpperCase() + a.role.slice(1) : (kindLabel[a.kind] ?? a.kind)
      out[a.id] = agents.filter((b) => key(b) === key(a)).length > 1 ? `${label} ${n[key(a)]}` : label
    }
    return out
  })

  function select(to: string, focus = false, asSplit = false) {
    if (asSplit && !app.narrow && to !== tab) {
      splitTab = splitTab === to ? '' : to
      return
    }
    if (to === splitTab) splitTab = tab
    show(to)
    const a = agents.find((x) => x.id === to)
    if (focus && a && view(a) === 'terminal') requestAnimationFrame(() => panes[to]?.focus())
  }

  function toggleSplit() {
    if (splitting) {
      splitTab = ''
      return
    }
    const other = agents.find((a) => a.id !== tab)
    if (other) splitTab = other.id
  }

  function peersOf(agentId: string) {
    return agents
      .filter((x) => x.id !== agentId && x.kind !== 'shell' && x.state !== 'ended' && !x.stopped)
      .map((x) => ({ id: x.id, label: names[x.id] ?? kindLabel[x.kind] ?? x.kind, kind: x.kind }))
  }

  async function handoffTo(from: Agent, targetId: string, body: string) {
    if (!dev || !s) return
    const target = agents.find((x) => x.id === targetId)
    if (!target || target.state === 'ended' || target.stopped) return
    const fromName = names[from.id] ?? kindLabel[from.kind] ?? from.kind
    const toName = names[target.id] ?? kindLabel[target.kind] ?? target.kind
    const msg = `From ${fromName}:\n\n${body.trim()}`
    if (!app.narrow && target.id !== tab && target.id !== splitTab) {
      splitTab = target.id
    }
    if (target.state === 'working' || target.state === 'starting') {
      messageQueue.enqueue(target.id, msg)
      app.notify(`Queued for ${toName} (sends when idle)`, 'happy')
      return
    }
    try {
      await dev.api.send(s.id, target.id, msg)
      app.notify(`Sent to ${toName}`, 'happy')
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    }
  }
  // Alt+1…9 and Ctrl+Tab switch agents, also from inside a terminal.
  $effect(() => {
    const onkey = (e: KeyboardEvent) => {
      if (ids.length < 2 || adding) return
      const to = target(ids, tab, e)
      if (!to) return
      e.preventDefault()
      e.stopPropagation()
      select(to, true)
    }
    window.addEventListener('keydown', onkey, true)
    return () => window.removeEventListener('keydown', onkey, true)
  })

  // Auto-show zero-token Catch-Up bar when returning after >5m with new activity (ADR 0039).
  const VISITED_KEY = 'tofu.session.visited'
  function readVisited(): Record<string, number> {
    try {
      const raw = localStorage.getItem(VISITED_KEY)
      return raw ? (JSON.parse(raw) as Record<string, number>) : {}
    } catch {
      return {}
    }
  }
  function writeVisited(key: string, ts: number) {
    try {
      const map = readVisited()
      map[key] = ts
      const entries = Object.entries(map)
      if (entries.length > 200) {
        entries.sort((a, b) => b[1] - a[1])
        localStorage.setItem(VISITED_KEY, JSON.stringify(Object.fromEntries(entries.slice(0, 150))))
      } else {
        localStorage.setItem(VISITED_KEY, JSON.stringify(map))
      }
    } catch {
      /* ignore storage errors */
    }
  }
  $effect(() => {
    const sess = s
    if (!sess) return
    const key = `${device}\0${sess.id}`
    const nowSec = Math.floor(Date.now() / 1000)
    if (catchUpCheckedFor !== key) {
      catchUpCheckedFor = key
      const prev = readVisited()[key] ?? 0
      if (prev > 0 && nowSec - prev > 300 && (sess.updated_at ?? 0) > prev) {
        showCatchUp = true
      }
      writeVisited(key, nowSec)
    }
    return () => {
      writeVisited(key, Math.floor(Date.now() / 1000))
    }
  })

  async function sendDeepRecap() {
    if (!dev || !s || !current || current.kind === 'shell' || current.state === 'ended' || current.stopped) return
    showCatchUp = false
    const prompt =
      'Give me a concise catch-up recap: what you changed, current test/check status, open blockers or decisions needed, and the next concrete step.'
    try {
      await dev.api.send(s.id, current.id, prompt)
      app.notify('Requested recap from agent', 'happy')
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    }
  }

  // Having the session on screen is what "seen" means.
  const unseen = $derived(agents.some((a) => a.attention))
  $effect(() => {
    void app.wake
    if (unseen && !document.hidden && s) app.seen(device, s.id)
  })

  const cleanErr = (e: unknown) =>
    e instanceof Error ? e.message.replace(/^(conflict|bad request|not found|forbidden): /i, '') : String(e)

  async function act(f: () => Promise<unknown>) {
    error = ''
    try {
      await f()
      if (dev) await app.refreshDev(dev)
    } catch (e) {
      error = cleanErr(e)
    }
  }

  const addAgent = (kind: string) => {
    addOpen = false
    // Coding agents get a task, a worktree and a budget; a shell starts as is.
    if (kind !== 'shell') {
      adding = kind
      return
    }
    act(async () => {
      const a = await dev!.api.addAgent(s!.id, { kind })
      show(a.id)
    })
  }
  const added = (a: Agent) => {
    adding = ''
    show(a.id)
    if (dev) app.refreshDev(dev)
  }
  const raise = (a: Agent) => act(() => saveBudget(dev!.api, s!.id, a.id, raiseTarget(a).patch))
  async function resume(a: Agent) {
    if (!dev || !s || resumingAgentId === a.id) return
    addOpen = false
    resumingAgentId = a.id
    error = ''
    try {
      await dev.api.resumeAgent(s.id, a.id)
      show(a.id)
      await app.refreshDev(dev)
    } catch (e) {
      // Idempotent UI: if the agent is already running (double-click or background relink),
      // simply select it and refresh instead of showing a confusing conflict banner.
      if (e instanceof ApiError && e.status === 409 && /still running/i.test(e.message)) {
        show(a.id)
        await app.refreshDev(dev)
      } else {
        error = cleanErr(e)
      }
    } finally {
      if (resumingAgentId === a.id) resumingAgentId = ''
    }
  }

  // Load device fallback rules so 1-click Relay banners and toolbar know the next backup target.
  $effect(() => {
    const d = dev
    void app.wake
    if (!d || d.online === false) return
    let live = true
    d.api
      .settings()
      .then((res) => {
        if (live) fallbackCfg = normalizeFallback(res.fallback)
      })
      .catch(() => {})
    return () => {
      live = false
    }
  })

  function nextRelayFor(a: Agent): FallbackTarget | null {
    if (a.kind === 'shell') return null
    return nextFallbackTarget(a, s?.team, fallbackCfg ?? undefined, dev?.info?.agents)
  }

  function relayLabelFor(t: FallbackTarget): string {
    const ms = dev && t.kind !== 'shell' ? modelsOf(dev.api, dev.url, t.kind) : undefined
    return formatTargetLabel(t, ms)
  }

  function openRelayModal(a: Agent) {
    if (!dev || a.kind === 'shell') return
    const next = nextRelayFor(a)
    const installed = (dev.info?.agents ?? []).filter((k) => k !== 'shell')
    const defaultKind = next?.kind ?? installed.find((k) => k !== a.kind) ?? installed[0] ?? 'agy'
    relayModalAgent = a
    relayKind = defaultKind
    relayModel = next?.model
    relayEffort = next?.effort
    relayMode = next?.mode
  }

  async function relayAgentNow(a: Agent, explicit?: FallbackTarget) {
    if (!dev || !s || relayingId) return
    relayingId = a.id
    error = ''
    try {
      const opts = explicit
        ? {
            kind: explicit.kind,
            model: explicit.model || undefined,
            effort: explicit.effort || undefined,
            mode: explicit.mode || undefined,
          }
        : {}
      const res = await dev.api.relayAgent(s.id, a.id, opts)
      relayModalAgent = null
      await app.refreshDev(dev)
      if (splitTab === a.id) splitTab = res.agent.id
      show(res.agent.id)
      const lbl = relayLabelFor({
        kind: res.agent.kind,
        model: res.agent.model,
        effort: res.agent.effort,
      })
      app.notify(`Relayed to ${lbl}`, 'happy')
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      relayingId = ''
    }
  }
  // Refresh board card counts, failover mailbox notices, and quota windows for Factory / Morning Report.
  $effect(() => {
    const d = dev
    const sess = s
    if (!d || !sess?.factory?.enabled || d.online === false) {
      factoryCards = []
      factoryMessages = []
      factoryWindows = []
      return
    }
    let alive = true
    const load = () => {
      if (app.hidden) return
      d.api
        .cards(sess.project)
        .then((cs) => {
          if (alive) factoryCards = cs
        })
        .catch(() => {})
      d.api
        .sessionMessages(sess.id)
        .then((ms) => {
          if (alive) factoryMessages = ms
        })
        .catch(() => {})
      d.api
        .usage()
        .then((u) => {
          if (alive) factoryWindows = u.windows ?? []
        })
        .catch(() => {})
    }
    load()
    const timer = window.setInterval(load, 8000)
    return () => {
      alive = false
      clearInterval(timer)
    }
  })

  function resetClockFor(kind: string): string {
    const nowSec = Math.floor(Date.now() / 1000)
    const w = factoryWindows.find(
      (q) =>
        q.Window === '5h' &&
        q.Resets > nowSec &&
        ((kind === 'claude' && q.Pool === 'claude') || (kind === 'codex' && q.Pool === 'codex') || (kind === 'agy' && q.Pool.startsWith('agy'))),
    )
    if (!w) return ''
    return new Date(w.Resets * 1000).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })
  }

  const factoryFailover = $derived.by(() => {
    const paused = agents
      .filter((a) => a.stopped && a.state !== 'ended')
      .map((a) => ({ agent: a, label: names[a.id] ?? a.role ?? a.kind, resets: resetClockFor(a.kind) }))
    const otherActive =
      paused.length > 0 &&
      agents.some((a) => !a.stopped && a.state !== 'ended' && a.kind !== 'shell' && paused.every((p) => p.agent.kind !== a.kind))
    const resetMsgs = factoryMessages.filter((m) => m.from === 'tofu' && m.body.startsWith('Quota reset:'))
    const readyToResume: { agent: Agent; label: string }[] = []
    if (resetMsgs.length > 0) {
      for (const a of agents) {
        if (a.stopped || a.state === 'ended' || a.state === 'working' || a.state === 'starting' || a.kind === 'shell') continue
        const roleTag = `${a.role || a.kind} (${a.kind})`
        if (resetMsgs.some((m) => m.body.includes(roleTag))) {
          readyToResume.push({ agent: a, label: names[a.id] ?? a.role ?? a.kind })
        }
      }
    }
    return { paused, otherActive, readyToResume }
  })

  async function resumeAfterReset(a: Agent) {
    if (!dev || !s || resumingId) return
    resumingId = a.id
    error = ''
    try {
      const prompt =
        'My 5h quota reset. Check `tofu team inbox`, `tofu mem list`, and `tofu tasks list` to review everything the other agents completed while you were paused, then summarize what is ready to merge.'
      await dev.api.send(s.id, a.id, prompt)
      show(a.id)
      app.notify(`Resumed ${names[a.id] ?? a.role ?? a.kind} for review`, 'happy')
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      resumingId = ''
    }
  }

  const factoryStats = $derived.by(() => {
    let done = 0,
      doing = 0,
      blocked = 0,
      todo = 0
    for (const c of factoryCards) {
      if (c.status === 'done') done++
      else if (c.status === 'doing') doing++
      else if (c.status === 'blocked') blocked++
      else if (c.status === 'todo') todo++
    }
    const use = sessionUse(agents)
    const working = agents.some((a) => a.state === 'working' || a.state === 'starting')
    return { done, doing, blocked, todo, total: factoryCards.length, use, working }
  })

  const designTarget = $derived(
    current && current.kind !== 'shell' && current.state !== 'ended' && !current.stopped
      ? current
      : agents.find((a) => a.kind !== 'shell' && a.state !== 'ended' && !a.stopped) ?? null,
  )

  const reviewTargets = $derived<ReviewTarget[]>(
    ended || away
      ? []
      : agents
          .filter((a) => a.kind !== 'shell' && a.state !== 'ended' && !a.stopped)
          .map((a) => ({
            id: a.id,
            label: names[a.id] ?? kindLabel[a.kind] ?? a.kind,
            kind: a.kind,
            worktree: a.worktree,
            working: a.state === 'working' || a.state === 'starting',
          })),
  )

  async function sendDiffReview(targetId: string, prompt: string): Promise<boolean> {
    if (!dev || !s || ended || away) return false
    const target = agents.find((a) => a.id === targetId && a.state !== 'ended' && !a.stopped)
    if (!target) return false
    const label = names[target.id] ?? kindLabel[target.kind] ?? target.kind
    if (target.id !== tab) show(target.id)
    if (app.narrow) showDiff = false
    if (target.state === 'working' || target.state === 'starting') {
      messageQueue.enqueue(target.id, prompt)
      app.notify(`Queued review comments for ${label} (sends when idle)`, 'happy')
      return true
    }
    try {
      await dev.api.send(s.id, target.id, prompt)
      app.notify(`Sent review comments to ${label}`, 'happy')
      return true
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
      return false
    }
  }

  $effect(() => {
    const d = dev
    const p = s?.project
    if (!d || !p || d.online === false) {
      roleFiles = []
      return
    }
    let alive = true
    d.api
      .roles(p)
      .then((list) => {
        if (alive) roleFiles = list
      })
      .catch(() => {
        if (alive) roleFiles = []
      })
    return () => {
      alive = false
    }
  })

  const sessionMentions = $derived(
    buildAgentMentions({
      liveAgents: agents,
      teamMembers: s?.team?.members,
      roleFiles,
      presets: allRolePresets(),
      availableKinds: dev?.info?.agents,
    }),
  )

  async function routeMention(target: ParsedMention, body: string): Promise<boolean> {
    if (!dev || !s || ended || away) return false
    if (target.saveAsRole && s.project) {
      const slug = target.saveAsRole.toLowerCase().replace(/[^a-z0-9-]+/g, '-').slice(0, 24)
      if (slug) {
        dev.api
          .saveRole(s.project, slug, {
            kind: target.kind,
            model: target.model || undefined,
            effort: target.effort || undefined,
            mode: target.mode || undefined,
            owns: target.owns || undefined,
            skills: target.skills,
            worktree: target.worktree || undefined,
            fresh: target.fresh || undefined,
            native_agent: target.native_agent || undefined,
            note: target.note || target.detail || undefined,
            body: target.context || '',
          })
          .then(() => dev!.api.roles(s!.project).then((list) => (roleFiles = list)))
          .then(() => app.notify(`Saved role @${slug}`, 'happy'))
          .catch(() => {})
      }
    }
    // Case A: target is already live in this session -> route directly (send or queue) + optional split view
    if (target.agentId) {
      const dest = agents.find((a) => a.id === target.agentId && a.state !== 'ended')
      if (dest) {
        if (dest.stopped) {
          error = `${target.label} stopped at a limit.`
          return false
        }
        if (dest.state === 'working' || dest.state === 'starting') {
          messageQueue.enqueue(dest.id, body)
          app.notify(`Queued for ${target.label} (sends when idle)`, 'happy')
        } else {
          await dev.api.send(s.id, dest.id, body)
          app.notify(`Routed to ${target.label}`, 'happy')
        }
        if (!app.narrow && dest.id !== tab) {
          splitTab = dest.id
        }
        return true
      }
    }
    // Case B: target role/provider is not running yet -> start it in parallel in this session
    if (!(dev.info?.agents ?? []).includes(target.kind)) {
      error = `${target.label} requires ${kindLabel[target.kind] ?? target.kind}, which is not installed on ${dev.name}.`
      return false
    }
    const modeForSpawn =
      target.mode ||
      (s.factory?.enabled
        ? target.kind !== 'shell'
          ? 'bypass'
          : undefined
        : undefined)
    const created = await dev.api.addAgent(s.id, {
      kind: target.kind,
      model: target.model || undefined,
      effort: target.effort || undefined,
      mode: modeForSpawn,
      stop_pct: target.stopPct || undefined,
      task: body,
    })
    await app.refreshDev(dev)
    if (!app.narrow && created.id !== tab) {
      splitTab = created.id
    } else {
      select(created.id, true)
    }
    app.notify(`Started ${target.label} in parallel`, 'happy')
    return true
  }

  async function applyDesignBrief(brief: string): Promise<boolean> {
    if (!dev || !s || !designTarget) return false
    const label = names[designTarget.id] ?? kindLabel[designTarget.kind] ?? designTarget.kind
    if (designTarget.id !== tab) show(designTarget.id)
    if (app.narrow) showCanvas = false
    if (designTarget.state === 'working' || designTarget.state === 'starting') {
      messageQueue.enqueue(designTarget.id, brief)
      app.notify(`Queued design edits for ${label} (sends when idle)`, 'happy')
      return true
    }
    try {
      await dev.api.send(s.id, designTarget.id, brief)
      app.notify(`Sent design edits to ${label}`, 'happy')
      return true
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
      return false
    }
  }

  function openModeDialog() {
    if (!s || ended) return
    const cur = s.factory
    const isFactory = !!cur?.enabled
    modeVerify = cur?.verify_cmd ?? ''
    modeQuiet = cur ? !!cur.quiet_night : true
    modeClaudeCap = cur?.claude_cap_pct || 65
    modeAgyCap = cur?.agy_cap_pct || 80
    modePerm = 'bypass'
    modeAutoClaude = s.team ? !s.team.claude_auto : false
    modeSendHandoff = !isFactory
    modeHandoffText = s.team
      ? 'Switching to Factory mode. Work through the remaining plan / open tasks (`task_ready` in the tofu tools, or `tofu tasks ready`), commit and verify each change before marking it done, save key decisions, and stop cleanly for the Morning Report.'
      : 'Switching to Factory mode. Finish the remaining agreed steps autonomously, verify your changes (tests/build), commit them if you work in your own worktree, summarize what changed, and stop cleanly when done.'
    modeOpen = true
  }

  async function enableFactoryMode() {
    if (!dev || !s || modeBusy) return
    modeBusy = true
    error = ''
    try {
      const wasFactory = !!s.factory?.enabled
      const fc: FactoryConfig = {
        enabled: true,
        verify_cmd: modeVerify.trim() || undefined,
        quiet_night: modeQuiet,
        claude_cap_pct: Math.max(0, Math.min(100, Number(modeClaudeCap) || 0)) || undefined,
        agy_cap_pct: Math.max(0, Math.min(100, Number(modeAgyCap) || 0)) || undefined,
      }
      await dev.api.setSessionFactory(s.id, fc)
      if (s.team) {
        const nextMembers = s.team.members.map((m) => ({ ...m, mode: modeForKind(m.kind, modePerm) ?? m.mode }))
        await dev.api.updateTeam(s.id, {
          ...s.team,
          claude_auto: modeAutoClaude ? true : s.team.claude_auto,
          members: nextMembers,
        })
      }
      await app.refreshDev(dev)
      modeOpen = false
      const msg = modeHandoffText.trim()
      if (!wasFactory && modeSendHandoff && msg && designTarget) {
        if (designTarget.state === 'working' || designTarget.state === 'starting') {
          messageQueue.enqueue(designTarget.id, msg)
        } else {
          await dev.api.send(s.id, designTarget.id, msg)
        }
      }
      app.notify(wasFactory ? 'Updated Factory settings' : 'Handed off to Factory mode — sleep safe', 'sleepy')
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      modeBusy = false
    }
  }

  // Live non-shell agents in a Factory session that were started interactively
  // (without Turbo/bypass) so the user can upgrade them in 1 click without losing context.
  const interactiveInFactory = $derived(
    s?.factory?.enabled
      ? agents.filter((a) => a.state !== 'ended' && !a.stopped && a.kind !== 'shell' && a.mode !== 'bypass')
      : [],
  )

  const teamFactoryPerm = $derived.by(() => {
    const ms = s?.team?.members ?? []
    const m = ms.find((x) => x.kind === 'claude' || x.kind === 'agy' || x.kind === 'codex')?.mode
    return m === 'auto' || m === 'accept-edits' ? m : 'bypass'
  })

  async function setFactoryTeamPerm(next: 'bypass' | 'auto' | 'accept-edits') {
    if (!dev || !s?.team || modeBusy) return
    modeBusy = true
    try {
      await dev.api.updateTeam(s.id, {
        ...s.team,
        members: s.team.members.map((m) => ({ ...m, mode: modeForKind(m.kind, next) ?? m.mode })),
      })
      await app.refreshDev(dev)
      app.notify(`Factory permissions set to ${next === 'bypass' ? 'Turbo (Full Auto)' : next}`, 'happy')
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      modeBusy = false
    }
  }

  async function relayIntoTurbo(a: Agent) {
    await relayAgentNow(a, {
      kind: a.kind,
      model: a.model || undefined,
      effort: a.effort || undefined,
      mode: 'bypass',
    })
  }

  async function switchToCoPilot() {
    if (!dev || !s || modeBusy) return
    modeBusy = true
    error = ''
    try {
      await dev.api.setSessionFactory(s.id, { enabled: false })
      await app.refreshDev(dev)
      modeOpen = false
      app.notify('Switched back to Co-Pilot mode', 'happy')
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      modeBusy = false
    }
  }

  async function saveMemoryAndClear(target?: Agent) {
    const a = target ?? current
    if (!dev || !s || !a || a.state === 'ended' || a.stopped) return
    const prompt =
      'Before I clear context, upsert the 2-4 most important decisions, specs, file paths, or contracts from this conversation using `tofu mem add --topic <design|arch|contract|asset> --key <topic-slug> "<title>" "<concise body>"`. Keep each entry under 200 words, then reply "Saved to memory — ready for /clear".'
    if (a.state === 'working') {
      messageQueue.enqueue(a.id, prompt)
      app.notify('Queued memory save before /clear', 'happy')
      return
    }
    try {
      await dev.api.send(s.id, a.id, prompt)
      dismissedRot[a.id] = true
      app.notify('Asked agent to save decisions to memory', 'happy')
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    }
  }

  // Types the agent's own /clear, once the user says so (clear.ts).
  async function clearContext(a: Agent) {
    const cmd = clearCommand(a.kind)
    if (!cmd || !(await dialog.confirm(clearAsk(names[a.id] ?? kindLabel[a.kind] ?? a.kind, a)))) return
    act(() => dev!.api.send(s!.id, a.id, cmd))
  }
  async function stopAgent(a: Agent) {
    const ok = await dialog.confirm({
      title: `Stop ${names[a.id] ?? kindLabel[a.kind] ?? a.kind}?`,
      body: 'Its process is closed. Its conversation can be resumed later.',
      ok: 'Stop',
      danger: true,
    })
    if (ok) act(() => dev!.api.killAgent(s!.id, a.id))
  }
  async function endSession() {
    if (away) return endWhenBack()
    const ok = await dialog.confirm({ title: 'End this session?', body: 'All its agents are stopped.', ok: 'End session', danger: true, mood: 'sleepy' })
    if (!ok) return
    act(async () => {
      await dev!.api.endSession(s!.id)
      await app.refreshDev(dev!)
      // One where nothing happened isn't kept (DESIGN §10.0): the effect below leaves it.
      if (app.session(device, id)) app.notify('Session ended', 'sleepy')
    })
  }
  $effect(() => {
    void device
    void id
    error = ''
  })

  // The session went away while on screen: deleted, or ended with nothing in it.
  let shown = ''
  $effect(() => {
    if (s) shown = id
    else if (shown === id && dev?.online) {
      shown = ''
      app.route = { name: 'home' }
      app.notify('Nothing happened in that session, so it wasn’t kept', 'sleepy')
    }
  })
  const deleteSession = () =>
    act(async () => {
      shown = '' // not a surprise: no notice
      await dev!.api.deleteSession(s!.id)
      app.route = { name: 'home' }
    })
  function startEdit() {
    title = s?.title ?? ''
    editing = true
  }
  function saveTitle() {
    editing = false
    if (s && title.trim() !== s.title) act(() => dev!.api.renameSession(s!.id, title.trim()))
  }

  async function exportChat() {
    if (!dev || !s || !current || !hasReader(current.kind) || exporting) return
    exporting = true
    error = ''
    try {
      // Page backwards to capture the full transcript (up to 10 pages / ~2000 items).
      let page = await dev.api.transcript(s.id, current.id, { limit: 200 })
      let all = [...page.items]
      for (let guard = 0; guard < 10 && page.start > 0; guard++) {
        const older = await dev.api.transcript(s.id, current.id, { before: page.start, limit: 200 })
        if (!older.items.length) break
        all = [...older.items, ...all]
        page = older
      }
      if (!all.length) {
        app.notify('Nothing to export yet', 'loaf')
        return
      }
      const title = sessionTitle(s)
      const md = transcriptToMarkdown(all, {
        title,
        project: s.project,
        agentName: names[current.id] ?? kindLabel[current.kind] ?? current.kind,
        model: modelText(current) || undefined,
      })
      downloadMarkdown(exportFilename(title, s.project), md)
      app.notify('Exported chat to Markdown', 'happy')
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      exporting = false
    }
  }

  function openAcpCfg(a: Agent) {
    if (a.runtime !== 'acp' || a.state === 'ended') return
    if (acpCfgOpen) {
      acpCfgOpen = false
      return
    }
    acpCfgModel = a.model ?? ''
    acpCfgEffort = a.effort || a.running?.effort || ''
    acpCfgMode = a.mode || (a.kind === 'codex' ? '' : 'default')
    acpCfgOpen = true
  }

  async function saveAcpCfg(a: Agent) {
    if (!dev || !s || acpCfgBusy) return
    acpCfgBusy = true
    error = ''
    try {
      await dev.api.changeAgent(s.id, a.id, {
        model: acpCfgModel || undefined,
        effort: acpCfgEffort || undefined,
        mode: acpCfgMode || undefined,
      })
      acpCfgOpen = false
      await app.refreshDev(dev)
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      acpCfgBusy = false
    }
  }

  function press(seq: string | undefined) {
    if (seq === undefined) {
      ctrl = !ctrl
      return
    }
    panes[tab]?.send(seq)
    panes[tab]?.focus()
  }

  function onSessionKey(e: KeyboardEvent) {
    if (e.defaultPrevented || e.key !== 'Escape') return
    if (moreOpen) {
      e.preventDefault()
      moreOpen = false
    } else if (agentMenuOpen) {
      e.preventDefault()
      agentMenuOpen = false
    } else if (addOpen) {
      e.preventDefault()
      addOpen = false
    } else if (acpCfgOpen) {
      e.preventDefault()
      acpCfgOpen = false
    } else if (relayModalAgent) {
      e.preventDefault()
      relayModalAgent = null
    } else if (modeOpen) {
      e.preventDefault()
      modeOpen = false
    }
  }

  // The panels beside the chat; only one is open at a time.
  const PANELS = [
    { id: 'files', label: 'Files', icon: 'folder', help: 'The project’s files and what changed' },
    { id: 'diff', label: 'Diff', icon: 'git-merge', help: 'Inspect diffs, leave inline review comments and merge worktrees' },
    { id: 'memory', label: 'Notes', icon: 'file-text', help: 'What the agents should remember: notes, specs and checks' },
    { id: 'done', label: 'Done', icon: 'list-checks', help: 'What each agent has done, also before its context was cleared' },
    { id: 'canvas', label: 'Preview', icon: 'layout-template', help: 'See the web page you are building and edit it' },
  ] as const
  type Panel = (typeof PANELS)[number]['id']
  const panelOpen = (p: Panel) =>
    p === 'files' ? showFiles : p === 'diff' ? showDiff : p === 'memory' ? showMemory : p === 'done' ? showDone : showCanvas
  function togglePanel(p: Panel) {
    const on = !panelOpen(p)
    showFiles = on && p === 'files'
    showDiff = on && p === 'diff'
    showCheckpoints = false
    showMemory = on && p === 'memory'
    showDone = on && p === 'done'
    showCanvas = on && p === 'canvas'
    if (!showCanvas) canvasExpanded = false
  }
  function openCheckpointsPanel() {
    const on = !showCheckpoints
    showFiles = showDiff = showMemory = showDone = showCanvas = false
    canvasExpanded = false
    showCheckpoints = on
  }
  function openFileInPanel(path: string) {
    showFiles = true
    showDiff = showCheckpoints = showMemory = showDone = showCanvas = false
    canvasExpanded = false
    openFileTarget = { path, nonce: (openFileTarget?.nonce ?? 0) + 1 }
  }
  // A panel next to the chat leaves less room: the agent's name goes before the details.
  // The meters shorten before the agent's name does.
  let stripWidth = $state(0)
  const tight = $derived(showFiles || showDiff || showCheckpoints || showMemory || showDone || showCanvas || (stripWidth > 0 && stripWidth < 1000))
  const modeHelp = $derived(
    s?.factory?.enabled
      ? 'It works on its own, up to your limits. Open to change them or go back to Co-Pilot'
      : 'You guide it step by step. Open to let it work on its own (Factory)',
  )
</script>

<svelte:window onkeydown={onSessionKey} />

{#if !dev || !s}
  <div class="gone">
    {#if dev?.online === false}
      <Cat mood="grumpy" size={120} />
      <p class="muted">Can’t reach {dev.name}</p>
      <button class="btn" disabled={retrying} onclick={retry}><Icon name="refresh-cw" size={14} />{retrying ? 'Trying…' : 'Try again'}</button>
    {:else if !dev || dev.online === true}
      <Cat mood="sleepy" size={120} />
      <p class="muted">{!dev ? 'Device not found' : 'Session not found'}</p>
      <button class="btn" onclick={() => (app.route = { name: 'home' })}><Icon name="arrow-left" size={14} />Go home</button>
    {:else}
      <Cat mood="running" size={120} />
      <p class="muted">Loading…</p>
    {/if}
  </div>
{:else}
  <section class="session">
    <header>
      {#if app.narrow}
        <button class="btn icon" title="Back" onclick={() => (app.route = { name: 'home' })}>
          <Icon name="arrow-left" size={18} />
        </button>
      {/if}
      <div class="head" class:stack={app.narrow}>
        {#if editing}
          <!-- svelte-ignore a11y_autofocus -->
          <input
            class="title-input title"
            bind:value={title}
            autofocus
            placeholder="Untitled"
            onblur={saveTitle}
            onkeydown={(e) => {
              if (e.key === 'Enter') saveTitle()
              if (e.key === 'Escape') editing = false
            }}
          />
        {:else}
          <button class="name title" onclick={startEdit} title="Rename">{sessionTitle(s)}</button>
        {/if}
        <span class="sub muted">
          <span title={s.project}>{s.project}</span>
          {#if app.devices.length > 1 || app.narrow}<span title={dev.name}>{dev.name}</span>{/if}
        </span>
      </div>
      <span class="grow"></span>
      {#if !app.narrow}
        {#if !ended}
          <button
            class="mode-tab"
            class:factory={!!s.factory?.enabled}
            disabled={dev.online === false || modeBusy}
            title={modeHelp}
            onclick={openModeDialog}
          >
            <Icon name={s.factory?.enabled ? 'moon' : 'sun'} size={13} />
            <span>{s.factory?.enabled ? 'Factory' : 'Co-Pilot'}</span>
          </button>
        {/if}
        {#each PANELS as p (p.id)}
          <button
            class="head-btn"
            class:on={panelOpen(p.id)}
            title={p.help}
            disabled={p.id === 'canvas' && dev.online === false}
            onclick={() => togglePanel(p.id)}
          >
            {p.label}
          </button>
        {/each}
      {/if}
      <div class="menu-wrap">
        <button
          class="btn icon"
          class:on={moreOpen}
          title="More session actions"
          aria-label="More session actions"
          aria-expanded={moreOpen}
          onclick={() => (moreOpen = !moreOpen)}
        >
          <Icon name="ellipsis" size={16} />
        </button>
        {#if moreOpen}
          <div class="menu-scrim" role="presentation" onclick={() => (moreOpen = false)}></div>
          <div class="menu surface more-menu" role="menu">
            {#if app.narrow}
              {#each PANELS as p (p.id)}
                {@render item(p.icon, p.label, p.help, () => togglePanel(p.id), p.id === 'canvas' && dev.online === false)}
              {/each}
              {#if !ended}
                {@render item(
                  s.factory?.enabled ? 'moon' : 'sun',
                  s.factory?.enabled ? 'Factory mode is on' : 'Co-Pilot mode is on',
                  modeHelp,
                  openModeDialog,
                  dev.online === false || modeBusy,
                )}
              {/if}
              {#if current && !ended && current.runtime === 'acp'}
                {@render item('settings', 'Model and permissions', `Change how ${names[current.id]} works`, () => openAcpCfg(current))}
              {/if}
              {#if current && !ended && hasReader(current) && current.runtime !== 'acp'}
                {@render item(
                  view(current) === 'reader' ? 'terminal' : 'message-circle',
                  view(current) === 'reader' ? 'Show terminal' : 'Show as chat',
                  view(current) === 'reader' ? 'The agent’s own screen' : 'Easier to read',
                  () => toggle(current),
                )}
              {/if}
              <div class="menu-sep" role="separator"></div>
            {/if}
            {#if current && current.kind !== 'shell'}
              {@render item(
                'rotate-ccw',
                showCheckpoints ? 'Hide checkpoints' : 'Checkpoints',
                'Restore files from an earlier turn or save one now',
                openCheckpointsPanel,
                dev.online === false,
              )}
            {/if}
            {#if current && hasReader(current)}
              {@render item(
                'list-checks',
                showCatchUp ? 'Hide summary' : 'What did I miss?',
                'A summary of what happened while you were away',
                () => (showCatchUp = !showCatchUp),
                dev.online === false,
              )}
              {@render item('download', 'Export chat', 'Saves it as a Markdown file', exportChat, exporting || dev.online === false)}
            {/if}
            {@render item('copy', 'Duplicate session', 'A new session with the same setup', () => app.cloneSession(device, s), dev.online === false)}
            {#if !ended && current && current.kind !== 'shell'}
              {@render item(
                'refresh-cw',
                'Hand over to another model',
                `Another agent goes on with what ${names[current.id]} was doing`,
                () => openRelayModal(current),
                !!relayingId || dev.online === false,
              )}
            {/if}
            <div class="menu-sep" role="separator"></div>
            {#if !ended}
              {#if current && current.state !== 'ended'}
                {@render item('x', `Stop ${names[current.id]}`, 'Only this agent; the session stays open', () => stopAgent(current), false, true)}
              {/if}
              {@render item('square', 'End session', 'Stops all its agents; the chat is kept', endSession, false, true)}
            {:else}
              {@render item('trash-2', 'Delete from history', '', deleteSession, false, true)}
            {/if}
          </div>
        {/if}
      </div>
    </header>

    {#if away}
      <div class="away" role="status">
        <Cat mood="grumpy" size={40} />
        <div class="away-text">
          <strong>Can’t reach {dev.name}</strong>
          <span class="muted small">
            {dev.seenAt ? `Last heard from ${since(Math.floor(dev.seenAt / 1000))}. ` : ''}What you see is the last thing it said. If
            it is only off the network, its agents keep working; nobody can stop them until it answers.
            {#if willEnd}This app ends the session once it’s back.{/if}
          </span>
        </div>
        <div class="away-actions">
          <button class="btn" disabled={retrying} onclick={retry}><Icon name="refresh-cw" size={14} />{retrying ? 'Trying…' : 'Try again'}</button>
          {#if willEnd}
            <button class="btn" onclick={() => app.endWhenBack(device, s.id, false)}>Don’t end it</button>
          {:else}
            <button class="btn" onclick={endWhenBack}>End when back</button>
          {/if}
          <button class="btn" title="Leave it out of this app’s lists until its computer reports it again" onclick={hideHere}>Hide here</button>
        </div>
      </div>
    {/if}

    {#if error}
      <div class="error" role="alert">
        <span>{error}</span>
        <button type="button" class="btn icon small-btn" title="Dismiss" aria-label="Dismiss error" onclick={() => (error = '')}>
          <Icon name="x" size={13} />
        </button>
      </div>
    {/if}

    {#if showCatchUp && dev.online !== false}
      <CatchUpBar
        api={dev.api}
        sessionId={s.id}
        canRecap={!ended && !!current && current.kind !== 'shell' && !current.stopped && current.state !== 'ended'}
        onopenfile={openFileInPanel}
        ondeeprecap={sendDeepRecap}
        onclose={() => (showCatchUp = false)}
      />
    {/if}

    {#if s.factory?.enabled}
      <div class="factory-banner" role="status">
        <span class="fb-badge"><Icon name="moon" size={13} />{factoryStats.working ? 'Factory running' : 'Morning Report'}</span>
        {#if factoryStats.total > 0}
          <span class="fb-stat fb-counts">
            <span><strong>{factoryStats.done}</strong> done</span>
            <span>{factoryStats.doing} doing</span>
            <span>{factoryStats.todo} todo</span>
            {#if factoryStats.blocked > 0}<span class="fb-blk">{factoryStats.blocked} blocked</span>{/if}
          </span>
        {/if}
        {#if s.factory.verify_cmd}
          <span class="fb-stat fb-gate mono small" title={`Verification gate: ${s.factory.verify_cmd}`}>Gate: {s.factory.verify_cmd}</span>
        {/if}
        {#each factoryStats.use as u (u.pool)}
          <span class="fb-stat fb-extra small muted" title="What this session used of the account's {u.of} (an estimate)">{poolName[u.pool] ?? u.pool} ≈ {pct(u.used)} of {u.of}</span>
        {/each}
        {#if s.factory.quiet_night}<span class="fb-stat fb-extra small muted">Quiet night</span>{/if}
        {#each factoryFailover.paused as p (p.agent.id)}
          <span class="fb-pill paused" title="Paused at its limit; other providers keep advancing independent tasks">
            <span>Paused: {p.label}</span>
            {#if p.resets}<span>resets {p.resets}</span>{/if}
            {#if factoryFailover.otherActive}<span>others continuing</span>{/if}
          </span>
        {/each}
        {#each factoryFailover.readyToResume as r (r.agent.id)}
          <button
            class="btn fb-resume"
            disabled={resumingId === r.agent.id || dev.online === false}
            onclick={() => resumeAfterReset(r.agent)}
            title="5h quota reset — send a single user-initiated review prompt"
          >
            <Icon name="play" size={12} />Resume {r.label}
          </button>
        {/each}
        {#if s.team}
          <select
            class="fb-select"
            title="Permission mode for new Factory workers"
            disabled={modeBusy || dev.online === false}
            value={teamFactoryPerm}
            onchange={(e) => setFactoryTeamPerm((e.currentTarget as HTMLSelectElement).value as 'bypass' | 'auto' | 'accept-edits')}
          >
            <option value="bypass">Turbo (Full Auto)</option>
            <option value="auto">Auto</option>
            <option value="accept-edits">Accept edits</option>
          </select>
        {/if}
        {#each interactiveInFactory as ia (ia.id)}
          <button
            class="btn fb-btn outline"
            disabled={!!relayingId || dev.online === false}
            title="This agent started in interactive mode — relay it into Turbo (Full Auto) keeping its context"
            onclick={() => relayIntoTurbo(ia)}
          >
            <Icon name="refresh-cw" size={12} />Turbo {names[ia.id] ?? kindLabel[ia.kind] ?? ia.kind}
          </button>
        {/each}
        <span class="grow"></span>
        <button class="btn fb-btn outline" disabled={modeBusy || dev.online === false} title="Switch this session back to interactive Co-Pilot mode" onclick={switchToCoPilot}>
          <Icon name="sun" size={13} />Co-Pilot
        </button>
        <button class="btn fb-btn outline" onclick={() => togglePanel('diff')}>
          <Icon name="git-merge" size={13} />Review &amp; Merge
        </button>
      </div>
    {/if}

    <div class="body">
      {#if s.team && effectiveDock === 'left' && agents.length > 0}
        <TeamBar
          {dev}
          {s}
          dock="left"
          selectedAgentId={tab}
          splitAgentId={splitting ? splitTab : ''}
          onselect={(id, sub) => {
            select(id, !sub)
            if (sub) reading[id] = sub
          }}
          onclear={clearContext}
          onopenfile={openFileInPanel}
        />
        <Resizer name="team-w" panel="before" min={260} max={760} />
      {/if}

      <div class="agents">
        {#if ended && !agents.length}
          <div class="gone">
            <Cat mood="sleepy" size={120} />
            <p class="muted">Ended {since(s.ended_at ?? 0)}</p>
            <p class="muted small">
              {s.agents.map((a) => kindLabel[a.kind] ?? a.kind).join(', ') || 'No agents'}
            </p>
          </div>
        {:else if agents.length === 0}
          <div class="gone">
            <Cat mood="sleepy" size={120} />
            <p class="muted">No agents running</p>
            <div class="starts">
              {#each dev.info?.agents ?? [] as k (k)}
                <button class="btn" onclick={() => addAgent(k)}><AgentIcon kind={k} size={14} />{kindLabel[k] ?? k}</button>
              {/each}
              {#each resumable as a (a.id)}
                <button class="btn" onclick={() => resume(a)}><Icon name="play" size={13} /><AgentIcon kind={a.kind} size={14} />Resume {kindLabel[a.kind] ?? a.kind}</button>
              {/each}
            </div>
          </div>
        {:else}
          {#if s.team && (effectiveDock === 'top' || effectiveDock === 'float')}
            <TeamBar
              {dev}
              {s}
              dock={effectiveDock}
              selectedAgentId={tab}
              splitAgentId={splitting ? splitTab : ''}
              onselect={(id, sub) => {
                select(id, !sub)
                if (sub) reading[id] = sub
              }}
              onclear={clearContext}
              onopenfile={openFileInPanel}
            />
            {#if !app.narrow && effectiveDock === 'top' && teamLayout.open}
              <Resizer axis="y" name="team-h" panel="before" min={140} max={560} />
            {/if}
          {/if}
          <div class="strip" class:tight bind:clientWidth={stripWidth}>
            {#if !catNavOpen && agents.length > 1 && current}
              <div class="menu-wrap">
                <button
                  type="button"
                  class="agent-picker"
                  class:needs={agents.some((a) => a.state === 'needs_input')}
                  aria-expanded={agentMenuOpen}
                  title="Switch active agent (Alt+1..9)"
                  onclick={() => (agentMenuOpen = !agentMenuOpen)}
                >
                  <Dot state={current.state} attention={current.attention} waiting={waitingLabel(current)} background={inBackground(current).length > 0} doing={agentStateText(current)} {away} />
                  <AgentIcon kind={current.kind} size={14} />
                  <span class="ap-name">{names[current.id]}</span>
                  <span class="ap-count muted">{agents.length}</span>
                  <Icon name="chevron-down" size={12} />
                </button>
                {#if agentMenuOpen}
                  <div class="menu-scrim" role="presentation" onclick={() => (agentMenuOpen = false)}></div>
                  <div class="menu surface agent-menu" role="menu">
                    {#each agents as a, i (a.id)}
                      {@const on = tab === a.id}
                      {@const inSplit = splitting && splitTab === a.id}
                      <div class="am-row" class:active={on} class:split={inSplit}>
                        <button
                          type="button"
                          role="menuitem"
                          class="am-pick"
                          title={`${names[a.id]} — ${agentStateText(a)}${!app.narrow ? ' (Shift+click for split)' : ''}${i < 9 ? ` · Alt+${i + 1}` : ''}`}
                          onclick={(e) => {
                            agentMenuOpen = false
                            select(a.id, true, e.shiftKey)
                          }}
                        >
                          <Dot state={a.state} attention={a.attention} waiting={waitingLabel(a)} background={inBackground(a).length > 0} doing={agentStateText(a)} {away} />
                          <AgentIcon kind={a.kind} size={14} />
                          <span class="am-label">{names[a.id]}</span>
                          {#if a.state === 'needs_input'}<span class="needs-tag">Needs you</span>{:else}<span class="am-doing muted">{agentStateText(a)}</span>{/if}
                          {#if on}<Icon name="check" size={13} />{/if}
                        </button>
                        {#if a.state !== 'ended' && !ended}
                          <button
                            type="button"
                            class="am-stop"
                            title="Stop {names[a.id]}"
                            onclick={() => {
                              agentMenuOpen = false
                              stopAgent(a)
                            }}
                          >
                            <Icon name="x" size={12} />
                          </button>
                        {/if}
                      </div>
                    {/each}
                  </div>
                {/if}
              </div>
            {:else if current}
              <div class="active-agent">
                <Dot state={current.state} attention={current.attention} waiting={waitingLabel(current)} background={inBackground(current).length > 0} doing={agentStateText(current)} {away} />
                <AgentIcon kind={current.kind} size={14} />
                <span class="ap-name">{names[current.id]}</span>
                {#if current.state === 'needs_input'}<span class="needs-tag">Needs you</span>{/if}
              </div>
            {/if}
            {#if !ended}
              <div class="menu-wrap">
                <button class="head-btn add" title={s.team ? 'Start an agent or a terminal that is not part of the team' : 'Start another agent or a terminal in this session'} aria-expanded={addOpen} onclick={() => (addOpen = !addOpen)}>
                  <Icon name="plus" size={13} />Agent
                </button>
                {#if addOpen}
                  <div class="menu-scrim" role="presentation" onclick={() => (addOpen = false)}></div>
                  <div class="menu surface" role="menu">
                    {#each dev.info?.agents ?? [] as k (k)}
                      <button role="menuitem" onclick={() => addAgent(k)}>
                        <span class="kind"><AgentIcon kind={k} size={15} /></span>{kindLabel[k] ?? k}
                      </button>
                    {/each}
                    {#each resumable as a (a.id)}
                      <button role="menuitem" disabled={resumingAgentId === a.id} onclick={() => resume(a)}>
                        <span class="kind"><Icon name="play" size={13} /></span>{resumingAgentId === a.id ? 'Resuming…' : `Resume ${kindLabel[a.kind] ?? a.kind}`}
                        <span class="grow"></span><span class="muted small">{ago(a.ended_at ?? 0)}</span>
                      </button>
                    {/each}
                  </div>
                {/if}
              </div>
            {/if}
            <span class="grow"></span>
            {#if !app.narrow && current && current.state !== 'ended'}
              <div class="tools">
                {#if current.worktree}
                  <span class="tree muted small" title={`Works in its own worktree, on branch ${current.branch}`}>
                    <Icon name="git-branch" size={12} /><span class="tree-lbl">{current.worktree}</span>
                  </span>
                {/if}
                {#if current.kind !== 'shell'}
                  {#if current.runtime === 'acp'}
                    <div class="acp-cfg-wrap">
                      <button
                        type="button"
                        class="model-btn small"
                        title={`${modelText(current) || kindLabel[current.kind] || current.kind}${current.mode && current.mode !== 'default' ? ` (${current.mode === 'bypass' ? 'Turbo' : current.mode})` : ''} — switch model, effort, or permissions live`}
                        onclick={() => openAcpCfg(current)}
                      >
                        <span class="model-lbl">{modelText(current) || kindLabel[current.kind] || current.kind}</span>
                        {#if current.mode && current.mode !== 'default'}<span class="model-mode muted">{current.mode === 'bypass' ? 'Turbo' : current.mode}</span>{/if}
                        <Icon name="chevron-down" size={12} />
                      </button>
                    </div>
                  {:else if modelText(current) && !tight}
                    <span class="model small" title={modelText(current)}>{modelText(current)}</span>
                  {/if}
                  {#if hasReader(current)}
                    <ContextMeter c={current.context} compact={tight} onclear={() => clearContext(current)} clearable={canClear(current)} />
                    <BudgetMeter api={dev.api} session={s.id} agent={current} compact={tight} />
                  {/if}
                {/if}
                {#if agents.length >= 2}
                  <button
                    class="head-btn"
                    class:on={splitting}
                    title={splitting ? 'Show one agent' : 'Show two agents side by side'}
                    onclick={toggleSplit}
                  >
                    Split
                  </button>
                {/if}
                {@render switcher(current)}
              </div>
            {:else if app.narrow && current && current.state !== 'ended' && hasReader(current)}
              <!-- With several agents the name needs the room; a full context has its own warning. -->
              {#if agents.length < 2}
                <ContextMeter c={current.context} compact onclear={() => clearContext(current)} clearable={canClear(current)} />
              {/if}
              <BudgetMeter api={dev.api} session={s.id} agent={current} compact />
            {/if}
          </div>
          {#if s.team_request?.state === 'pending'}
            <div class="proposal-slot">
              <TeamProposalCard {dev} session={s} request={s.team_request} />
            </div>
          {/if}
          <div class="panes" class:splitting>
            {#each agents as a (a.id)}
              {@const isPrimary = tab === a.id}
              {@const isRight = splitting && splitTab === a.id}
              {@const visible = isPrimary || isRight}
              {@const sub = a.subagents?.find((x) => x.id === reading[a.id])}
              <div
                class="agent"
                class:hidden={!visible}
                class:left-pane={splitting && isPrimary}
                class:right-pane={isRight}
                id={`agent-${a.id}`}
                role="tabpanel"
                aria-labelledby={`tab-${a.id}`}
              >
                {#if splitting && visible}
                  <div class="pane-head">
                    <Dot state={a.state} attention={a.attention} waiting={waitingLabel(a)} background={inBackground(a).length > 0} doing={agentStateText(a)} {away} />
                    <AgentIcon kind={a.kind} size={13} />
                    <strong class="pane-name">{names[a.id]}</strong>
                    {#if modelText(a)}<span class="model small">{modelText(a)}</span>{/if}
                    <span class="grow"></span>
                    {#if hasReader(a) && a.state !== 'ended'}
                      <ContextMeter c={a.context} compact onclear={() => clearContext(a)} clearable={canClear(a)} />
                    {/if}
                    {@render switcher(a)}
                    {#if isRight}
                      <button class="btn icon small-btn" title="Close split" onclick={() => (splitTab = '')}>
                        <Icon name="x" size={13} />
                      </button>
                    {/if}
                  </div>
                {/if}
                {#if a.stopped && a.state !== 'ended'}
                  {@const nextFb = nextRelayFor(a)}
                  {@const rt = raiseTarget(a)}
                  <div class="stopped">
                    <span
                      >Stopped: {stopReason(a) || 'it reached a limit'}. Raise that limit or relay to a backup model to continue.</span
                    >
                    <div class="banner-actions">
                      {#if nextFb}
                        <button
                          class="btn primary"
                          disabled={relayingId === a.id || dev.online === false}
                          onclick={() => relayAgentNow(a)}
                        >
                          <Icon name="refresh-cw" size={13} />{relayingId === a.id ? 'Relaying…' : `Relay to ${relayLabelFor(nextFb)}`}
                        </button>
                      {:else if a.kind !== 'shell'}
                        <button
                          class="btn primary"
                          disabled={relayingId === a.id || dev.online === false}
                          onclick={() => openRelayModal(a)}
                        >
                          <Icon name="refresh-cw" size={13} />Relay to backup…
                        </button>
                      {/if}
                      <button class="btn outline" onclick={() => raise(a)}>{rt.label}</button>
                    </div>
                  </div>
                {:else if a.state === 'error' && !ended && a.kind !== 'shell'}
                  {@const nextFb = nextRelayFor(a)}
                  <div class="stopped errored" role="status">
                    <span>Agent stopped with an error. Hand off its worktree and context to a backup model?</span>
                    <div class="banner-actions">
                      {#if nextFb}
                        <button
                          class="btn primary"
                          disabled={relayingId === a.id || dev.online === false}
                          onclick={() => relayAgentNow(a)}
                        >
                          <Icon name="refresh-cw" size={13} />{relayingId === a.id ? 'Relaying…' : `Relay to ${relayLabelFor(nextFb)}`}
                        </button>
                      {/if}
                      <button
                        class="btn outline"
                        disabled={relayingId === a.id || dev.online === false}
                        onclick={() => openRelayModal(a)}
                      >
                        Choose backup…
                      </button>
                    </div>
                  </div>
                {:else if !ended && quietSince(a) && dismissedQuiet[a.id] !== a.quiet_since}
                  <div class="rot-guard high" role="status">
                    <strong class="rot-pct">May be stuck</strong>
                    <span class="rot-msg">No sign of progress since {since(quietSince(a))}. Tofu leaves it as it is: look at what it does, or stop its turn.</span>
                    <div class="rot-actions">
                      {#if a.runtime !== 'acp' && view(a) !== 'terminal'}
                        <button class="btn outline rot-btn" onclick={() => (app.views[a.id] = 'terminal')}>
                          <Icon name="terminal" size={12} />Open terminal
                        </button>
                      {/if}
                      <button class="btn icon rot-x" title="Hide this" onclick={() => (dismissedQuiet[a.id] = a.quiet_since ?? 0)}>
                        <Icon name="x" size={13} />
                      </button>
                    </div>
                  </div>
                {:else if !ended && hasReader(a) && !dismissedRot[a.id] && contextRatio(a) >= 0.6}
                  {@const ctxPct = Math.round(contextRatio(a) * 100)}
                  <div class="rot-guard" class:high={ctxPct >= 80} role="status">
                    <strong class="rot-pct mono">Context {ctxPct}%</strong>
                    <span class="rot-msg">
                      {ctxPct >= 80
                        ? 'Nearly full — save decisions and /clear.'
                        : 'Save key decisions and /clear before the next task.'}
                    </span>
                    <div class="rot-actions">
                      <button class="btn outline rot-btn" disabled={dev.online === false} onclick={() => saveMemoryAndClear(a)}>
                        <Icon name="eraser" size={12} />Save &amp; /clear
                      </button>
                      {#if canClear(a)}
                        <button class="btn rot-btn" disabled={dev.online === false} onclick={() => clearContext(a)}>
                          /clear
                        </button>
                      {/if}
                      <button class="btn icon rot-x" title="Dismiss until context resets" onclick={() => (dismissedRot[a.id] = true)}>
                        <Icon name="x" size={13} />
                      </button>
                    </div>
                  </div>
                {/if}
                {#if s.team && a.role}<TeamPlace members={s.team.members} agent={a} {agents} onselect={(id) => select(id)} />{/if}
                <Subagents
                  budget={a.budget}
                  subs={a.subagents ?? []}
                  open={sub?.id}
                  onopen={(x) => (sub?.id === x ? delete reading[a.id] : (reading[a.id] = x))}
                />
                {#if sub}
                  {#key sub.id}
                    <Reader api={dev.api} session={s.id} agent={a} {sub} {visible} onclose={() => delete reading[a.id]} />
                  {/key}
                {/if}
                {#if view(a) === 'reader'}
                  <Reader
                    api={dev.api}
                    session={s.id}
                    project={s.project}
                    agent={a}
                    visible={visible && !sub}
                    away={away ? dev.name : ''}
                    peers={peersOf(a.id)}
                    handoffs={s.handoffs}
                    onagent={(id) => agents.some((x) => x.id === id) && select(id)}
                    agentMentions={sessionMentions}
                    prefill={prefillTarget?.agentId === a.id ? { text: prefillTarget.text, nonce: prefillTarget.nonce } : null}
                    onmentionroute={routeMention}
                    onhandoff={(targetId, text) => handoffTo(a, targetId, text)}
                    onopenfile={openFileInPanel}
                    onterminal={() => (app.views[a.id] = 'terminal')}
                    onresume={() => resume(a)}
                  />
                {:else}
                  <TerminalPane
                    bind:this={panes[a.id]}
                    bind:ctrl
                    api={dev.api}
                    session={s.id}
                    agent={a.id}
                    kind={a.kind}
                    visible={visible && !sub}
                  />
                {/if}
              </div>
            {/each}
          </div>
          {#if app.narrow && current && view(current) === 'terminal' && !reading[current.id]}
            <div class="keyrow">
              {#each ROW as k (k.label)}
                <button
                  title={k.title}
                  class:on={k.seq === undefined && ctrl}
                  onpointerdown={(e) => e.preventDefault()}
                  onclick={() => press(k.seq)}>{k.label}</button
                >
              {/each}
            </div>
          {/if}
        {/if}
      </div>

      {#if s.team && effectiveDock === 'right' && agents.length > 0}
        <Resizer name="team-w" panel="after" min={260} max={760} />
        <TeamBar
          {dev}
          {s}
          dock="right"
          selectedAgentId={tab}
          splitAgentId={splitting ? splitTab : ''}
          onselect={(id, sub) => {
            select(id, !sub)
            if (sub) reading[id] = sub
          }}
          onclear={clearContext}
          onopenfile={openFileInPanel}
        />
      {/if}
      {#if adding}
        <AddAgent {dev} session={s.id} project={s.project} bind:kind={adding} onclose={() => (adding = '')} ondone={added} />
      {/if}
      {#if showCanvas}
        {#if !app.narrow && !canvasExpanded}<Resizer name="canvas" panel="after" min={360} max={1200} />{/if}
        <aside
          class="files canvas-aside"
          class:full={app.narrow || canvasExpanded}
          style:width={app.narrow || canvasExpanded ? undefined : (widths.css('canvas') ?? '560px')}
        >
          <DesignCanvas
            api={dev.api}
            project={s.project}
            agentName={designTarget ? (names[designTarget.id] ?? kindLabel[designTarget.kind] ?? designTarget.kind) : 'Agent'}
            canSend={!!designTarget && !ended && dev.online !== false}
            expanded={canvasExpanded}
            onexpand={!app.narrow ? () => (canvasExpanded = !canvasExpanded) : undefined}
            onapply={applyDesignBrief}
            onclose={() => {
              showCanvas = false
              canvasExpanded = false
            }}
          />
        </aside>
      {/if}
      {#if showMemory}
        {#if !app.narrow}<Resizer name="files" panel="after" min={260} max={760} />{/if}
        <aside class="files" class:full={app.narrow} style:width={app.narrow ? undefined : widths.css('files')}>
          <MemoryPanel
            api={dev.api}
            project={s.project}
            session={s.id}
            roles={agents.map((a) => a.role || a.kind).filter((r, i, arr) => r !== 'shell' && arr.indexOf(r) === i)}
            onSaveAndClear={current && hasReader(current) && !ended ? saveMemoryAndClear : undefined}
            onclose={() => (showMemory = false)}
          />
        </aside>
      {/if}
      {#if showDone}
        {#if !app.narrow}<Resizer name="files" panel="after" min={300} max={900} />{/if}
        <aside class="files" class:full={app.narrow} style:width={app.narrow ? undefined : widths.css('files')}>
          <WorkDone
            api={dev.api}
            {s}
            agent={tab}
            onopenfile={openFileInPanel}
            onclose={() => (showDone = false)}
          />
        </aside>
      {/if}
      {#if showDiff}
        {#if !app.narrow}<Resizer name="files" panel="after" min={320} max={1000} />{/if}
        <aside class="files" class:full={app.narrow} style:width={app.narrow ? undefined : (widths.css('files') ?? 'min(520px, 50%)')}>
          <DiffViewer
            api={dev.api}
            project={s.project}
            initialWorktree={current?.worktree ?? ''}
            targets={reviewTargets}
            defaultTarget={current?.id ?? ''}
            onreview={sendDiffReview}
            onclose={() => (showDiff = false)}
            onmerged={() => dev && app.refreshDev(dev)}
          />
        </aside>
      {/if}
      {#if showCheckpoints && current}
        {#if !app.narrow}<Resizer name="files" panel="after" min={280} max={760} />{/if}
        <aside class="files" class:full={app.narrow} style:width={app.narrow ? undefined : widths.css('files')}>
          <CheckpointsPanel
            api={dev.api}
            session={s.id}
            agent={current}
            agentLabel={names[current.id] ?? kindLabel[current.kind] ?? current.kind}
            onclose={() => (showCheckpoints = false)}
            onrestored={(_, prefillText) => {
              if (prefillText && current) {
                prefillTarget = { agentId: current.id, text: prefillText, nonce: (prefillTarget?.nonce ?? 0) + 1 }
              }
              if (dev) app.refreshDev(dev)
            }}
          />
        </aside>
      {/if}
      {#if showFiles}
        {#if !app.narrow}<Resizer name="files" panel="after" min={260} max={900} />{/if}
        <aside class="files" class:full={app.narrow} style:width={app.narrow ? undefined : widths.css('files')}>
          <Files api={dev.api} project={s.project} layout="stack" openTarget={openFileTarget} onclose={() => (showFiles = false)} />
        </aside>
      {/if}
    </div>
    {#if s.team}
      <TeamAlertsFloat {dev} {s} />
    {/if}
    {#if acpCfgOpen && current && current.runtime === 'acp' && !ended}
      {@const liveModels = dev ? modelsOf(dev.api, dev.url, current.kind) : []}
      <div class="mode-backdrop" role="presentation" onclick={(e) => e.target === e.currentTarget && (acpCfgOpen = false)}>
        <div class="acp-cfg-sheet surface" role="dialog" aria-modal="true" aria-label="Live ACP configuration">
          <div class="acp-cfg-head">
            <h3 class="title">{names[current.id] ?? kindLabel[current.kind] ?? current.kind}</h3>
            <button type="button" class="btn icon" title="Close" onclick={() => (acpCfgOpen = false)}><Icon name="x" size={15} /></button>
          </div>
          {#if liveModels.length}
            <label class="acp-row">
              <span class="small muted">Model</span>
              <select class="field" bind:value={acpCfgModel}>
                <option value="">Current</option>
                {#each liveModels as m (m.id)}
                  <option value={m.id}>{m.name}</option>
                {/each}
              </select>
            </label>
          {/if}
          {#if current.kind === 'opencode' || current.kind === 'codex'}
            <label class="acp-row">
              <span class="small muted">Effort (if the model has it)</span>
              <select class="field" bind:value={acpCfgEffort}>
                <option value="">Current</option>
                {#each efforts[current.kind] as e (e)}
                  <option value={e}>{e}</option>
                {/each}
              </select>
            </label>
          {:else if current.kind === 'agy'}
            <label class="acp-row">
              <span class="small muted">Effort</span>
              <select class="field" bind:value={acpCfgEffort}>
                <option value="">Default</option>
                <option value="low">Low</option>
                <option value="medium">Medium</option>
                <option value="high">High</option>
                <option value="xhigh">Extra</option>
              </select>
            </label>
          {/if}
          <label class="acp-row">
            <span class="small muted">Permissions</span>
            <select class="field" bind:value={acpCfgMode}>
              {#if current.kind === 'opencode'}
                {#each opencodeModes as m (m.id)}
                  <option value={m.id || 'default'}>{m.name}</option>
                {/each}
              {:else if current.kind === 'codex'}
                {#each codexModes.filter((m) => m.id || !current.mode) as m (m.id)}
                  <option value={m.id}>{m.name}</option>
                {/each}
              {:else}
                <option value="default">Default</option>
                <option value="accept-edits">Accept edits</option>
                <option value="auto">Auto</option>
                <option value="plan">Plan</option>
                <option value="bypass">Turbo (Full Auto)</option>
              {/if}
            </select>
          </label>
          <div class="acp-actions">
            <button type="button" class="btn" onclick={() => (acpCfgOpen = false)}>Cancel</button>
            <button type="button" class="btn primary" disabled={acpCfgBusy} onclick={() => saveAcpCfg(current)}>
              {acpCfgBusy ? 'Applying…' : 'Apply live'}
            </button>
          </div>
        </div>
      </div>
    {/if}
    {#if relayModalAgent}
      {@const src = relayModalAgent}
      {@const installed = (dev.info?.agents ?? []).filter((k) => k !== 'shell')}
      {@const relayKinds = installed.length ? installed : [...FALLBACK_KINDS]}
      <div class="mode-backdrop" role="presentation" onclick={(e) => e.target === e.currentTarget && (relayModalAgent = null)}>
        <div class="mode-sheet surface" role="dialog" aria-modal="true" aria-label="Relay agent to backup">
          <div class="mode-head">
            <span class="mode-stamp">
              <Icon name="refresh-cw" size={14} />
            </span>
            <div>
              <h3 class="title">Relay {names[src.id] ?? kindLabel[src.kind] ?? src.kind}</h3>
              <p class="muted small">
                Launch a replacement agent in the same worktree and role with a compact context brief from the outgoing session.
              </p>
            </div>
            <button class="btn icon" title="Close" onclick={() => (relayModalAgent = null)}><Icon name="x" size={15} /></button>
          </div>

          <div class="mode-fields">
            <div class="relay-src">
              <span class="mf-lbl">Outgoing</span>
              <div class="relay-chip">
                <AgentIcon kind={src.kind} size={14} />
                <strong>{names[src.id] ?? kindLabel[src.kind] ?? src.kind}</strong>
                {#if modelText(src)}<span class="muted small mono">{modelText(src)}</span>{/if}
                {#if src.worktree}<span class="muted small mono"><Icon name="git-branch" size={11} />{src.worktree}</span>{/if}
              </div>
            </div>

            <label class="mf">
              <span class="mf-lbl">Replacement provider</span>
              <select
                class="field"
                value={relayKind}
                onchange={(e) => {
                  relayKind = e.currentTarget.value
                  relayModel = undefined
                  relayEffort = undefined
                  relayMode = undefined
                }}
              >
                {#each relayKinds as k (k)}
                  <option value={k}>{kindLabel[k] ?? k}</option>
                {/each}
              </select>
            </label>

            <AgentSpec
              {dev}
              kind={relayKind}
              bind:model={relayModel}
              bind:effort={relayEffort}
              bind:mode={relayMode}
            />
          </div>

          <div class="mode-foot">
            <button
              type="button"
              class="btn"
              onclick={() => {
                relayModalAgent = null
                app.route = { name: 'settings' }
              }}
            >
              <Icon name="settings" size={13} />Auto-fallback rules
            </button>
            <span class="grow"></span>
            <button
              type="button"
              class="btn primary"
              disabled={!!relayingId || dev.online === false}
              onclick={() =>
                relayAgentNow(src, {
                  kind: relayKind,
                  model: relayModel,
                  effort: relayEffort,
                  mode: relayMode,
                })}
            >
              <Icon name="refresh-cw" size={13} />{relayingId ? 'Relaying…' : 'Relay now'}
            </button>
          </div>
        </div>
      </div>
    {/if}
    {#if modeOpen}
      {@const inFactory = !!s.factory?.enabled}
      <div class="mode-backdrop" role="presentation" onclick={(e) => e.target === e.currentTarget && (modeOpen = false)}>
        <div class="mode-sheet surface" role="dialog" aria-modal="true" aria-label="Switch session mode">
          <div class="mode-head">
            <span class="mode-stamp" class:factory={!inFactory}>
              <Icon name={inFactory ? 'moon' : 'sun'} size={14} />
            </span>
            <div>
              <h3 class="title">{inFactory ? 'Factory mode active' : 'Hand off to Factory mode'}</h3>
              <p class="muted small">
                {inFactory
                  ? 'Keep all running agents and switch back to interactive Co-Pilot anytime, or tune overnight settings.'
                  : 'Keep this exact conversation & team running while Tofu takes over Sleep Safe caps, quiet night, and verify gates.'}
              </p>
            </div>
            <button class="btn icon" title="Close" onclick={() => (modeOpen = false)}><Icon name="x" size={15} /></button>
          </div>

          <div class="mode-fields">
            <label class="mf">
              <span class="mf-lbl">Permission mode <span class="muted">(applied to new Factory workers)</span></span>
              <select class="field" bind:value={modePerm}>
                <option value="bypass">Turbo (Full Auto — skip prompts)</option>
                <option value="auto">Auto</option>
                <option value="accept-edits">Accept edits</option>
              </select>
            </label>

            <label class="mf">
              <span class="mf-lbl">Verify command gate <span class="muted">(optional)</span></span>
              <input class="field mono" bind:value={modeVerify} placeholder="pnpm test  or  go test ./..." />
            </label>

            <div class="mf-row">
              <label class="mf">
                <span class="mf-lbl">Pause when the Claude account is at (% of 5h)</span>
                <input class="field mono" type="number" min="10" max="100" bind:value={modeClaudeCap} />
              </label>
              <label class="mf">
                <span class="mf-lbl">Pause when the Antigravity account is at (% of 5h)</span>
                <input class="field mono" type="number" min="10" max="100" bind:value={modeAgyCap} />
              </label>
            </div>

            <label class="mf-check">
              <input type="checkbox" bind:checked={modeQuiet} />
              <span><strong>Quiet night</strong> — silence intermediate phone pushes until Morning Report</span>
            </label>

            {#if s.team && !s.team.claude_auto}
              <label class="mf-check">
                <input type="checkbox" bind:checked={modeAutoClaude} />
                <span><strong>Auto-approve Claude handoffs</strong> — so the squad won’t pause waiting for manual approval</span>
              </label>
            {/if}

            {#if !inFactory && designTarget}
              <label class="mf-check">
                <input type="checkbox" bind:checked={modeSendHandoff} />
                <span>Send handoff kickoff to <strong>{names[designTarget.id] ?? kindLabel[designTarget.kind] ?? designTarget.kind}</strong></span>
              </label>
              {#if modeSendHandoff}
                <textarea class="mf-ta" rows="3" bind:value={modeHandoffText}></textarea>
              {/if}
            {/if}
          </div>

          <div class="mode-foot">
            {#if inFactory}
              <button class="btn outline" disabled={modeBusy} onclick={switchToCoPilot}>
                <Icon name="sun" size={13} />Switch back to Co-Pilot
              </button>
              <span class="grow"></span>
              <button class="btn primary" disabled={modeBusy} onclick={enableFactoryMode}>
                Save Factory settings
              </button>
            {:else}
              <button class="btn" disabled={modeBusy} onclick={() => (modeOpen = false)}>Cancel</button>
              <span class="grow"></span>
              <button class="btn primary" disabled={modeBusy} onclick={enableFactoryMode}>
                <Icon name="moon" size={13} />Hand off to Factory
              </button>
            {/if}
          </div>
        </div>
      </div>
    {/if}
  </section>
{/if}

{#snippet item(icon: IconName, label: string, help: string, run: () => void, disabled = false, danger = false)}
  <button
    role="menuitem"
    class:menu-danger={danger}
    {disabled}
    onclick={() => {
      moreOpen = false
      run()
    }}
  >
    <Icon name={icon} size={15} />
    <span class="mi"><span>{label}</span>{#if help}<span class="mi-help">{help}</span>{/if}</span>
  </button>
{/snippet}

{#snippet switcher(a: Agent)}
  {#if hasReader(a) && a.runtime !== 'acp'}
    {@const other = view(a) === 'reader' ? 'terminal' : 'reader'}
    <button class="head-btn" title={other === 'terminal' ? 'Show the agent’s own screen' : 'Show it as a chat'} onclick={() => toggle(a)}>
      {other === 'terminal' ? 'Terminal' : 'Chat'}
    </button>
  {/if}
{/snippet}

<style>
  .session {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-width: 0;
  }
  header {
    display: flex;
    align-items: center;
    gap: 4px;
    height: 52px;
    padding: 0 10px 0 16px;
    border-bottom: 1px solid var(--line);
    flex: none;
  }
  .head {
    display: flex;
    align-items: baseline;
    gap: 8px;
    flex: 0 1 auto;
    min-width: 0;
    overflow: hidden;
  }
  .head.stack {
    flex-direction: column;
    align-items: stretch;
    gap: 0;
    flex: 1;
  }
  .head.stack .name {
    max-width: 100%;
    font-size: 16px;
    padding: 0;
  }
  .name,
  .title-input {
    font-size: 18px;
    border: 0;
    background: none;
    padding: 2px 0;
    color: var(--fg);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    flex: 0 1 auto;
    min-width: 72px;
    max-width: min(360px, 36vw);
    text-align: left;
  }
  .title-input {
    outline: none;
    border-bottom: var(--stroke) solid var(--ink);
  }
  .sub {
    display: inline-flex;
    align-items: baseline;
    gap: 8px;
    font-size: 12.5px;
    white-space: nowrap;
    flex: 0 2 auto;
    min-width: 56px;
    max-width: 200px;
    overflow: hidden;
  }
  .sub > span {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .grow {
    flex: 1;
  }
  .on {
    color: var(--fg);
    background: var(--bg-hover);
  }
  .head-btn {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    height: 28px;
    padding: 0 9px;
    border-radius: 6px;
    border: 0;
    background: none;
    color: var(--fg-soft);
    font-size: 12.5px;
    font-weight: 600;
    white-space: nowrap;
    cursor: pointer;
    flex: none;
  }
  .head-btn:hover:not(:disabled) {
    background: var(--bg-hover);
    color: var(--fg);
  }
  .head-btn.on {
    background: var(--bg-hover);
    color: var(--fg);
  }
  .head-btn:disabled {
    opacity: 0.45;
    cursor: default;
  }
  .menu-wrap {
    position: relative;
  }
  .menu-scrim {
    position: fixed;
    inset: 0;
    z-index: 90;
  }
  .menu {
    position: absolute;
    right: 0;
    top: 34px;
    z-index: 95;
    min-width: 210px;
    padding: 5px;
    border-radius: 10px;
  }
  .more-menu {
    width: min(300px, calc(100vw - 20px));
    max-height: calc(var(--vh, 100dvh) - 70px);
    overflow-y: auto;
  }
  .menu button {
    display: flex;
    align-items: center;
    gap: 9px;
    width: 100%;
    padding: 7px 10px;
    border: 0;
    border-radius: 6px;
    font-size: 13px;
    font-weight: 550;
    color: var(--fg);
    background: none;
    text-align: left;
  }
  .menu button:hover:not(:disabled) {
    background: var(--bg-hover);
  }
  .menu button:disabled {
    opacity: 0.45;
  }
  .menu-sep {
    height: 1px;
    background: var(--line);
    margin: 4px 6px;
  }
  .menu button.menu-danger {
    color: var(--red);
  }
  .menu button.menu-danger:hover {
    background: color-mix(in srgb, var(--red) 12%, transparent);
  }
  .kind {
    width: 26px;
    font-size: 11px;
    color: var(--muted);
  }
  .error {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    margin: 0;
    padding: 6px 10px 6px 16px;
    font-size: 13px;
    color: var(--red);
    border-bottom: 1px solid var(--line);
  }
  .body {
    flex: 1;
    display: flex;
    min-height: 0;
    position: relative;
  }
  .agents {
    flex: 1;
    display: flex;
    flex-direction: column;
    min-width: 0;
    overflow: hidden;
  }
  .panes {
    flex: 1;
    display: flex;
    min-height: 0;
  }
  .agent {
    flex: 1;
    display: flex;
    flex-direction: column;
    min-width: 0;
  }
  .agent.hidden {
    display: none;
  }
  .agent.left-pane {
    order: 0;
  }
  .agent.right-pane {
    order: 2;
    border-left: var(--stroke) solid var(--line);
  }
  .pane-head {
    display: flex;
    align-items: center;
    gap: 6px;
    height: 32px;
    padding: 0 8px 0 12px;
    border-bottom: 1px solid var(--line);
    background: var(--bg-side);
    flex: none;
  }
  .pane-name {
    font-size: 12.5px;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .factory-banner {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 5px 8px;
    padding: 4px 12px;
    border-bottom: 1px solid var(--line);
    background: var(--bg-side);
    font-size: 12px;
    flex: none;
  }
  .fb-gate {
    max-width: 180px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  @media (max-width: 1180px) {
    .fb-extra {
      display: none;
    }
  }
  .fb-badge {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    font-weight: 800;
    color: var(--fg);
  }
  .fb-pill.paused {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    padding: 2px 8px;
    border-radius: 3px;
    border: 1px solid color-mix(in srgb, var(--amber) 48%, var(--line));
    border-bottom: 2px solid var(--amber);
    background: color-mix(in srgb, var(--amber) 10%, var(--bg-raise));
    color: var(--amber);
    font-size: 11.5px;
    font-weight: 700;
  }
  .fb-counts {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    font-variant-numeric: tabular-nums;
  }
  .fb-resume {
    height: 26px;
    padding: 0 10px;
    font-size: 12px;
    font-weight: 650;
    background: var(--green);
    color: #fff;
    border-color: var(--green);
  }
  .fb-stat {
    color: var(--fg-soft);
  }
  .fb-blk {
    color: var(--red);
    font-weight: 700;
  }
  .fb-btn {
    height: 26px;
    width: auto;
    padding: 0 9px;
    font-size: 12px;
    gap: 5px;
    white-space: nowrap;
    flex: none;
  }
  .fb-select {
    height: 26px;
    padding: 0 7px;
    border-radius: 4px;
    border: 1px solid var(--line);
    background: var(--bg-raise);
    color: var(--fg);
    font: inherit;
    font-size: 11.5px;
    font-weight: 650;
    flex: none;
  }
  .small {
    font-size: 12px;
  }
  .btn.icon.small-btn {
    width: 24px;
    height: 24px;
  }
  .model {
    color: var(--muted);
    font-weight: 600;
    white-space: nowrap;
    max-width: 160px;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .tree {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    flex: 0 2 auto;
    min-width: 0;
    max-width: 136px;
    overflow: hidden;
  }
  .tree-lbl {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .stopped {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 8px 12px;
    padding: 8px 14px;
    font-size: 13px;
    color: var(--fg);
    background: color-mix(in srgb, var(--red) 12%, var(--bg));
    border-bottom: 1px solid var(--line);
  }
  .stopped span {
    flex: 1 1 240px;
  }
  .banner-actions {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px;
    flex: none;
  }
  .stopped .btn {
    flex: none;
    height: 30px;
  }
  .relay-src {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .relay-chip {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px;
    padding: 6px 10px;
    border: 1px solid var(--line);
    border-bottom: 2px solid var(--line-strong);
    border-radius: 5px;
    background: var(--bg-side);
    font-size: 12.5px;
  }
  .rot-guard {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 8px 10px;
    padding: 6px 14px;
    font-size: 12.5px;
    color: var(--fg);
    background: color-mix(in srgb, var(--amber) 7%, var(--bg-side));
    border-bottom: 1px solid color-mix(in srgb, var(--amber) 40%, var(--line));
    flex: none;
  }
  .rot-guard.high {
    background: color-mix(in srgb, var(--red) 9%, var(--bg-side));
    border-bottom-color: color-mix(in srgb, var(--red) 45%, var(--line));
  }
  .rot-pct {
    font-size: 12px;
    font-weight: 750;
    font-variant-numeric: tabular-nums;
    color: var(--amber);
    flex: none;
  }
  .rot-guard.high .rot-pct {
    color: var(--red);
  }
  .rot-msg {
    flex: 1 1 220px;
    color: var(--fg-soft);
    line-height: 1.35;
  }
  .rot-actions {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    flex: none;
  }
  .rot-btn {
    height: 26px;
    padding: 0 9px;
    font-size: 12px;
    gap: 4px;
  }
  .rot-x {
    width: 24px;
    height: 24px;
  }
  .strip {
    display: flex;
    align-items: center;
    gap: 4px;
    height: 36px;
    padding: 0 8px 0 10px;
    border-bottom: 1px solid var(--line);
    background: var(--term-bg);
    flex: none;
    min-width: 0;
  }
  .active-agent {
    display: inline-flex;
    align-items: center;
    gap: 7px;
    min-width: 0;
    height: 26px;
    padding: 0 4px 0 2px;
    font-size: 13px;
    font-weight: 650;
    color: var(--fg);
  }
  .agent-picker {
    display: inline-flex;
    align-items: center;
    gap: 7px;
    max-width: 220px;
    height: 28px;
    padding: 0 8px;
    border: 1px solid var(--line);
    border-radius: 6px;
    background: var(--bg);
    color: var(--fg);
    font-size: 13px;
    font-weight: 650;
    white-space: nowrap;
  }
  /* A long name gives way before the meters do. */
  .strip > .menu-wrap:has(.agent-picker) {
    min-width: 0;
  }
  .strip .agent-picker {
    max-width: min(220px, 100%);
  }
  @media (max-width: 760px) {
    .strip .ap-count {
      display: none;
    }
  }
  .agent-picker:hover {
    background: var(--bg-hover);
  }
  .agent-picker.needs {
    border-color: color-mix(in srgb, var(--amber) 60%, var(--line));
  }
  .ap-name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .ap-count {
    font-size: 11px;
    font-variant-numeric: tabular-nums;
  }
  .agent-menu {
    left: 0;
    right: auto;
    min-width: 220px;
  }
  .am-row {
    display: flex;
    align-items: center;
    gap: 2px;
    border-radius: 6px;
  }
  .am-row.active {
    background: var(--bg-hover);
  }
  .am-row.split {
    box-shadow: inset 2px 0 0 var(--blue);
  }
  .am-pick {
    flex: 1;
    min-width: 0;
  }
  .am-label {
    flex: 1;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .am-doing {
    flex: 0 1 auto;
    max-width: 150px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 11.5px;
  }
  .am-stop {
    width: 24px !important;
    height: 24px;
    padding: 0 !important;
    justify-content: center;
    flex: none;
    color: var(--muted) !important;
  }
  .am-stop:hover {
    color: var(--fg) !important;
  }
  .needs-tag {
    font-size: 11px;
    font-weight: 700;
    color: var(--amber);
    white-space: nowrap;
  }
  .mi {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }
  .mi-help {
    font-size: 11.5px;
    font-weight: 500;
    color: var(--muted);
    line-height: 1.3;
  }
  .strip .menu {
    left: 0;
    right: auto;
  }
  .tools {
    display: flex;
    align-items: center;
    gap: 6px;
    flex: 0 1 auto;
    min-width: 0;
  }
  .keyrow {
    display: flex;
    gap: 4px;
    padding: 6px 6px calc(6px + env(safe-area-inset-bottom));
    border-top: 1px solid var(--line);
    background: var(--bg-side);
    overflow-x: auto;
    scrollbar-width: none;
    flex: none;
  }
  .keyrow button {
    flex: 1 0 auto;
    min-width: 38px;
    height: 36px;
    padding: 0 8px;
    border: 0;
    border-radius: 7px;
    background: var(--bg-raise);
    color: var(--fg);
    font-family: var(--font-mono);
    font-size: 13px;
    box-shadow: 0 1px 0 var(--line);
  }
  .keyrow button.on {
    background: var(--ink);
    color: var(--bg);
  }
  .files {
    width: 360px;
    max-width: max(280px, calc(100% - 360px));
    flex: none;
    border-left: 1px solid var(--line);
    background: var(--bg);
    min-height: 0;
  }
  .files.full {
    position: absolute;
    inset: 0;
    width: auto;
    max-width: none;
    z-index: 5;
    border: 0;
  }
  .canvas-aside {
    width: 560px;
  }
  .canvas-aside.full {
    z-index: 6;
  }
  .mode-tab {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    height: 28px;
    padding: 0 9px;
    border-radius: 6px;
    border: 1px solid var(--line);
    background: none;
    color: var(--fg-soft);
    font-size: 12px;
    font-weight: 600;
    cursor: pointer;
    flex: none;
    transition: background 120ms ease, border-color 120ms ease, color 120ms ease;
  }
  .mode-tab:hover {
    background: var(--bg-hover);
    border-color: var(--line-strong);
    color: var(--fg);
  }
  .mode-tab.factory {
    border-color: color-mix(in srgb, var(--blue) 52%, var(--line));
    border-bottom: 2px solid var(--blue);
    background: color-mix(in srgb, var(--blue) 12%, var(--bg-raise));
    color: var(--fg);
    font-weight: 700;
  }
  .mode-backdrop {
    position: fixed;
    inset: 0;
    z-index: var(--z-sheet, 120);
    background: rgba(20, 24, 32, 0.42);
    display: flex;
    align-items: center;
    justify-content: center;
    padding: 16px;
  }
  .mode-sheet {
    width: 100%;
    max-width: 480px;
    max-height: 88vh;
    overflow-y: auto;
    padding: 18px;
    display: flex;
    flex-direction: column;
    gap: 14px;
  }
  .mode-head {
    display: flex;
    align-items: flex-start;
    gap: 10px;
  }
  .mode-head h3 {
    margin: 0 0 3px;
    font-size: 16px;
  }
  .mode-head p {
    margin: 0;
    line-height: 1.4;
  }
  .mode-stamp {
    width: 30px;
    height: 30px;
    border-radius: 5px;
    border: 1px solid color-mix(in srgb, var(--blue) 45%, var(--line));
    border-bottom: 2px solid var(--blue);
    background: color-mix(in srgb, var(--blue) 10%, var(--bg-side));
    color: var(--blue);
    display: inline-flex;
    align-items: center;
    justify-content: center;
    flex: none;
  }
  .mode-fields {
    display: flex;
    flex-direction: column;
    gap: 10px;
  }
  .mf {
    display: flex;
    flex-direction: column;
    gap: 4px;
    flex: 1;
  }
  .mf-lbl {
    font-size: 11.5px;
    font-weight: 650;
    color: var(--fg-soft);
  }
  .mf-row {
    display: flex;
    gap: 10px;
  }
  .mf-check {
    display: flex;
    align-items: flex-start;
    gap: 8px;
    font-size: 12.5px;
    line-height: 1.4;
    cursor: pointer;
  }
  .mf-check input {
    margin-top: 2px;
    accent-color: var(--blue);
  }
  .mf-ta {
    width: 100%;
    border: 1px solid var(--line);
    border-radius: 6px;
    background: var(--bg);
    color: var(--fg);
    padding: 8px 10px;
    font: inherit;
    font-size: 12.5px;
    resize: vertical;
    outline: none;
  }
  .mf-ta:focus {
    border-color: var(--blue);
  }
  .mode-foot {
    display: flex;
    align-items: center;
    gap: 8px;
    padding-top: 6px;
    border-top: 1px solid var(--line);
  }
  .away {
    display: flex;
    align-items: center;
    gap: 12px;
    flex-wrap: wrap;
    padding: 8px 14px;
    border-bottom: 1px solid var(--line);
    background: var(--bg-raise);
  }
  .away-text {
    flex: 1 1 260px;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .away-actions {
    display: flex;
    gap: 6px;
    flex-wrap: wrap;
  }
  .gone {
    flex: 1;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 4px;
    height: 100%;
  }
  .gone p {
    margin: 0;
  }
  .starts {
    display: flex;
    flex-wrap: wrap;
    justify-content: center;
    gap: 6px;
    margin-top: 10px;
  }
  .acp-cfg-wrap {
    position: relative;
    flex: 0 1 auto;
    min-width: 0;
  }
  .model-btn {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    padding: 3px 8px;
    max-width: 204px;
    min-width: 0;
    border: 1px solid var(--line);
    border-radius: var(--radius);
    background: transparent;
    color: var(--fg);
    cursor: pointer;
    font-size: 12px;
  }
  .strip.tight .model-btn {
    max-width: 148px;
  }
  .strip.tight .tree {
    max-width: 96px;
  }
  .model-lbl {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .model-mode {
    flex: none;
    white-space: nowrap;
  }
  .model-btn:hover {
    background: var(--bg-hover);
  }
  .acp-cfg-sheet {
    width: min(360px, calc(100vw - 24px));
    max-height: 88vh;
    overflow-y: auto;
    padding: 16px;
    display: flex;
    flex-direction: column;
    gap: 12px;
  }
  .acp-cfg-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }
  .acp-cfg-head h3 {
    margin: 0;
    font-size: 15px;
  }
  .acp-row {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .acp-actions {
    display: flex;
    justify-content: flex-end;
    gap: 8px;
    padding-top: 4px;
  }
  .proposal-slot {
    padding: 10px 16px 0;
    flex: none;
  }
</style>
