<script lang="ts">
  import { app, type Dev } from '../state.svelte'
  import { dialog } from '../dialog.svelte'
  import { isActionableRemote } from '../relay'
  import { agentStateText, ago, kindLabel, waitingLabel, waitingText, waitsFor } from '../sessions'
  import { checkOf, checkText, crashLoops, mergeText, talkTitle } from '../teamTalk'
  import { ORCHESTRATOR, architecture, nextRoleName, placed, teamProblem, tidy, withBriefs } from '../team'
  import { clampRect, teamLayout, type TeamDock } from '../teamLayout.svelte'
  import { widths } from '../widths.svelte'
  import { FALLBACK_KINDS } from '../fallback'
  import type { Agent, FallbackTarget, Handoff, Member, Session, Tokens } from '../types'
  import AgentIcon from './AgentIcon.svelte'
  import AgentSpec from './AgentSpec.svelte'
  import CatLounge from './CatLounge.svelte'
  import Icon from './Icon.svelte'
  import TeamEditor from './TeamEditor.svelte'

  // An orchestra at work (DESIGN §9.7, §13.1, ADR 0025, ADR 0028, ADR 0030):
  // customizable dock (top / left / right / draggable+resizable floating window),
  // soft pause for calm human intervention, independent node-graph toggle,
  // X-ray team spend meter, shared session board, and clickable file chips.
  let {
    dev,
    s,
    dock = 'top',
    selectedAgentId = '',
    splitAgentId = '',
    onselect,
    onclear,
    onopenfile,
  }: {
    dev: Dev
    s: Session
    dock?: TeamDock
    selectedAgentId?: string
    splitAgentId?: string
    onselect: (agent: string, sub?: string) => void
    onclear?: (a: Agent) => void
    onopenfile?: (path: string) => void
  } = $props()

  const team = $derived(s.team!)
  const paused = $derived(!!team.paused)
  const live = $derived(s.agents.filter((a) => a.state !== 'ended' && a.role))
  const handoffs = $derived(s.handoffs ?? [])
  const notes = $derived(s.notes ?? [])
  const waiting = $derived(handoffs.filter((h) => h.state === 'approval'))
  const pausedTasks = $derived(handoffs.filter((h) => h.state === 'paused'))
  const remoteOpen = $derived(handoffs.filter(isActionableRemote))
  const recent = $derived(
    handoffs
      .filter((h) => h.state !== 'approval' && !isActionableRemote(h))
      .slice(-6)
      .reverse(),
  )
  const subs = $derived(live.flatMap((a) => (a.subagents ?? []).filter((x) => x.state !== 'ended').map((x) => ({ a, x }))))

  let boardPref = $state<boolean | null>(null)
  const boardVisible = $derived(boardPref ?? notes.length > 0)
  let menuOpen = $state(false)
  let menuBtn = $state<HTMLButtonElement>()
  let menuStyle = $state('')
  let noteDraft = $state('')

  function placeTeamMenu() {
    if (!menuBtn) return
    const r = menuBtn.getBoundingClientRect()
    const w = 220
    const left = Math.max(8, Math.min(r.right - w, window.innerWidth - w - 8))
    const top = Math.min(r.bottom + 4, Math.max(8, window.innerHeight - 240))
    menuStyle = `top:${Math.round(top)}px;left:${Math.round(left)}px;min-width:${w}px;`
  }

  $effect(() => {
    if (!menuOpen) return
    placeTeamMenu()
    const sync = () => placeTeamMenu()
    window.addEventListener('resize', sync)
    window.addEventListener('scroll', sync, true)
    return () => {
      window.removeEventListener('resize', sync)
      window.removeEventListener('scroll', sync, true)
    }
  })
  let noteBusy = $state(false)
  let pausing = $state(false)
  let mobileOpen = $state(false)

  const open = $derived(app.narrow ? mobileOpen : teamLayout.open)
  const side = $derived(!app.narrow && (dock === 'left' || dock === 'right'))
  const floating = $derived(!app.narrow && dock === 'float')

  function toggleOpen() {
    if (app.narrow) mobileOpen = !mobileOpen
    else teamLayout.open = !teamLayout.open
  }

  // Viewport size tracking so floating panel stays clamped inside the window.
  let vw = $state(typeof window !== 'undefined' ? window.innerWidth : 1280)
  let vh = $state(typeof window !== 'undefined' ? window.innerHeight : 800)
  let dragging = $state(false)
  let resizing = $state(false)

  $effect(() => {
    const onResize = () => {
      vw = window.innerWidth
      vh = window.innerHeight
    }
    window.addEventListener('resize', onResize)
    return () => window.removeEventListener('resize', onResize)
  })

  const clampedFloat = $derived(clampRect(teamLayout.floatRect, vw, vh, 320, open ? 220 : 44))
  const panelStyle = $derived.by(() => {
    if (floating) {
      const r = clampedFloat
      return `left:${r.x}px;top:${r.y}px;width:${r.w}px;${open ? `height:${r.h}px;` : 'height:auto;'}`
    }
    if (side) {
      if (!open) return ''
      const w = widths.css('team-w')
      return w ? `width:${w};` : ''
    }
    if (!app.narrow && open) {
      const h = widths.css('team-h')
      return h ? `height:${h};max-height:none;` : ''
    }
    return ''
  })

  function startFloatDrag(e: PointerEvent) {
    if (!floating || e.button !== 0) return
    if ((e.target as HTMLElement).closest('button, input, textarea')) return
    e.preventDefault()
    const el = e.currentTarget as HTMLElement
    el.setPointerCapture(e.pointerId)
    const start = clampedFloat
    const x0 = e.clientX
    const y0 = e.clientY
    dragging = true
    const move = (m: PointerEvent) => {
      teamLayout.setFloatRect(
        clampRect({ ...start, x: start.x + (m.clientX - x0), y: start.y + (m.clientY - y0) }, window.innerWidth, window.innerHeight, 320, open ? 220 : 44),
      )
    }
    const up = () => {
      dragging = false
      el.removeEventListener('pointermove', move)
      el.removeEventListener('pointerup', up)
      el.removeEventListener('pointercancel', up)
    }
    el.addEventListener('pointermove', move)
    el.addEventListener('pointerup', up)
    el.addEventListener('pointercancel', up)
  }

  function startFloatResize(e: PointerEvent) {
    if (!floating || e.button !== 0) return
    e.preventDefault()
    e.stopPropagation()
    const el = e.currentTarget as HTMLElement
    el.setPointerCapture(e.pointerId)
    const start = clampedFloat
    const x0 = e.clientX
    const y0 = e.clientY
    resizing = true
    const move = (m: PointerEvent) => {
      teamLayout.setFloatRect(
        clampRect(
          { ...start, w: start.w + (m.clientX - x0), h: start.h + (m.clientY - y0) },
          window.innerWidth,
          window.innerHeight,
          320,
          220,
        ),
      )
    }
    const up = () => {
      resizing = false
      el.removeEventListener('pointermove', move)
      el.removeEventListener('pointerup', up)
      el.removeEventListener('pointercancel', up)
    }
    el.addEventListener('pointermove', move)
    el.addEventListener('pointerup', up)
    el.addEventListener('pointercancel', up)
  }

  const sumTok = (t?: Tokens) => (t ? t.input + t.output + t.cache_read + t.cache_write : 0)
  const shortTok = (n: number) => (n >= 1_000_000 ? `${(n / 1_000_000).toFixed(1)}M` : n >= 1_000 ? `${Math.round(n / 1_000)}k` : `${n}`)

  // Team-wide spend X-ray across all agents of this session.
  const teamSpendParts = $derived.by(() => {
    let claudePct = 0
    let agyPct = 0
    let tokens = 0
    for (const a of s.agents) {
      if (a.kind === 'claude') claudePct += a.usage?.share_5h ?? 0
      else if (a.kind === 'agy') agyPct += a.usage?.share_5h ?? 0
      tokens += sumTok(a.usage?.tokens)
    }
    const parts: string[] = []
    if (claudePct >= 0.5) parts.push(`Claude ${Math.round(claudePct)}%`)
    if (agyPct >= 0.5) parts.push(`Gemini ${Math.round(agyPct)}%`)
    if (tokens > 0) parts.push(`${shortTok(tokens)} tok`)
    return parts
  })

  // Quick Role Editor drawer opened via pencil button or right-click on any cat in Cat Lounge (ADR 0036).
  let quickRole = $state<Member | null>(null)
  let quickSkillsText = $state('')
  let quickApplyLive = $state(true)
  let savingQuick = $state(false)
  let spawningRole = $state(false)
  let stoppingId = $state('')
  let removingRole = $state(false)
  let quickErr = $state('')
  const quickKinds = $derived((dev.info?.agents ?? []).filter((k) => k !== 'shell'))

  function agentSpecDrifted(a: Agent, m: Member): boolean {
    const curMode = a.mode || ''
    const nextMode = m.mode || ''
    return a.kind !== m.kind || (a.model || '') !== (m.model || '') || (a.effort || '') !== (m.effort || '') || curMode !== nextMode
  }

  const quickLiveAgents = $derived(
    quickRole ? live.filter((a) => a.role === quickRole!.role) : [],
  )
  const quickNeedsRelay = $derived(
    !!quickRole &&
      !s.ended_at &&
      quickLiveAgents.some((a) => agentSpecDrifted(a, quickRole!) && (a.runtime !== 'acp' || a.kind !== quickRole!.kind)),
  )
  const quickHotACP = $derived(
    !!quickRole &&
      !s.ended_at &&
      quickLiveAgents.some((a) => agentSpecDrifted(a, quickRole!) && a.runtime === 'acp' && a.kind === quickRole!.kind),
  )

  function openRoleDrawer(role: string) {
    const found = team.members.find((m) => m.role === role)
    if (!found) return
    if (!dev.projects && dev.online !== false) app.loadProjects(dev).catch(() => {})
    quickRole = {
      ...found,
      skills: found.skills ? [...found.skills] : undefined,
      fallback: found.fallback ? found.fallback.map((f) => ({ ...f })) : undefined,
    }
    quickSkillsText = (found.skills ?? []).join(', ')
    quickApplyLive = true
    quickErr = ''
  }

  async function spawnRoleNow(role: string) {
    if (spawningRole || dev.online === false || s.ended_at) return
    spawningRole = true
    quickErr = ''
    try {
      const created = await dev.api.spawnTeamRole(s.id, role)
      await app.refreshDev(dev)
      app.notify(`Started @${role} worker`, 'happy')
      onselect(created.id)
    } catch (e) {
      quickErr = e instanceof Error ? e.message : String(e)
    } finally {
      spawningRole = false
    }
  }

  async function stopRoleAgent(a: Agent) {
    if (stoppingId || dev.online === false) return
    stoppingId = a.id
    quickErr = ''
    try {
      await dev.api.killAgent(s.id, a.id)
      await app.refreshDev(dev)
      app.notify(`Stopped @${a.role || a.kind} worker`, 'loaf')
    } catch (e) {
      quickErr = e instanceof Error ? e.message : String(e)
    } finally {
      stoppingId = ''
    }
  }

  async function removeQuickRole() {
    if (!quickRole || quickRole.role === ORCHESTRATOR || removingRole || dev.online === false) return
    const target = quickRole.role
    const ok = await dialog.confirm({
      title: `Remove @${target} from orchestra?`,
      body: 'Stops any running workers of this role and cancels its open handoffs.',
      ok: 'Remove role',
      danger: true,
    })
    if (!ok) return
    removingRole = true
    quickErr = ''
    try {
      const nextMembers = team.members
        .filter((m) => m.role !== target)
        .map((m) => (m.reports_to === target ? { ...m, reports_to: undefined } : m))
      const payload = withBriefs({ ...team, members: nextMembers }, isGit)
      await dev.api.updateTeam(s.id, payload)
      await app.refreshDev(dev)
      quickRole = null
      app.notify(`Removed @${target}`, 'loaf')
    } catch (e) {
      quickErr = e instanceof Error ? e.message : String(e)
    } finally {
      removingRole = false
    }
  }

  function addQuickFallback() {
    if (!quickRole) return
    const nextKind = FALLBACK_KINDS.find((k) => k !== quickRole!.kind) ?? 'agy'
    quickRole = {
      ...quickRole,
      fallback: [...(quickRole.fallback ?? []), { kind: nextKind }],
    }
  }

  function updateQuickFallback(idx: number, patch: Partial<FallbackTarget>) {
    if (!quickRole?.fallback) return
    const next = quickRole.fallback.map((f, i) => (i === idx ? { ...f, ...patch } : f))
    quickRole = { ...quickRole, fallback: next }
  }

  function removeQuickFallback(idx: number) {
    if (!quickRole?.fallback) return
    const next = quickRole.fallback.filter((_, i) => i !== idx)
    quickRole = { ...quickRole, fallback: next.length ? next : undefined }
  }

  async function saveQuickRole() {
    if (!quickRole || savingQuick || dev.online === false) return
    savingQuick = true
    quickErr = ''
    try {
      const sk = quickSkillsText
        .split(',')
        .map((x) => x.trim().replace(/^\/+/, ''))
        .filter(Boolean)
      const updated: Member = {
        ...quickRole,
        owns: quickRole.owns?.trim() || undefined,
        skills: sk.length ? sk : undefined,
      }
      const nextMembers = team.members.map((m) => (m.role === updated.role ? updated : m))
      const payload = withBriefs({ ...team, members: nextMembers }, isGit)
      const applyLive = quickNeedsRelay && quickApplyLive
      await dev.api.updateTeam(s.id, payload, undefined, applyLive)
      if (s.project) {
        await dev.api
          .saveRole(s.project, updated.role, {
            kind: updated.kind,
            model: updated.model,
            effort: updated.effort,
            mode: updated.mode,
            owns: updated.owns,
            skills: updated.skills,
            worktree: updated.worktree,
            fresh: updated.fresh,
            native_agent: updated.native_agent,
            fallback: updated.fallback,
            note: updated.note,
            body: updated.context ?? '',
          })
          .catch(() => {})
      }
      await app.refreshDev(dev)
      quickRole = null
      app.notify(
        applyLive
          ? `Updated @${updated.role} and applied live`
          : quickHotACP
            ? `Updated @${updated.role} live`
            : `Updated role @${updated.role}`,
        'happy',
      )
    } catch (e) {
      quickErr = e instanceof Error ? e.message : String(e)
    } finally {
      savingQuick = false
    }
  }

  // Live team editing modal state.
  let editOpen = $state(false)
  let draftMembers = $state<Member[]>([])
  let draftClaudeAuto = $state(false)
  let draftPlanFirst = $state(false)
  let draftBlueprint = $state('')
  let draftMaxReviewLoops = $state<number | undefined>(undefined)
  let draftRenames = $state<Record<string, string>>({})
  let draftApplyLive = $state(true)
  let savingTeam = $state(false)
  let savingBlueprint = $state(false)
  let disbanding = $state(false)
  let teamErr = $state('')
  let error = $state('')
  const draftNeedsRelay = $derived.by(() => {
    if (!editOpen || s.ended_at) return false
    for (const a of live) {
      if (!a.role) continue
      const mapped = draftRenames[a.role] || a.role
      const m = draftMembers.find((x) => x.role === mapped)
      if (!m) continue
      if (agentSpecDrifted(a, m) && (a.runtime !== 'acp' || a.kind !== m.kind)) return true
    }
    return false
  })
  const sessionProject = $derived(dev.projects?.find((p) => p.id === s.project))
  const isGit = $derived(sessionProject ? sessionProject.vcs === 'git' : true)
  const draftProblem = $derived(
    editOpen
      ? !isGit && draftMembers.some((m) => m.worktree)
        ? 'A role has “Own git worktree” enabled, which needs local git (initialize git or turn it off).'
        : teamProblem(draftMembers)
      : '',
  )

  async function initLocalGit() {
    const { result } = await dev.api.initProjectGit(s.project)
    await app.loadProjects(dev, true)
    const skipped = result.skipped_large?.length
      ? ` · ${result.skipped_large.length} heavy file(s) (> 5 MB) kept local only`
      : ''
    app.notify(`Local git ready on ${result.branch}: ${result.committed_files} file(s) versioned${skipped}`, 'happy')
  }

  function openEditTeam(addNew = false) {
    if (!dev.projects && dev.online !== false) app.loadProjects(dev).catch(() => {})
    const base = (placed(team.members) ? team.members : tidy(team.members)).map((m) => ({ ...m }))
    if (addNew) {
      const role = nextRoleName(base, 'worker')
      const defaultKind = quickKinds.includes('agy') ? 'agy' : quickKinds[0] ?? 'claude'
      base.push({ role, kind: defaultKind, mode: s.factory?.enabled ? 'bypass' : undefined })
    }
    draftMembers = base
    draftClaudeAuto = !!team.claude_auto
    draftPlanFirst = !!team.plan_first
    draftBlueprint = team.blueprint ?? ''
    draftMaxReviewLoops = team.max_review_loops
    draftRenames = {}
    draftApplyLive = true
    teamErr = ''
    editOpen = true
  }

  async function togglePause() {
    if (pausing || dev.online === false || s.ended_at) return
    pausing = true
    error = ''
    try {
      const next = !paused
      await dev.api.pauseTeam(s.id, next)
      await app.refreshDev(dev)
      app.notify(
        next ? 'Team paused — talk to any worker without interruption' : 'Team resumed',
        next ? 'loaf' : 'happy',
      )
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      pausing = false
    }
  }

  async function saveSessionBlueprint() {
    if (savingBlueprint || dev.online === false) return
    const name = await dialog.text({
      title: 'Save as a blueprint',
      body: 'The roles, who reports to whom and their instructions. No goal and no project.',
      input: team.blueprint || s.title || '',
      ok: 'Save',
    })
    const trimmed = name?.trim()
    if (!trimmed) return
    savingBlueprint = true
    error = ''
    try {
      const existing = (await dev.api.blueprints().catch(() => [])).find((b) => b.name === trimmed)
      let updateId: string | undefined
      if (existing) {
        const replace = await dialog.confirm({
          title: `Update “${existing.name}”?`,
          body: 'A blueprint with this name already exists on this device. Replace it with this session’s workflow?',
          ok: 'Update',
        })
        if (!replace) return
        updateId = existing.id
      }
      const b = await dev.api.saveBlueprint({ name: trimmed, team: architecture({ ...team, members: team.members }) }, updateId)
      app.notify(updateId ? `Updated blueprint “${b.name}”` : `Saved blueprint “${b.name}”`, 'happy')
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      savingBlueprint = false
    }
  }

  async function disbandTeam() {
    if (disbanding || dev.online === false) return
    const ok = await dialog.confirm({
      title: 'Disband temporary team?',
      body: 'Stops temporary worker agents and returns this session to solo mode. Your main agent and conversation stay open.',
      ok: 'Disband',
      danger: true,
    })
    if (!ok) return
    disbanding = true
    error = ''
    try {
      await dev.api.disbandTeam(s.id)
      await app.refreshDev(dev)
      app.notify('Temporary team disbanded', 'loaf')
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      disbanding = false
    }
  }

  async function saveLiveTeam() {
    if (savingTeam || draftProblem) return
    savingTeam = true
    teamErr = ''
    try {
      const next = withBriefs(
        {
          members: draftMembers,
          claude_auto: draftClaudeAuto || undefined,
          plan_first: draftPlanFirst || undefined,
          blueprint: draftBlueprint || undefined,
          max_review_loops: draftMaxReviewLoops,
          paused: team.paused || undefined,
        },
        isGit,
      )
      const applyLive = draftNeedsRelay && draftApplyLive
      await dev.api.updateTeam(
        s.id,
        next,
        Object.keys(draftRenames).length ? draftRenames : undefined,
        applyLive,
      )
      await app.refreshDev(dev)
      editOpen = false
      app.notify(
        s.ended_at
          ? 'Team architecture saved. It will apply when you resume this session.'
          : applyLive
            ? 'Team updated and applied to running workers.'
            : 'Team updated live.',
        'happy',
      )
    } catch (e) {
      teamErr = e instanceof Error ? e.message : String(e)
    } finally {
      savingTeam = false
    }
  }

  async function pinNote() {
    const text = noteDraft.trim()
    if (!text || noteBusy) return
    noteBusy = true
    error = ''
    try {
      await dev.api.addSessionNote(s.id, text)
      noteDraft = ''
      await app.refreshDev(dev)
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      noteBusy = false
    }
  }

  async function removeNote(id: string) {
    error = ''
    try {
      await dev.api.deleteSessionNote(s.id, id)
      await app.refreshDev(dev)
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    }
  }

  const stateText: Record<string, string> = {
    paused: 'paused',
    remote: 'remote',
    starting: 'starting',
    sent: 'sent',
    working: 'working',
    done: 'done',
    needs_input: 'needs you',
    ended: 'stopped',
    refused: 'not sent',
    canceled: 'canceled',
  }
  const handoffStateLabel = (h: Handoff) => {
    if (h.state === 'needs_input') {
      if (h.reason === 'budget') return 'budget cap'
      if (h.reason === 'auth') return 'sign in'
    }
    if (h.state === 'ended' && h.reason === 'crash') return 'failed'
    return stateText[h.state] ?? h.state
  }
  const roleName = (r: string) => (r ? r[0].toUpperCase() + r.slice(1) : '')

  function focusAlerts() {
    teamLayout.alertsCollapsed = false
  }

  function onTeamKey(e: KeyboardEvent) {
    if (e.defaultPrevented || e.key !== 'Escape') return
    if (menuOpen) {
      e.preventDefault()
      menuOpen = false
    } else if (quickRole) {
      e.preventDefault()
      quickRole = null
    } else if (editOpen) {
      e.preventDefault()
      editOpen = false
    }
  }
</script>

<svelte:window onkeydown={onTeamKey} />

<div
  class="team"
  class:open
  class:in-factory={!!s.factory?.enabled}
  class:narrow={app.narrow}
  class:side
  class:side-left={!app.narrow && dock === 'left'}
  class:side-right={!app.narrow && dock === 'right'}
  class:floating
  class:surface={floating}
  class:dragging
  class:resizing
  class:paused
  style={panelStyle}
>
  <div
    class="head-row"
    role="presentation"
    onpointerdown={startFloatDrag}
    title={floating ? 'Drag header to move panel' : undefined}
  >
    {#if floating}<span class="fgrip"><Icon name="grip-horizontal" size={14} /></span>{/if}
    <button class="head" aria-expanded={open} onclick={toggleOpen}>
      <Icon name={open ? 'chevron-down' : 'chevron-right'} size={12} />
      <Icon name="network" size={14} />
      <span>Team</span>
      {#if team.temporary}<span class="temp-pill">Temporary</span>{/if}
      {#if paused}<span class="pause-pill">Paused</span>{/if}
      <span class="muted">{live.length} running</span>
      {#if handoffs.length}
        <span class="muted">{handoffs.filter((h) => h.state === 'done').length}/{handoffs.length} done</span>
      {/if}
      {#if teamSpendParts.length}
        <span class="spend mono" title="Total spend across all agents in this team session">
          {#each teamSpendParts as part (part)}<span>{part}</span>{/each}
        </span>
      {/if}
      {#if live.some((a) => a.state === 'needs_input')}<span class="ask">asks you</span>{/if}
    </button>

    {#if waiting.length}
      <button class="ask btn-pill" title="Show pending approvals" onclick={focusAlerts}>{waiting.length} to approve</button>
    {/if}
    {#if remoteOpen.length}
      <button class="ask remote-pill btn-pill" title="Show remote handoffs" onclick={focusAlerts}>{remoteOpen.length} remote</button>
    {/if}

    {#if !s.ended_at}
      <button
        class="ghost-btn"
        title="Add an agent with a job of its own to this team"
        disabled={dev.online === false}
        onclick={() => openEditTeam(true)}
      >
        <Icon name="plus" size={11} />
        Add role
      </button>
      <button
        class="ghost-btn"
        title="Change roles, models and permissions"
        disabled={dev.online === false}
        onclick={() => openEditTeam(false)}
      >
        <Icon name="pencil" size={11} />
        Edit
      </button>
      <button
        class="ghost-btn"
        class:pause-on={paused}
        title={paused
          ? 'Go on: held tasks are handed out again'
          : 'Hand out no new tasks for now, so you can talk to one agent'}
        disabled={dev.online === false || pausing}
        onclick={togglePause}
      >
        <Icon name={paused ? 'play' : 'pause'} size={11} />
        {paused ? 'Resume' : 'Pause'}
      </button>
    {/if}

    <div class="more-wrap">
      <button
        bind:this={menuBtn}
        class="ghost-btn icon-only"
        class:active={menuOpen || boardVisible}
        title="Team options, shared board & layout"
        aria-expanded={menuOpen}
        onclick={() => (menuOpen = !menuOpen)}
      >
        <Icon name="ellipsis" size={14} />
      </button>
    </div>
  </div>

  {#if paused}
    <div class="pause-bar" role="status">
      <Icon name="pause" size={13} />
      <span>
        <b>Soft pause active.</b> Orchestrator waiters and new delegations are on hold so you can guide any worker calmly.{#if pausedTasks.length}
          <b> {pausedTasks.length} {pausedTasks.length === 1 ? 'task' : 'tasks'} held.</b>
        {/if}
      </span>
      <button class="btn primary small-resume" disabled={dev.online === false || pausing} onclick={togglePause}>
        <Icon name="play" size={11} /> Resume
      </button>
    </div>
  {/if}

  {#if open}
    <div class="tcontent scroll">
      <div class="lounge-wrap">
        <CatLounge
          sources={[{ device: dev.url, session: s }]}
          night={!!s.factory?.enabled}
          singleSession
          compact
          {selectedAgentId}
          {splitAgentId}
          emptyMood="conductor"
          emptyLine="Squad standing by"
          onselect={(_d, _s, agentId) => agentId && onselect(agentId)}
          onapprove={focusAlerts}
          oneditrole={!s.ended_at ? openRoleDrawer : undefined}
        />
      </div>

      {#if boardVisible}
        <div class="board">
          <div class="board-head">
            <span class="btitle">Shared board</span>
            <span class="muted small">Contracts, asset paths &amp; rules visible to every role via <code>tofu team</code></span>
          </div>
          {#if notes.length}
            <ul class="notes">
              {#each notes as n (n.id)}
                <li>
                  <span class="nby mono">{n.by}</span>
                  <span class="ntext">{n.text}</span>
                  <button class="ndel" title="Remove note" aria-label="Remove note" onclick={() => removeNote(n.id)}>
                    <Icon name="x" size={11} />
                  </button>
                </li>
              {/each}
            </ul>
          {/if}
          <form
            class="note-form"
            onsubmit={(e) => {
              e.preventDefault()
              pinNote()
            }}
          >
            <input
              class="field"
              maxlength="500"
              placeholder="Pin a shared note (e.g. sword.obj: scale 0.5, pivot at handle; EquipSword event)…"
              bind:value={noteDraft}
            />
            <button class="btn small" type="submit" disabled={noteBusy || !noteDraft.trim()}>Pin</button>
          </form>
        </div>
      {/if}

      {#if subs.length}
        <ul class="subs" aria-label="Subagents at work">
          {#each subs as { a, x } (a.id + x.id)}
            <li>
              <button class="task" onclick={() => onselect(a.id, x.id)} title="Read what it does">
                <span class="st working">subagent</span>
                <span class="who">{a.role ? roleName(a.role) : ''}</span>
                <span class="what">{x.description || x.type || 'Subagent'}</span>
                <span class="muted small">{ago(x.started_at)}</span>
              </button>
            </li>
          {/each}
        </ul>
      {/if}

      {#if error}<p class="error">{error}</p>{/if}

      {#each crashLoops(handoffs) as c (c.role)}
        <p class="error">{roleName(c.role)} has failed {c.times} times in a row. Look at its last conversation in Done before handing it more work.</p>
      {/each}
      {#if s.merges?.length}
        <ul class="merges" aria-label="Merge queue">
          {#each s.merges as j (j.worktree)}
            <li><Icon name="git-merge" size={12} />{mergeText(j)}</li>
          {/each}
        </ul>
      {/if}

      {#if recent.length}
        <ul class="tasks">
          {#each recent as h (h.id)}
            <li>
              <button class="task" disabled={!h.to} onclick={() => h.to && onselect(h.to)} title={h.files?.length ? `${h.text}\nFiles: ${h.files.join(', ')}` : h.text}>
                <span class="st {h.state}">{handoffStateLabel(h)}</span>
                <span class="who">{roleName(h.by || ORCHESTRATOR)} → {roleName(h.role)}</span>
                {#if h.branch}<span class="muted small mono">{h.branch}</span>{/if}
                {#if h.wt_stat}<span class="muted small mono">{h.wt_stat}</span>{/if}
                {#if checkOf(h)}
                  <span class="st check-{checkOf(h)}" title={h.verify_note || (h.verified ? `By ${h.verified_by}` : 'It finished its turn, but nobody ran any checks on its work')}>
                    {checkText[checkOf(h) as keyof typeof checkText]}
                  </span>
                {/if}
                {#if h.merged_at}<span class="muted small">merged</span>{/if}
                {#if h.wt_dirty}<span class="st needs_input">{h.wt_dirty} dirty</span>{/if}
                {#if h.gate_alerts?.length}
                  <span class="st gate-flag" title={h.gate_alerts.join('\n')}>
                    {h.gate_alerts.length} gate {h.gate_alerts.length === 1 ? 'alert' : 'alerts'}
                  </span>
                {/if}
                <span class="what">{talkTitle(h.text)}</span>
                {#if h.tokens}<span class="muted small mono">{shortTok(h.tokens)} tok</span>{/if}
                <span class="muted small">{ago(h.done_at ?? h.at)}</span>
              </button>
              {#if h.gate_alerts?.length}
                <ul class="gate-alerts">
                  {#each h.gate_alerts as alert (alert)}
                    <li class="mono">{alert}</li>
                  {/each}
                </ul>
              {/if}
              {#if h.files?.length && onopenfile}
                <div class="fchips">
                  {#each h.files.slice(0, 5) as fp (fp)}
                    <button class="fchip mono" title="Open {fp}" onclick={() => onopenfile(fp)}>
                      <Icon name="file" size={10} /> {fp}
                    </button>
                  {/each}
                  {#if h.files.length > 5}
                    <span class="muted small">+{h.files.length - 5} more</span>
                  {/if}
                </div>
              {/if}
            </li>
          {/each}
        </ul>
      {/if}
    </div>
  {/if}

  {#if floating && open}
    <div class="fresize" role="presentation" title="Drag corner to resize" onpointerdown={startFloatResize}></div>
  {/if}
</div>

{#if menuOpen}
  <button class="menu-backdrop" aria-label="Close team menu" onclick={() => (menuOpen = false)}></button>
  <div class="tmenu surface" role="menu" style={menuStyle}>
    <button
      role="menuitem"
      onclick={() => {
        menuOpen = false
        const next = !boardVisible
        if (next) {
          if (app.narrow) mobileOpen = true
          else teamLayout.open = true
        }
        boardPref = next
      }}
    >
      <Icon name="list-checks" size={13} />
      <span>{boardVisible ? 'Hide shared board' : 'Shared board'}{#if notes.length} ({notes.length}){/if}</span>
    </button>
    <button
      role="menuitem"
      disabled={dev.online === false}
      onclick={() => {
        menuOpen = false
        openEditTeam()
      }}
    >
      <Icon name="pencil" size={13} />
      <span>Edit team &amp; roles</span>
    </button>
    <button
      role="menuitem"
      disabled={dev.online === false || savingBlueprint}
      onclick={() => {
        menuOpen = false
        saveSessionBlueprint()
      }}
    >
      <Icon name="workflow" size={13} />
      <span>Save as blueprint</span>
    </button>
    {#if team.temporary}
      <button
        role="menuitem"
        class="danger-item"
        disabled={dev.online === false || disbanding}
        onclick={() => {
          menuOpen = false
          disbandTeam()
        }}
      >
        <Icon name="x" size={13} />
        <span>{disbanding ? 'Disbanding…' : 'Disband temporary team'}</span>
      </button>
    {/if}
    {#if !app.narrow}
      <div class="tmenu-sep"></div>
      <div class="tmenu-dock">
        <span class="muted small">Dock</span>
        <div class="dock-seg" role="group" aria-label="Team panel position">
          <button class:on={dock === 'top'} title="Dock at top" onclick={() => ((teamLayout.dock = 'top'), (menuOpen = false))}>
            <Icon name="panel-top" size={12} />
          </button>
          <button class:on={dock === 'left'} title="Dock on left" onclick={() => ((teamLayout.dock = 'left'), (menuOpen = false))}>
            <Icon name="panel-left" size={12} />
          </button>
          <button class:on={dock === 'right'} title="Dock on right" onclick={() => ((teamLayout.dock = 'right'), (menuOpen = false))}>
            <Icon name="panel-right" size={12} />
          </button>
          <button class:on={dock === 'float'} title="Pop out as movable floating panel" onclick={() => ((teamLayout.dock = 'float'), (menuOpen = false))}>
            <Icon name="picture-in-picture-2" size={12} />
          </button>
        </div>
      </div>
    {/if}
  </div>
{/if}

{#if quickRole}
  {@const top = quickRole.role === ORCHESTRATOR}
  <div class="edit-scrim" role="presentation" onclick={() => (quickRole = null)}></div>
  <div class="quick-drawer surface" role="dialog" aria-label="Edit role {quickRole.role}">
    <div class="edit-head">
      <h3 class="title"><AgentIcon kind={quickRole.kind} size={16} /> @{quickRole.role}</h3>
      <button class="btn icon" title="Close" onclick={() => (quickRole = null)}><Icon name="x" size={15} /></button>
    </div>
    <div class="quick-body scroll">
      <div class="q-kinds">
        {#each quickKinds as k (k)}
          <button
            type="button"
            class="q-kind"
            class:sel={quickRole.kind === k}
            onclick={() => (quickRole = { ...quickRole!, kind: k, model: undefined, effort: undefined, mode: undefined })}
          >
            <AgentIcon kind={k} size={13} />{kindLabel[k] ?? k}
          </button>
        {/each}
      </div>

      <AgentSpec {dev} kind={quickRole.kind} bind:model={quickRole.model} bind:effort={quickRole.effort} bind:mode={quickRole.mode} />

      {#if !s.ended_at}
        {@const cap = quickRole.max && quickRole.max > 0 ? quickRole.max : 1}
        <div class="q-live">
          <div class="q-live-head">
            <span class="label">Live workers ({quickLiveAgents.length}{#if !top}/{cap}{/if})</span>
            {#if !top && quickLiveAgents.length < cap}
              <button
                type="button"
                class="btn small"
                disabled={spawningRole || dev.online === false}
                onclick={() => spawnRoleNow(quickRole!.role)}
              >
                <Icon name="play" size={11} />{spawningRole ? 'Starting…' : 'Start worker'}
              </button>
            {/if}
          </div>
          {#if quickLiveAgents.length}
            {#each quickLiveAgents as la (la.id)}
              <div class="q-live-row">
                <button type="button" class="q-live-open" onclick={() => ((quickRole = null), onselect(la.id))}>
                  <AgentIcon kind={la.kind} size={13} />
                  <span>{la.running?.model || la.model || kindLabel[la.kind] || la.kind}</span>
                  {#if la.mode}<span class="muted small mono">{la.mode === 'bypass' ? 'turbo' : la.mode}</span>{/if}
                  <span class="muted small">{agentStateText(la)}</span>
                </button>
                {#if !top}
                  <button
                    type="button"
                    class="btn icon"
                    title="Stop worker"
                    disabled={stoppingId === la.id || dev.online === false}
                    onclick={() => stopRoleAgent(la)}
                  >
                    <Icon name="square" size={11} />
                  </button>
                {/if}
              </div>
            {/each}
          {:else}
            <span class="muted small">Starts automatically on next handoff, or start now.</span>
          {/if}
        </div>
      {/if}

      {#if !top}
        <label class="qf">
          <span class="label">Max parallel workers</span>
          <input
            class="field mono"
            type="number"
            min="1"
            max="6"
            value={quickRole.max ?? 1}
            oninput={(e) => {
              const n = Math.max(1, Math.min(6, Number((e.currentTarget as HTMLInputElement).value) || 1))
              quickRole = { ...quickRole!, max: n > 1 ? n : undefined }
            }}
          />
        </label>
      {/if}

      <label class="qf">
        <span class="label">Instructions &amp; style</span>
        <textarea
          class="field q-textarea"
          rows="3"
          placeholder="Focus, tone, constraints, soft skills…"
          bind:value={quickRole.context}
        ></textarea>
      </label>

      <label class="qf">
        <span class="label">Owns / folders</span>
        <input class="field mono" maxlength="200" placeholder="e.g. src/ui/, shaders/" bind:value={quickRole.owns} />
      </label>

      <label class="qf">
        <span class="label">Linked skills <span class="muted small">(comma-separated)</span></span>
        <input class="field mono" maxlength="200" placeholder="e.g. anti-slop, godot-shaders" bind:value={quickSkillsText} />
      </label>

      {#if !top}
        <label class="q-chk">
          <input type="checkbox" bind:checked={quickRole.fresh} />
          <span>Fresh context per task (<code>/clear</code>)</span>
        </label>
        <label class="q-chk">
          <input type="checkbox" disabled={!isGit && !quickRole.worktree} bind:checked={quickRole.worktree} />
          <span>Own git worktree {!isGit ? '(needs git)' : ''}</span>
        </label>
      {/if}

      {#if quickRole.kind === 'claude' || quickRole.kind === 'agy' || quickRole.kind === 'opencode'}
        <label class="q-chk">
          <input type="checkbox" bind:checked={quickRole.native_agent} />
          <span>Native <code>--agent</code> file (survives <code>/clear</code>)</span>
        </label>
      {/if}

      <div class="q-fb">
        <div class="q-fb-head">
          <span class="label">If it runs out of quota</span>
          <button type="button" class="btn small" onclick={addQuickFallback}><Icon name="plus" size={12} />Add</button>
        </div>
        {#if quickRole.fallback?.length}
          {#each quickRole.fallback as fb, idx (idx)}
            <div class="q-fb-row">
              <select
                class="field"
                value={fb.kind}
                onchange={(e) => updateQuickFallback(idx, { kind: e.currentTarget.value, model: undefined })}
              >
                {#each FALLBACK_KINDS as fk (fk)}
                  <option value={fk}>{kindLabel[fk] ?? fk}</option>
                {/each}
              </select>
              <input
                class="field mono"
                placeholder="model (optional)"
                value={fb.model ?? ''}
                oninput={(e) => updateQuickFallback(idx, { model: e.currentTarget.value.trim() || undefined })}
              />
              <button type="button" class="btn icon" title="Remove" onclick={() => removeQuickFallback(idx)}>
                <Icon name="x" size={13} />
              </button>
            </div>
          {/each}
        {:else}
          <span class="muted small">Inherits global fallback rules (Settings).</span>
        {/if}
      </div>

      {#if quickHotACP && !quickNeedsRelay}
        <p class="muted small q-hint">Changes apply live to the running ACP worker (~30 ms, keeps context).</p>
      {/if}
      {#if quickNeedsRelay}
        <label class="q-chk">
          <input type="checkbox" bind:checked={quickApplyLive} />
          <span>Apply to running worker now (relays keeping worktree &amp; context)</span>
        </label>
      {/if}
      {#if quickErr}<p class="error small">{quickErr}</p>{/if}
    </div>
    <div class="edit-foot">
      {#if !top}
        <button
          type="button"
          class="btn danger-btn"
          disabled={removingRole || dev.online === false}
          onclick={removeQuickRole}
        >
          {removingRole ? 'Removing…' : 'Remove role'}
        </button>
      {:else}
        <button
          type="button"
          class="btn"
          onclick={() => {
            quickRole = null
            openEditTeam(false)
          }}
        >
          Full team…
        </button>
      {/if}
      <span class="grow"></span>
      <button type="button" class="btn" onclick={() => (quickRole = null)}>Cancel</button>
      <button type="button" class="btn primary" disabled={savingQuick} onclick={saveQuickRole}>
        {savingQuick ? 'Saving…' : 'Save role'}
      </button>
    </div>
  </div>
{/if}

{#if editOpen}
  <div class="edit-scrim" role="presentation" onclick={() => (editOpen = false)}></div>
  <div class="edit-sheet surface" role="dialog" aria-label="Edit team">
    <div class="edit-head">
      <h3 class="title">Edit team</h3>
      <button class="btn icon" title="Close" onclick={() => (editOpen = false)}><Icon name="x" /></button>
    </div>
    <div class="edit-body scroll">
      <TeamEditor
        {dev}
        project={s.project}
        {isGit}
        oninitgit={initLocalGit}
        live
        suggestedName={s.title}
        bind:members={draftMembers}
        bind:claudeAuto={draftClaudeAuto}
        bind:planFirst={draftPlanFirst}
        bind:blueprint={draftBlueprint}
        bind:maxReviewLoops={draftMaxReviewLoops}
        bind:renames={draftRenames}
      />
      {#if teamErr}<p class="error">{teamErr}</p>{/if}
    </div>
    <div class="edit-foot">
      {#if draftProblem}
        <span class="muted small why">{draftProblem}</span>
      {:else if draftNeedsRelay}
        <label class="q-chk foot-chk">
          <input type="checkbox" bind:checked={draftApplyLive} />
          <span>Apply to running workers now (relay)</span>
        </label>
      {/if}
      <button class="btn" onclick={() => (editOpen = false)}>Cancel</button>
      <button class="btn primary" disabled={savingTeam || !!draftProblem} onclick={saveLiveTeam}>
        {savingTeam ? 'Saving…' : 'Save team'}
      </button>
    </div>
  </div>
{/if}

<style>
  .team {
    flex: none;
    display: flex;
    flex-direction: column;
    border-bottom: 1px solid var(--line);
    font-size: 12.5px;
    color: var(--fg-soft);
    background: var(--bg);
    min-height: 0;
  }
  .team.open:not(.side):not(.floating) {
    max-height: clamp(156px, 36vh, 340px);
  }
  .team.open.in-factory:not(.side):not(.floating) {
    max-height: clamp(144px, 30vh, 288px);
  }
  @media (max-height: 820px) {
    .team.open:not(.side):not(.floating) {
      max-height: clamp(160px, 35vh, 280px);
    }
    .team.open.in-factory:not(.side):not(.floating) {
      max-height: clamp(160px, 34vh, 268px);
    }
  }
  .team.side {
    width: 380px;
    height: 100%;
    border-bottom: 0;
  }
  .team.side:not(.open) {
    width: 220px;
  }
  .team.side-left {
    border-right: 1px solid var(--line);
  }
  .team.side-right {
    border-left: 1px solid var(--line);
  }
  .team.floating {
    position: fixed;
    z-index: 38;
    border: var(--stroke) solid var(--line);
    border-radius: 16px;
    box-shadow: 0 12px 32px #00000028;
    overflow: hidden;
  }
  .team.floating.dragging,
  .team.floating.resizing {
    user-select: none;
  }
  .tcontent {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
  }
  .team.narrow .head-row {
    flex-wrap: wrap;
  }
  .team.narrow .head-row > .head {
    flex-basis: 100%;
  }
  .head-row {
    flex: none;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 4px 6px;
    padding: 4px 10px 4px 6px;
    border-bottom: 1px solid transparent;
  }
  .lounge-wrap {
    padding: 8px 12px 6px;
  }
  .ghost-btn {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    height: 26px;
    padding: 0 8px;
    border: 1px solid transparent;
    border-radius: 6px;
    background: transparent;
    color: var(--fg-soft);
    font-size: 12px;
    font-weight: 700;
  }
  .ghost-btn:hover:not(:disabled),
  .ghost-btn.active {
    background: var(--bg-hover);
    color: var(--fg);
  }
  .ghost-btn.icon-only {
    width: 26px;
    padding: 0;
    justify-content: center;
  }
  .ghost-btn.pause-on {
    background: color-mix(in srgb, var(--amber) 18%, transparent);
    color: var(--amber);
  }
  .more-wrap {
    position: relative;
  }
  .menu-backdrop {
    position: fixed;
    inset: 0;
    z-index: calc(var(--z-popover, 110) - 1);
    border: 0;
    background: transparent;
    cursor: default;
  }
  .tmenu {
    position: fixed;
    z-index: var(--z-popover, 110);
    min-width: 210px;
    max-height: calc(100vh - 16px);
    overflow-y: auto;
    padding: 6px;
    border-radius: 14px;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .tmenu > button {
    display: flex;
    align-items: center;
    gap: 8px;
    width: 100%;
    padding: 7px 10px;
    border: 0;
    border-radius: 8px;
    background: transparent;
    color: var(--fg);
    font-size: 12.5px;
    font-weight: 650;
    text-align: left;
  }
  .tmenu > button:hover:not(:disabled) {
    background: var(--bg-hover);
  }
  .tmenu > button.danger-item {
    color: var(--red);
  }
  .tmenu-sep {
    height: 1px;
    background: var(--line);
    margin: 4px 6px;
  }
  .tmenu-dock {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 4px 8px;
    gap: 8px;
  }
  .team.open .head-row,
  .team.paused .head-row {
    border-bottom-color: var(--line);
  }
  .team.floating .head-row {
    background: var(--bg-raise);
    cursor: grab;
    touch-action: none;
  }
  .team.floating.dragging .head-row {
    cursor: grabbing;
  }
  .fgrip {
    display: inline-flex;
    color: var(--muted);
    margin-left: 4px;
  }
  .head {
    flex: 1;
    min-width: 140px;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 5px 7px;
    padding: 4px 8px;
    border: 0;
    background: none;
    color: inherit;
    font-weight: 700;
    text-align: left;
  }
  .head .muted {
    white-space: nowrap;
  }
  .spend {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    color: var(--muted);
    font-size: 11px;
    font-weight: 600;
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  .edit-btn {
    flex: none;
    display: inline-flex;
    align-items: center;
    gap: 5px;
    height: 24px;
    padding: 0 8px;
    border: 1px solid var(--line);
    border-radius: 5px;
    background: var(--bg-raise);
    color: var(--fg-soft);
    font-size: 11.5px;
    font-weight: 700;
  }
  .edit-btn:hover,
  .edit-btn.active {
    border-color: var(--ink);
    color: var(--fg);
  }
  .edit-btn.pause-on {
    border-color: var(--amber);
    background: var(--amber);
    color: #fff;
  }
  .edit-btn.danger-pill:hover {
    border-color: var(--red);
    color: var(--red);
  }
  .dock-seg {
    flex: none;
    display: inline-flex;
    align-items: center;
    gap: 1px;
    padding: 2px;
    border: 1px solid var(--line);
    border-radius: 9px;
    background: var(--bg-raise);
  }
  .dock-seg button {
    display: grid;
    place-items: center;
    width: 22px;
    height: 20px;
    padding: 0;
    border: 0;
    border-radius: 6px;
    background: none;
    color: var(--muted);
  }
  .dock-seg button:hover {
    background: var(--bg-hover);
    color: var(--fg);
  }
  .dock-seg button.on {
    background: var(--ink);
    color: var(--bg);
  }
  .pause-pill {
    padding: 1px 7px;
    border-radius: 3px;
    background: var(--amber);
    color: #fff;
    font-size: 10.5px;
    font-weight: 800;
  }
  .pause-bar {
    flex: none;
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 6px 12px;
    background: color-mix(in srgb, var(--amber) 14%, var(--bg-raise));
    border-bottom: 1px solid color-mix(in srgb, var(--amber) 40%, var(--line));
    color: var(--fg);
    font-size: 12px;
  }
  .pause-bar span {
    flex: 1;
    min-width: 0;
  }
  .small-resume {
    flex: none;
    height: 26px;
    padding: 0 10px;
    font-size: 11.5px;
  }
  .fresize {
    position: absolute;
    right: 0;
    bottom: 0;
    width: 16px;
    height: 16px;
    cursor: nwse-resize;
    touch-action: none;
  }
  .fresize::after {
    content: '';
    position: absolute;
    right: 4px;
    bottom: 4px;
    width: 7px;
    height: 7px;
    border-right: 2px solid var(--muted);
    border-bottom: 2px solid var(--muted);
    border-radius: 0 0 2px 0;
    opacity: 0.65;
  }
  .temp-pill {
    color: var(--muted);
    font-size: 11px;
    font-weight: 600;
  }
  .board {
    margin: 6px 12px 8px;
    padding: 8px 10px;
    border: var(--stroke) solid var(--line);
    border-radius: 12px;
    background: var(--bg-raise);
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .board-head {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: 4px 8px;
  }
  .btitle {
    font-weight: 800;
    color: var(--fg);
    font-size: 12px;
  }
  .notes {
    margin: 0;
    padding: 0;
    list-style: none;
    display: flex;
    flex-direction: column;
    gap: 3px;
  }
  .notes li {
    display: flex;
    align-items: flex-start;
    gap: 6px;
    padding: 3px 6px;
    border-radius: 8px;
    background: var(--bg);
  }
  .nby {
    flex: none;
    padding: 0 5px;
    border-radius: 6px;
    background: var(--bg-hover);
    color: var(--fg);
    font-size: 10.5px;
    font-weight: 700;
  }
  .ntext {
    flex: 1;
    min-width: 0;
    color: var(--fg);
    font-size: 12px;
    word-break: break-word;
  }
  .ndel {
    flex: none;
    display: grid;
    place-items: center;
    width: 18px;
    height: 18px;
    padding: 0;
    border: 0;
    border-radius: 6px;
    background: none;
    color: var(--muted);
  }
  .ndel:hover {
    background: var(--bg-hover);
    color: var(--red);
  }
  .note-form {
    display: flex;
    gap: 6px;
  }
  .note-form .field {
    flex: 1;
    min-width: 0;
    height: 28px;
    padding: 0 8px;
    font-size: 12px;
  }
  .note-form .btn.small {
    height: 28px;
    padding: 0 12px;
    font-size: 12px;
  }
  .xray {
    color: var(--blue);
    font-weight: 700;
  }
  .fchips {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 4px 10px;
    padding: 0 6px 4px 76px;
  }
  .fchip {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    padding: 0;
    border: 0;
    background: none;
    color: var(--muted);
    font-size: 11px;
    max-width: 240px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .fchip:hover {
    color: var(--fg);
    text-decoration: underline;
    text-underline-offset: 2px;
  }
  .st.check-passed {
    color: var(--green);
  }
  .st.check-failed {
    color: var(--red);
  }
  .merges {
    margin: 0;
    padding: 4px 12px;
    list-style: none;
    font-size: 12px;
    color: var(--fg-soft);
  }
  .merges li {
    display: flex;
    align-items: center;
    gap: 6px;
  }
  .st.gate-flag {
    border: 1px solid color-mix(in srgb, var(--amber) 48%, var(--line));
    border-bottom: 2px solid var(--amber);
    background: color-mix(in srgb, var(--amber) 10%, var(--bg-raise));
    color: var(--amber);
  }
  .gate-alerts {
    margin: 2px 6px 4px 76px;
    padding: 5px 8px;
    list-style: none;
    border: 1px solid color-mix(in srgb, var(--amber) 45%, var(--line));
    border-bottom: 2px solid var(--amber);
    border-radius: 4px;
    background: color-mix(in srgb, var(--amber) 7%, var(--bg-raise));
    color: var(--fg-soft);
    font-size: 11px;
    line-height: 1.4;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .edit-scrim {
    position: fixed;
    inset: 0;
    z-index: var(--z-sheet, 120);
    background: #2623222e;
    backdrop-filter: blur(1.5px);
  }
  .edit-sheet {
    position: fixed;
    z-index: calc(var(--z-sheet, 120) + 1);
    top: 4vh;
    left: 50%;
    transform: translateX(-50%);
    width: min(1040px, calc(100vw - 28px));
    max-height: 92vh;
    display: flex;
    flex-direction: column;
  }
  .quick-drawer {
    position: fixed;
    z-index: calc(var(--z-sheet, 120) + 1);
    top: 50%;
    left: 50%;
    transform: translate(-50%, -50%);
    width: min(460px, calc(100vw - 24px));
    max-height: 86vh;
    display: flex;
    flex-direction: column;
  }
  .quick-drawer .edit-head h3 {
    display: inline-flex;
    align-items: center;
    gap: 7px;
  }
  .quick-body {
    flex: 1;
    min-height: 0;
    padding: 8px 18px 14px;
    display: flex;
    flex-direction: column;
    gap: 10px;
  }
  .q-kinds {
    display: flex;
    flex-wrap: wrap;
    gap: 5px;
  }
  .q-kind {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    height: 28px;
    padding: 0 9px;
    border: 1px solid var(--line);
    border-radius: 5px;
    background: var(--bg-side);
    color: var(--fg-soft);
    font: inherit;
    font-size: 12px;
    font-weight: 650;
    cursor: pointer;
  }
  .q-kind.sel {
    border-color: var(--ink);
    background: var(--bg-raise);
    color: var(--fg);
  }
  .qf {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .q-chk {
    display: flex;
    align-items: center;
    gap: 7px;
    font-size: 12.5px;
    cursor: pointer;
  }
  .q-fb {
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding-top: 6px;
    border-top: 1px solid var(--line);
  }
  .q-fb-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
  }
  .q-fb-row {
    display: grid;
    grid-template-columns: 120px 1fr auto;
    gap: 6px;
    align-items: center;
  }
  .edit-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 12px 12px 4px 20px;
  }
  .edit-head h3 {
    margin: 0;
    font-size: 19px;
  }
  .edit-body {
    flex: 1;
    min-height: 0;
    padding: 8px 20px 12px;
  }
  .edit-foot {
    display: flex;
    align-items: center;
    justify-content: flex-end;
    gap: 8px;
    padding: 10px 20px 14px;
    border-top: 1px solid var(--line);
  }
  .edit-foot .why {
    margin-right: auto;
  }
  @media (max-width: 760px) {
    .edit-sheet {
      top: auto;
      bottom: 0;
      width: 100vw;
      max-height: 94dvh;
      border-radius: var(--r-lg) var(--r-lg) 0 0;
      border-bottom: 0;
      padding-bottom: env(safe-area-inset-bottom);
    }
    .edit-head {
      padding: 12px 10px 4px 14px;
    }
    .edit-body {
      padding: 8px 14px 12px;
    }
    .edit-foot {
      padding: 10px 14px 14px;
      flex-wrap: wrap;
    }
    .fchips,
    .gate-alerts {
      padding-left: 6px;
      margin-left: 6px;
    }
  }
  .ask {
    margin-left: auto;
    padding: 1px 8px;
    border-radius: 3px;
    border: 1px solid color-mix(in srgb, var(--amber) 48%, var(--line));
    border-bottom: 2px solid var(--amber);
    background: color-mix(in srgb, var(--amber) 9%, var(--bg-raise));
    color: var(--amber);
    font-size: 11.5px;
    white-space: nowrap;
  }
  .btn-pill {
    margin-left: 0;
    font-weight: 700;
    cursor: pointer;
  }
  .ask.remote-pill {
    border-color: color-mix(in srgb, var(--blue) 48%, var(--line));
    border-bottom-color: var(--blue);
    background: color-mix(in srgb, var(--blue) 9%, var(--bg-raise));
    color: var(--blue);
  }
  .dev-pill {
    display: inline-flex;
    align-items: center;
    gap: 3px;
    flex: none;
    max-width: 68px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    padding: 0 5px;
    border: 1px solid var(--line);
    border-bottom: 2px solid var(--blue);
    border-radius: 3px;
    background: var(--bg-side);
    color: var(--fg-soft);
    font-size: 10px;
    font-weight: 700;
  }
  .graph {
    padding: 6px 12px 8px;
  }
  .list {
    margin: 0;
    padding: 6px 12px 8px;
    list-style: none;
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .lnode {
    display: flex;
    flex-direction: column;
    gap: 1px;
    padding: 6px 10px;
    border: var(--stroke) solid var(--line);
    border-radius: 12px;
    background: var(--bg-raise);
  }
  .rname {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .flag {
    margin-left: auto;
    flex: none;
    padding: 0 6px;
    border-radius: 3px;
    background: var(--bg-hover);
    font-size: 10.5px;
    font-weight: 700;
    color: var(--amber);
  }
  .ask-flag {
    background: var(--amber);
    color: #fff;
  }
  .line {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .subs {
    margin: 0;
    padding: 4px 6px 4px;
    list-style: none;
  }
  .nname {
    display: flex;
    align-items: center;
    gap: 6px;
    color: var(--fg);
    font-weight: 750;
  }
  .kind {
    display: inline-flex;
    align-items: center;
    color: var(--fg-soft);
  }
  .small {
    font-size: 11px;
  }
  .waits {
    color: var(--blue);
  }
  .dots {
    display: flex;
    gap: 2px;
    margin-top: 2px;
  }
  .dot {
    display: grid;
    place-items: center;
    width: 18px;
    height: 18px;
    padding: 0;
    border: 0;
    border-radius: 6px;
    background: none;
  }
  .dot:hover {
    background: var(--bg-hover);
  }
  .error {
    margin: 4px 12px 8px;
    color: var(--red);
  }
  .tasks {
    margin: 0;
    padding: 4px 6px 6px;
    list-style: none;
  }
  .task {
    display: flex;
    align-items: center;
    gap: 8px;
    width: 100%;
    padding: 3px 6px;
    border: 0;
    border-radius: 8px;
    background: none;
    color: inherit;
    text-align: left;
  }
  .task:hover:not(:disabled) {
    background: var(--bg-hover);
  }
  .st {
    flex: none;
    min-width: 62px;
    font-weight: 700;
    font-size: 11px;
    color: var(--muted);
  }
  .st.working,
  .st.starting,
  .st.sent {
    color: var(--blue);
  }
  .st.done {
    color: var(--green, var(--fg-soft));
  }
  .st.needs_input,
  .st.paused {
    color: var(--amber);
  }
  .who {
    flex: none;
    font-weight: 700;
    color: var(--fg);
  }
  .what {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .q-live {
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 8px 0;
    border-top: 1px solid var(--line);
    border-bottom: 1px solid var(--line);
  }
  .q-live-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }
  .q-live-row {
    display: flex;
    align-items: center;
    gap: 6px;
  }
  .q-live-open {
    flex: 1;
    min-width: 0;
    display: flex;
    align-items: center;
    gap: 7px;
    padding: 5px 8px;
    border: 0;
    border-radius: 6px;
    background: var(--bg-side);
    color: var(--fg);
    font-size: 12.5px;
    text-align: left;
  }
  .q-live-open:hover {
    background: var(--bg-hover);
  }
  .q-textarea {
    resize: vertical;
    min-height: 62px;
    line-height: 1.45;
  }
  .q-hint {
    margin: 0;
  }
  .danger-btn {
    color: var(--red);
  }
  .foot-chk {
    margin-right: auto;
  }
</style>
