<script lang="ts">
  import { untrack } from 'svelte'
  import { app, type Dev } from '../state.svelte'
  import { dialog } from '../dialog.svelte'
  import { kindLabel, since } from '../sessions'
  import { brief, withBriefs } from '../team'
  import type { Blueprint, Cron, CronRun, CronRunMode, CronWakeOn, Project, Team } from '../types'
  import AgentIcon from './AgentIcon.svelte'
  import Cat from './Cat.svelte'
  import Icon from './Icon.svelte'
  import Loading from './Loading.svelte'
  import Switch from './Switch.svelte'

  // Scheduled Crons per device (ADR 0027). Reusable prompts/workflows live as
  // native Skills in Extensions (ADR 0029).
  const SCHEDULE_PRESETS = [
    { label: 'Hourly', expr: '@hourly' },
    { label: 'Daily', expr: '@daily' },
    { label: 'Daily 03:00', expr: '0 3 * * *' },
    { label: 'Weekdays 09:00', expr: '0 9 * * 1-5' },
    { label: 'Weekly', expr: '@weekly' },
  ] as const

  const DEFAULT_AGENTS = ['claude', 'agy', 'opencode', 'codex']

  let deviceURL = $state(app.devices.find((d) => d.online !== false)?.url ?? app.devices[0]?.url ?? '')

  // Keep selected device valid as devices appear/change.
  $effect(() => {
    const list = app.devices
    if (!list.length) return
    if (!list.some((d) => d.url === untrack(() => deviceURL))) {
      deviceURL = list.find((d) => d.online !== false)?.url ?? list[0].url
    }
  })

  const dev = $derived(app.dev(deviceURL) ?? app.devices[0])
  const availableAgents = $derived.by(() => {
    const raw = (dev?.info?.agents ?? []).filter((a) => a !== 'shell')
    return raw.length ? raw : DEFAULT_AGENTS
  })

  let crons = $state<Cron[]>([])
  let blueprints = $state<Blueprint[]>([])
  let projects = $state<Project[]>([])
  let loading = $state(false)
  let error = $state('')

  // Per-cron transient state.
  let toggling = $state<Record<string, boolean>>({})
  let runningCron = $state<Record<string, boolean>>({})
  let openHistory = $state<Record<string, boolean>>({})
  let openRunLog = $state<Record<string, boolean>>({})
  let runsByCron = $state<Record<string, CronRun[]>>({})
  let loadingRuns = $state<Record<string, boolean>>({})

  async function loadAll(target: Dev | undefined = dev) {
    if (!target || target.online === false) {
      crons = []
      blueprints = []
      projects = []
      loading = false
      error = ''
      return
    }
    loading = true
    error = ''
    try {
      const [cs, bps, ps] = await Promise.all([
        target.api.crons(),
        target.api.blueprints().catch(() => [] as Blueprint[]),
        app.loadProjects(target, true).catch(() => [] as Project[]),
      ])
      if (dev !== target) return
      crons = cs
      blueprints = bps
      projects = ps
    } catch (e) {
      if (dev !== target) return
      error = e instanceof Error ? e.message : String(e)
    } finally {
      if (dev === target) loading = false
    }
  }

  $effect(() => {
    const d = dev
    const online = d?.online
    openHistory = {}
    runsByCron = {}
    if (!d || online === false) {
      crons = []
      blueprints = []
      projects = []
      loading = false
      error = ''
      return
    }
    untrack(() => loadAll(d))
  })

  const activeProjects = $derived(projects.filter((p) => !p.archived))

  function projectName(id: string): string {
    return projects.find((p) => p.id === id)?.name ?? id
  }

  function defaultProjectID(fallback = ''): string {
    if (fallback && projects.some((p) => p.id === fallback)) return fallback
    const ps = activeProjects.length ? activeProjects : projects
    return ps.find((p) => p.id !== 'scratch')?.id ?? ps[0]?.id ?? ''
  }

  function defaultAgentKind(preferred = ''): string {
    if (preferred && availableAgents.includes(preferred)) return preferred
    return availableAgents.includes('claude') ? 'claude' : availableAgents[0] ?? 'claude'
  }

  function agentShort(kind?: string): string {
    if (kind === 'claude') return 'Claude'
    return kindLabel[kind ?? ''] ?? kind ?? 'Agent'
  }

  function modeSummary(item: Cron): string {
    const rm = item.run_mode || 'agent'
    if (rm === 'script') {
      return item.script_cmd ? `Script (0 tok)` : `.tofu/checks/ (0 tok)`
    }
    const prefix = rm === 'wake_gate' ? 'Wake-gate → ' : ''
    if (item.team) {
      const n = item.team.members?.length ?? 0
      const bp = item.team.blueprint ? ` (${item.team.blueprint})` : ''
      return `${prefix}Team ${n} roles${bp}`
    }
    return `${prefix}${agentShort(item.kind)}`
  }

  function runStatusText(status?: string): string {
    switch (status) {
      case 'skipped_clean':
        return 'Clean (0 tok)'
      case 'script_ok':
        return 'Passed (0 tok)'
      case 'script_failed':
        return 'Failed (0 tok)'
      case 'started':
        return 'Woke agent'
      case 'error':
        return 'Error'
      default:
        return status || 'Ran'
    }
  }

  function runIsOk(status?: string): boolean {
    return status === 'skipped_clean' || status === 'script_ok' || status === 'started'
  }

  function runIsBad(status?: string): boolean {
    return status === 'error' || status === 'script_failed'
  }

  function scheduleLabel(expr: string): string {
    return SCHEDULE_PRESETS.find((p) => p.expr === expr)?.label ?? expr
  }

  function formatTime(unix: number): string {
    return new Date(unix * 1000).toLocaleString(undefined, {
      month: 'short',
      day: 'numeric',
      hour: '2-digit',
      minute: '2-digit',
    })
  }

  function openSession(sessionId: string) {
    if (!dev || !sessionId) return
    app.route = { name: 'session', device: dev.url, id: sessionId }
  }

  function parseStopPct(raw: string): { value: number | undefined; error: string } {
    const t = raw.trim()
    if (!t) return { value: undefined, error: '' }
    const n = Number(t)
    if (!Number.isFinite(n) || n < 0 || n > 1000) {
      return { value: undefined, error: 'Stop budget must be a number between 0 and 1000.' }
    }
    return { value: n, error: '' }
  }

  // --- Cron actions ---

  async function toggleCron(c: Cron, on: boolean) {
    if (!dev || toggling[c.id]) return
    toggling[c.id] = true
    try {
      const updated = await dev.api.saveCron(
        {
          name: c.name,
          project: c.project,
          schedule: c.schedule,
          enabled: on,
          run_mode: c.run_mode,
          script_cmd: c.script_cmd,
          wake_on: c.wake_on,
          notify_always: c.notify_always,
          kind: c.team ? undefined : c.kind,
          model: c.team ? undefined : c.model,
          effort: c.team ? undefined : c.effort,
          mode: c.team ? undefined : c.mode,
          team: c.team,
          prompt: c.prompt,
          worktree: c.team ? false : c.worktree,
          stop_pct: c.stop_pct,
        },
        c.id,
      )
      crons = crons.map((x) => (x.id === c.id ? updated : x))
      app.notify(`${c.name} ${on ? 'enabled' : 'paused'}`, on ? 'happy' : 'sleepy')
    } catch (e) {
      app.notify(e instanceof Error ? e.message : String(e), 'grumpy')
    } finally {
      toggling[c.id] = false
    }
  }

  async function runCronNow(c: Cron) {
    if (!dev || runningCron[c.id]) return
    runningCron[c.id] = true
    try {
      const run = await dev.api.runCron(c.id)
      if (run.status === 'error' || run.status === 'script_failed') {
        app.notify(run.error || `Cron "${c.name}" failed`, 'grumpy')
      } else if (run.status === 'skipped_clean' || run.status === 'script_ok') {
        app.notify(`"${c.name}" clean (0 tokens)`, 'happy')
      } else {
        app.notify(`Started "${c.name}"`, 'happy')
      }
      await Promise.all([
        loadAll(dev),
        app.refreshDev(dev),
        openHistory[c.id] ? loadCronRuns(c.id) : Promise.resolve(),
      ])
    } catch (e) {
      app.notify(e instanceof Error ? e.message : String(e), 'grumpy')
    } finally {
      runningCron[c.id] = false
    }
  }

  async function loadCronRuns(id: string) {
    const target = dev
    if (!target) return
    loadingRuns[id] = true
    try {
      const runs = await target.api.cronRuns(id)
      if (dev === target) runsByCron[id] = runs
    } catch (e) {
      if (dev === target) app.notify(e instanceof Error ? e.message : String(e), 'grumpy')
    } finally {
      if (dev === target) loadingRuns[id] = false
    }
  }

  function toggleHistory(c: Cron) {
    const next = !openHistory[c.id]
    openHistory[c.id] = next
    if (next) loadCronRuns(c.id)
  }

  async function removeCron(c: Cron) {
    if (!dev) return
    const ok = await dialog.confirm({
      title: `Delete "${c.name}"?`,
      body: 'Scheduled runs will stop. Sessions it already started are kept.',
      ok: 'Delete',
      danger: true,
      mood: 'grumpy',
    })
    if (!ok) return
    try {
      await dev.api.deleteCron(c.id)
      crons = crons.filter((x) => x.id !== c.id)
      app.notify(`Deleted "${c.name}"`, 'sleepy')
    } catch (e) {
      app.notify(e instanceof Error ? e.message : String(e), 'grumpy')
    }
  }

  // --- Cron modal ---

  interface CronForm {
    id: string
    name: string
    project: string
    schedule: string
    runMode: CronRunMode
    scriptCmd: string
    wakeOn: CronWakeOn
    notifyAlways: boolean
    mode: 'solo' | 'blueprint'
    kind: string
    agentModel?: string
    agentEffort?: string
    agentMode?: string
    blueprintId: string
    existingTeam: Team | null
    prompt: string
    worktree: boolean
    stopPct: string
    enabled: boolean
  }

  let cronModal = $state<CronForm | null>(null)
  let cronBusy = $state(false)
  let cronErr = $state('')

  function matchBlueprint(team?: Team): { blueprintId: string; existingTeam: Team | null } {
    if (!team) return { blueprintId: blueprints[0]?.id ?? '', existingTeam: null }
    const found = team.blueprint ? blueprints.find((b) => b.name === team.blueprint) : undefined
    if (found) return { blueprintId: found.id, existingTeam: team }
    return { blueprintId: '__existing__', existingTeam: team }
  }

  function openNewCron(prefill?: Partial<CronForm>) {
    cronErr = ''
    cronModal = {
      id: '',
      name: prefill?.name ?? '',
      project: prefill?.project ?? defaultProjectID(),
      schedule: prefill?.schedule ?? '@daily',
      runMode: prefill?.runMode ?? 'wake_gate',
      scriptCmd: prefill?.scriptCmd ?? '',
      wakeOn: prefill?.wakeOn ?? 'nonzero',
      notifyAlways: prefill?.notifyAlways ?? false,
      mode: prefill?.mode ?? 'solo',
      kind: defaultAgentKind(prefill?.kind),
      agentMode: prefill?.agentMode ?? 'bypass',
      blueprintId: prefill?.blueprintId ?? (blueprints[0]?.id ?? ''),
      existingTeam: prefill?.existingTeam ?? null,
      prompt: prefill?.prompt ?? '',
      worktree: prefill?.worktree ?? false,
      stopPct: prefill?.stopPct ?? '',
      enabled: prefill?.enabled ?? true,
    }
  }

  function openEditCron(c: Cron) {
    cronErr = ''
    const matched = matchBlueprint(c.team)
    cronModal = {
      id: c.id,
      name: c.name,
      project: c.project,
      schedule: c.schedule,
      runMode: c.run_mode ?? 'agent',
      scriptCmd: c.script_cmd ?? '',
      wakeOn: c.wake_on ?? 'nonzero',
      notifyAlways: !!c.notify_always,
      mode: c.team ? 'blueprint' : 'solo',
      kind: defaultAgentKind(c.kind),
      agentModel: c.model,
      agentEffort: c.effort,
      agentMode: c.mode ?? '',
      blueprintId: matched.blueprintId,
      existingTeam: matched.existingTeam,
      prompt: c.prompt ?? '',
      worktree: !!c.worktree,
      stopPct: c.stop_pct != null ? String(c.stop_pct) : '',
      enabled: c.enabled,
    }
  }

  function resolveTeam(mode: 'solo' | 'blueprint', blueprintId: string, existingTeam: Team | null): { team?: Team; error: string } {
    if (mode !== 'blueprint') return { team: undefined, error: '' }
    if (blueprintId === '__existing__' && existingTeam) return { team: existingTeam, error: '' }
    const bp = blueprints.find((b) => b.id === blueprintId)
    if (!bp) return { team: undefined, error: 'Choose a saved blueprint (create one in New Session → Orchestra).' }
    return { team: withBriefs({ ...bp.team, blueprint: bp.name }), error: '' }
  }

  async function saveCronForm() {
    if (!dev || !cronModal || cronBusy) return
    const f = cronModal
    if (!f.name.trim()) {
      cronErr = 'Name is required.'
      return
    }
    if (!f.project) {
      cronErr = 'Pick a project.'
      return
    }
    if (!f.schedule.trim()) {
      cronErr = 'Schedule is required.'
      return
    }
    const isScriptOnly = f.runMode === 'script'
    const { team, error: teamErr } = isScriptOnly ? { team: undefined, error: '' } : resolveTeam(f.mode, f.blueprintId, f.existingTeam)
    if (teamErr) {
      cronErr = teamErr
      return
    }
    const { value: stop_pct, error: pctErr } = parseStopPct(f.stopPct)
    if (pctErr) {
      cronErr = pctErr
      return
    }
    cronBusy = true
    cronErr = ''
    try {
      const payload: Omit<Cron, 'id'> = {
        name: f.name.trim(),
        project: f.project,
        schedule: f.schedule.trim(),
        enabled: f.enabled,
        run_mode: f.runMode,
        script_cmd: f.runMode === 'agent' ? undefined : f.scriptCmd.trim() || undefined,
        wake_on: f.runMode === 'wake_gate' ? f.wakeOn : undefined,
        notify_always: f.runMode === 'script' ? f.notifyAlways || undefined : undefined,
        kind: isScriptOnly || team ? undefined : f.kind,
        model: isScriptOnly || team ? undefined : f.agentModel || undefined,
        effort: isScriptOnly || team ? undefined : f.agentEffort || undefined,
        mode: isScriptOnly || team ? undefined : f.agentMode || undefined,
        team,
        prompt: isScriptOnly ? undefined : f.prompt.trim() || undefined,
        worktree: isScriptOnly || team ? false : f.worktree || undefined,
        stop_pct: isScriptOnly ? undefined : stop_pct,
      }
      const saved = await dev.api.saveCron(payload, f.id || undefined)
      crons = f.id ? crons.map((x) => (x.id === saved.id ? saved : x)) : [saved, ...crons]
      app.notify(f.id ? `Updated "${saved.name}"` : `Scheduled "${saved.name}"`, 'happy')
      cronModal = null
    } catch (e) {
      cronErr = e instanceof Error ? e.message : String(e)
    } finally {
      cronBusy = false
    }
  }

  function onKey(e: KeyboardEvent) {
    if (e.defaultPrevented) return
    if (e.key === 'Escape' && cronModal) cronModal = null
  }
</script>

<svelte:window onkeydown={onKey} />

<div class="auto scroll">
  <header class="top">
    <div class="top-left">
      {#if app.narrow}
        <button class="btn icon" title="Back" onclick={() => (app.route = { name: 'home' })}>
          <Icon name="arrow-left" size={18} />
        </button>
      {/if}
      <h2 class="title">Schedules</h2>
      {#if app.devices.length > 1}
        <select class="dev-select" aria-label="Device" bind:value={deviceURL}>
          {#each app.devices as d (d.url)}
            <option value={d.url}>{d.name || d.url}{d.online === false ? ' (offline)' : ''}</option>
          {/each}
        </select>
      {/if}
    </div>

    <div class="top-right">
      <button class="btn icon" title="Refresh" disabled={!dev || dev.online === false || loading} onclick={() => loadAll()}>
        <Icon name="refresh-cw" size={15} />
      </button>
      <button class="btn primary" disabled={!dev || dev.online === false} onclick={() => openNewCron()}>
        <Icon name="plus" size={15} />
        <span>New cron</span>
      </button>
    </div>
  </header>

  <div class="content">
    {#if !dev}
      <div class="none">
        <Cat mood="sleepy" size={64} />
        <span class="muted">No paired devices yet</span>
      </div>
    {:else if dev.online === false}
      <div class="none">
        <Cat mood="grumpy" size={64} />
        <span class="muted">{dev.name || dev.url} is offline ({dev.error || 'unreachable'})</span>
      </div>
    {:else}
      {#if error}<p class="error">{error}</p>{/if}

      <p class="info muted">
        <Icon name="clock" size={15} />
        <span>Crons run while this computer is on and never auto-retry. Wake-gate runs scripts or .tofu/checks/ at 0 tokens and wakes an agent only when needed.</span>
      </p>

      {#if loading && !crons.length}
        <Loading />
      {:else if !crons.length}
        <div class="none">
          <Cat mood="night" size={64} />
          <span class="muted">No scheduled crons yet</span>
          <div class="quick-presets">
            <button
              class="btn outline"
              onclick={() =>
                openNewCron({
                  name: 'Checks & fix failures',
                  schedule: '0 3 * * *',
                  runMode: 'wake_gate',
                  wakeOn: 'nonzero',
                  scriptCmd: '',
                  worktree: true,
                  prompt: 'Fix the failing checks reported above and verify with `tofu check`.',
                })}
            >
              Run .tofu/checks/ &amp; fix failures
            </button>
            <button
              class="btn"
              onclick={() =>
                openNewCron({
                  name: 'Nightly build check',
                  schedule: '0 3 * * *',
                  runMode: 'script',
                  scriptCmd: '',
                })}
            >
              Nightly check (0 tokens)
            </button>
          </div>
        </div>
      {:else}
        <div class="cards">
            {#each crons as c (c.id)}
              <article class="card" class:disabled={!c.enabled}>
                <div class="card-head">
                  <div class="card-title-row">
                    <span class="card-name">{c.name}</span>
                    <span class="badge mono" title={scheduleLabel(c.schedule)}>{c.schedule}</span>
                    {#if c.worktree}
                      <span class="pill">
                        <Icon name="git-branch" size={11} />
                        <span>worktree</span>
                      </span>
                    {/if}
                    {#if c.stop_pct != null && c.stop_pct > 0}
                      <span class="pill mono">stop ≤ {c.stop_pct}%</span>
                    {/if}
                  </div>
                  <div class="card-switch">
                    <Switch
                      label={c.enabled ? 'On' : 'Off'}
                      on={c.enabled}
                      busy={!!toggling[c.id]}
                      onchange={(on) => toggleCron(c, on)}
                    />
                  </div>
                </div>

                <div class="meta">
                  <span class="meta-item">
                    <Icon name="folder" size={13} />
                    <span>{projectName(c.project)}</span>
                  </span>
                  <span class="dot">·</span>
                  <span class="meta-item">
                    {#if c.team}
                      <Icon name="network" size={13} />
                    {:else if c.kind}
                      <AgentIcon kind={c.kind} size={13} />
                    {:else}
                      <Icon name="bot" size={13} />
                    {/if}
                    <span>{modeSummary(c)}</span>
                  </span>
                </div>

                {#if c.prompt}
                  <p class="prompt-preview">{c.prompt}</p>
                {/if}

                <div class="card-foot">
                  <div class="last-run">
                    {#if c.last_run_at}
                      <span class="status-dot" class:ok={runIsOk(c.last_status)} class:bad={runIsBad(c.last_status)}></span>
                      {#if c.last_session_id}
                        <button
                          type="button"
                          class="link-btn"
                          title="Open last session ({formatTime(c.last_run_at)})"
                          onclick={() => openSession(c.last_session_id!)}
                        >
                          <span>{runStatusText(c.last_status)} {since(c.last_run_at)}</span>
                        </button>
                      {:else}
                        <span class="small muted" title={c.last_error || formatTime(c.last_run_at)}>
                          {runStatusText(c.last_status)} {since(c.last_run_at)}
                        </span>
                      {/if}
                      {#if c.last_error}
                        <span class="small err-inline" title={c.last_error}>{c.last_error}</span>
                      {/if}
                    {:else}
                      <span class="small muted">Never run</span>
                    {/if}
                  </div>

                  <div class="actions">
                    <button
                      type="button"
                      class="btn small-btn"
                      disabled={!!runningCron[c.id]}
                      onclick={() => runCronNow(c)}
                    >
                      <Icon name="play" size={13} />
                      <span>{runningCron[c.id] ? 'Starting…' : 'Run now'}</span>
                    </button>
                    <button type="button" class="btn small-btn" onclick={() => toggleHistory(c)}>
                      <Icon name={openHistory[c.id] ? 'chevron-down' : 'chevron-right'} size={14} />
                      <span>History</span>
                    </button>
                    <button type="button" class="btn icon" title="Edit cron" onclick={() => openEditCron(c)}>
                      <Icon name="pencil" size={14} />
                    </button>
                    <button type="button" class="btn icon danger" title="Delete cron" onclick={() => removeCron(c)}>
                      <Icon name="trash-2" size={14} />
                    </button>
                  </div>
                </div>

                {#if openHistory[c.id]}
                  <div class="history">
                    {#if loadingRuns[c.id] && !runsByCron[c.id]?.length}
                      <p class="small muted">Loading history…</p>
                    {:else if !runsByCron[c.id]?.length}
                      <p class="small muted">No runs recorded yet.</p>
                    {:else}
                      <ul class="run-list">
                        {#each runsByCron[c.id] as run (run.id)}
                          <li class="run-item">
                            <div class="run-row">
                              <span class="status-dot" class:ok={runIsOk(run.status)} class:bad={runIsBad(run.status)}></span>
                              <span class="run-status">{runStatusText(run.status)}</span>
                              <span class="small muted" title={formatTime(run.started_at)}>{since(run.started_at)}</span>
                              {#if run.duration_ms}
                                <span class="small muted mono">{run.duration_ms}ms</span>
                              {/if}
                              {#if run.error}
                                <span class="small err-inline" title={run.error}>{run.error}</span>
                              {/if}
                              <span class="grow"></span>
                              {#if run.output_tail}
                                <button
                                  type="button"
                                  class="link-btn mono small"
                                  onclick={() => (openRunLog[run.id] = !openRunLog[run.id])}
                                >
                                  {openRunLog[run.id] ? 'Hide log' : 'Log'}
                                </button>
                              {/if}
                              {#if run.session_id}
                                <button type="button" class="link-btn mono small" onclick={() => openSession(run.session_id!)}>
                                  Open session
                                </button>
                              {/if}
                            </div>
                            {#if openRunLog[run.id] && run.output_tail}
                              <pre class="run-log">{run.output_tail}</pre>
                            {/if}
                          </li>
                        {/each}
                      </ul>
                    {/if}
                  </div>
                {/if}
              </article>
            {/each}
          </div>
        {/if}
    {/if}
  </div>
</div>

<!-- Create / Edit Cron Modal -->
{#if cronModal}
  <div class="scrim" role="presentation" onclick={() => (cronModal = null)}></div>
  <div class="sheet surface" role="dialog" aria-label={cronModal.id ? 'Edit cron' : 'New cron'}>
    <header class="sheet-head">
      <h3 class="title">{cronModal.id ? 'Edit cron' : 'New cron'}</h3>
      <button type="button" class="btn icon" title="Close" onclick={() => (cronModal = null)}>
        <Icon name="x" />
      </button>
    </header>

    <div class="sheet-body scroll">
      <label class="form-row">
        <span class="label">Name</span>
        <input class="field" placeholder="Nightly test sweep" bind:value={cronModal.name} />
      </label>

      <label class="form-row">
        <span class="label">Project</span>
        <select class="field" bind:value={cronModal.project}>
          {#each projects.filter((p) => !p.archived || p.id === cronModal?.project) as p (p.id)}
            <option value={p.id}>{p.name}</option>
          {/each}
        </select>
      </label>

      <div class="form-row">
        <span class="label">Schedule</span>
        <div class="presets">
          {#each SCHEDULE_PRESETS as preset (preset.expr)}
            <button
              type="button"
              class="preset"
              class:sel={cronModal.schedule.trim() === preset.expr}
              onclick={() => {
                if (cronModal) cronModal.schedule = preset.expr
              }}
            >
              <span>{preset.label}</span>
              <span class="mono muted">{preset.expr}</span>
            </button>
          {/each}
        </div>
        <input class="field mono" placeholder="0 3 * * * or @daily" bind:value={cronModal.schedule} />
        <span class="small muted">5-field cron (minute hour day-of-month month weekday) or @hourly, @daily, @weekly.</span>
      </div>

      <div class="form-row">
        <span class="label">Execution</span>
        <div class="seg mode-seg exec-seg">
          <button
            type="button"
            class:sel={cronModal.runMode === 'wake_gate'}
            onclick={() => {
              if (cronModal) cronModal.runMode = 'wake_gate'
            }}
          >
            Wake-gate
          </button>
          <button
            type="button"
            class:sel={cronModal.runMode === 'script'}
            onclick={() => {
              if (cronModal) cronModal.runMode = 'script'
            }}
          >
            Script (0 tok)
          </button>
          <button
            type="button"
            class:sel={cronModal.runMode === 'agent'}
            onclick={() => {
              if (cronModal) cronModal.runMode = 'agent'
            }}
          >
            AI direct
          </button>
        </div>
      </div>

      {#if cronModal.runMode !== 'agent'}
        <label class="form-row">
          <span class="label">Script command</span>
          <input class="field mono" placeholder="Leave blank to run .tofu/checks/" bind:value={cronModal.scriptCmd} />
        </label>
      {/if}

      {#if cronModal.runMode === 'wake_gate'}
        <label class="form-row">
          <span class="label">Wake AI when</span>
          <select class="field" bind:value={cronModal.wakeOn}>
            <option value="nonzero">Script or check fails (exit non-zero)</option>
            <option value="output">Script prints any output</option>
            <option value="always">Always (pass pre-digested output to AI)</option>
          </select>
        </label>
      {/if}

      {#if cronModal.runMode === 'script'}
        <label class="check-row">
          <input type="checkbox" bind:checked={cronModal.notifyAlways} />
          <span>Notify even when script passes</span>
        </label>
      {/if}

      {#if cronModal.runMode !== 'script'}
      <div class="form-row">
        <span class="label">Agent or blueprint</span>
        <div class="seg mode-seg">
          <button
            type="button"
            class:sel={cronModal.mode === 'solo'}
            onclick={() => {
              if (cronModal) cronModal.mode = 'solo'
            }}
          >
            <Icon name="bot" size={14} />
            <span>Solo</span>
          </button>
          <button
            type="button"
            class:sel={cronModal.mode === 'blueprint'}
            onclick={() => {
              if (cronModal) {
                cronModal.mode = 'blueprint'
                if (!cronModal.blueprintId && blueprints.length) cronModal.blueprintId = blueprints[0].id
              }
            }}
          >
            <Icon name="network" size={14} />
            <span>Blueprint</span>
          </button>
        </div>

        {#if cronModal.mode === 'solo'}
          <select class="field" aria-label="Agent" bind:value={cronModal.kind}>
            {#each availableAgents as k (k)}
              <option value={k}>{kindLabel[k] ?? k}</option>
            {/each}
          </select>
          {#if cronModal.kind === 'claude' || cronModal.kind === 'agy' || cronModal.kind === 'codex' || cronModal.kind === 'opencode'}
            <select class="field" aria-label="Permissions" bind:value={cronModal.agentMode}>
              <option value="">Default permissions</option>
              <option value="bypass">Turbo (Full Auto)</option>
              {#if cronModal.kind !== 'opencode'}<option value="auto">Auto</option>{/if}
              {#if cronModal.kind === 'codex'}<option value="plan">Plans only</option>{/if}
              {#if cronModal.kind !== 'codex' && cronModal.kind !== 'opencode'}<option value="accept-edits">Accept edits</option>{/if}
            </select>
          {/if}
        {:else if blueprints.length || cronModal.existingTeam}
          <select class="field" aria-label="Blueprint" bind:value={cronModal.blueprintId}>
            {#if cronModal.existingTeam && !blueprints.some((b) => b.name === cronModal?.existingTeam?.blueprint)}
              <option value="__existing__">Current team ({cronModal.existingTeam.members.length} roles)</option>
            {/if}
            {#each blueprints as bp (bp.id)}
              <option value={bp.id}>{bp.name} ({bp.team.members.length} roles)</option>
            {/each}
          </select>
        {:else}
          <p class="small muted">No saved blueprints on this device yet. Create one in New Session → Orchestra.</p>
        {/if}
      </div>

      <label class="form-row">
        <span class="label">Prompt</span>
        <textarea class="field area" rows="4" placeholder={cronModal.runMode === 'wake_gate' ? 'What should the agent do with the pre-digested script output?' : 'What should this run do?'} bind:value={cronModal.prompt}></textarea>
      </label>

      {#if cronModal.mode === 'solo'}
        <label class="check-row">
          <input type="checkbox" bind:checked={cronModal.worktree} />
          <span>Work in a fresh worktree</span>
        </label>
      {/if}

      <label class="form-row">
        <span class="label">Stop budget (%)</span>
        <input class="field" type="number" min="0" max="1000" step="1" placeholder="Optional (uses default)" bind:value={cronModal.stopPct} />
      </label>
      {/if}

      <Switch
        label="Enabled"
        on={cronModal.enabled}
        onchange={(on) => {
          if (cronModal) cronModal.enabled = on
        }}
      >
        Runs automatically on schedule while this machine is powered on.
      </Switch>

      {#if cronErr}<p class="error">{cronErr}</p>{/if}
    </div>

    <footer class="sheet-foot">
      <span class="grow"></span>
      <button type="button" class="btn" onclick={() => (cronModal = null)}>Cancel</button>
      <button type="button" class="btn primary" disabled={cronBusy} onclick={saveCronForm}>
        {cronBusy ? 'Saving…' : cronModal.id ? 'Save changes' : 'Create cron'}
      </button>
    </footer>
  </div>
{/if}

<style>
  .auto {
    height: 100%;
  }
  .top {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    min-height: 52px;
    padding: 6px 16px;
    border-bottom: 1px solid var(--line);
    flex-wrap: wrap;
  }
  .top-left,
  .top-right {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  h2 {
    margin: 0;
    font-size: 17px;
  }
  .dev-select {
    height: 30px;
    padding: 0 10px;
    border: 1px solid var(--line);
    border-radius: 6px;
    background: var(--bg-raise);
    color: var(--fg);
    font-size: 12.5px;
    font-weight: 600;
  }
  .content {
    max-width: 860px;
    padding: 14px 24px 48px;
  }
  .info {
    display: flex;
    align-items: flex-start;
    gap: 8px;
    margin: 0 0 16px;
    padding: 10px 12px;
    border-radius: 12px;
    background: var(--bg-side);
    font-size: 13px;
    line-height: 1.45;
  }
  .info :global(svg) {
    margin-top: 2px;
  }
  .none {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 10px;
    padding: 48px 0;
    text-align: center;
  }
  .cards {
    display: flex;
    flex-direction: column;
    gap: 0;
  }
  .card {
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding: 14px 10px;
    border: 0;
    border-bottom: 1px solid var(--line);
    border-radius: 0;
    background: transparent;
    transition: background 0.12s, opacity 0.12s;
  }
  .card:first-child {
    border-top: 1px solid var(--line);
  }
  .card:hover {
    background: var(--bg-side);
  }
  .card.disabled {
    opacity: 0.72;
  }
  .card-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
  }
  .card-title-row {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 7px;
    min-width: 0;
  }
  .card-name {
    font-size: 15px;
    font-weight: 750;
  }
  .card-switch :global(.line) {
    padding: 0;
    gap: 8px;
    align-items: center;
    font-size: 12px;
    color: var(--muted);
  }
  .badge {
    font-size: 11.5px;
    padding: 1px 7px;
    border-radius: 4px;
    border: 1px solid var(--line);
    background: var(--bg-side);
    color: var(--fg);
  }
  .pill {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    font-size: 11px;
    font-weight: 650;
    padding: 1px 7px;
    border-radius: 4px;
    border: 1px solid var(--line);
    background: var(--bg-raise);
    color: var(--fg-soft);
  }
  .meta {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px;
    font-size: 13px;
    color: var(--fg-soft);
  }
  .meta-item {
    display: inline-flex;
    align-items: center;
    gap: 5px;
  }
  .dot {
    color: var(--muted);
  }
  .prompt-preview {
    margin: 0;
    padding: 6px 10px;
    border: 1px solid var(--line);
    border-bottom: 2px solid var(--line-strong, var(--line));
    border-radius: 4px;
    background: var(--bg-raise);
    color: var(--fg-soft);
    font-size: 13px;
    line-height: 1.45;
    display: -webkit-box;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
    white-space: pre-wrap;
  }
  .card-foot {
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: 8px;
    padding-top: 2px;
  }
  .last-run {
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
    flex: 1;
  }
  .status-dot {
    width: 7px;
    height: 7px;
    border-radius: 1.5px;
    background: var(--muted);
    flex: none;
  }
  .status-dot.ok {
    background: var(--green);
  }
  .status-dot.bad {
    background: var(--red);
  }
  .link-btn {
    border: 0;
    padding: 0;
    background: none;
    color: var(--blue);
    font-size: 12.5px;
    font-weight: 650;
    text-decoration: underline;
    text-underline-offset: 2px;
  }
  .link-btn:hover {
    color: var(--fg);
  }
  .err-inline {
    color: var(--red);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .actions {
    display: flex;
    align-items: center;
    gap: 4px;
  }
  .small-btn {
    height: 29px;
    padding: 0 11px;
    font-size: 12.5px;
  }
  .history {
    padding-top: 8px;
    border-top: 1px dashed var(--line);
  }
  .run-list {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .run-row {
    display: flex;
    align-items: center;
    gap: 8px;
    font-size: 12.5px;
  }
  .run-status {
    font-weight: 650;
    text-transform: capitalize;
  }
  .small {
    font-size: 12px;
  }
  .grow {
    flex: 1;
  }
  .error {
    margin: 0 0 8px;
    color: var(--red);
    font-size: 13px;
  }

  /* Modal sheet (matches ExtDialog / NewSession) */
  .scrim {
    position: fixed;
    inset: 0;
    background: #2623222e;
    backdrop-filter: blur(1.5px);
    z-index: var(--z-sheet, 120);
  }
  .sheet {
    position: fixed;
    z-index: calc(var(--z-sheet, 120) + 1);
    top: 8vh;
    left: 50%;
    transform: translateX(-50%);
    width: min(540px, calc(100vw - 24px));
    max-height: 86vh;
    display: flex;
    flex-direction: column;
  }
  .sheet-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 14px 12px 6px 20px;
  }
  .sheet-head h3 {
    margin: 0;
    font-size: 16px;
  }
  .sheet-body {
    display: flex;
    flex-direction: column;
    gap: 12px;
    padding: 8px 20px 8px;
    overflow-y: auto;
  }
  .sheet-foot {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 12px 20px 18px;
  }
  .sheet-foot .btn {
    height: 36px;
  }
  .form-row {
    display: flex;
    flex-direction: column;
    gap: 5px;
  }
  .area {
    height: auto;
    min-height: 92px;
    padding: 10px 12px;
    resize: vertical;
    line-height: 1.45;
  }
  .presets {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    margin-bottom: 2px;
  }
  .preset {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    padding: 4px 10px;
    border: 1px solid var(--line);
    border-radius: 5px;
    background: var(--bg-side);
    font-size: 12px;
    font-weight: 600;
    transition: border-color 0.12s, background 0.12s;
  }
  .preset:hover {
    background: var(--bg-hover);
  }
  .preset.sel {
    border-color: var(--ink);
    background: var(--bg-raise);
  }
  .preset .mono {
    font-size: 11px;
  }
  .mode-seg {
    align-self: flex-start;
    margin-bottom: 4px;
    flex-wrap: wrap;
    max-width: 100%;
  }
  .mode-seg button {
    font-size: 13px;
    font-weight: 650;
  }
  .check-row {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    font-size: 13.5px;
    font-weight: 600;
    cursor: pointer;
    user-select: none;
  }
  .check-row input {
    width: 16px;
    height: 16px;
    accent-color: var(--ink);
    cursor: pointer;
  }
  .quick-presets {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
    justify-content: center;
    margin-top: 6px;
  }
  .run-item {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .run-log {
    margin: 2px 0 6px;
    padding: 8px 10px;
    border-radius: var(--radius);
    background: var(--bg-side);
    font-family: var(--font-mono);
    font-size: 11.5px;
    line-height: 1.4;
    white-space: pre-wrap;
    word-break: break-word;
    max-height: 200px;
    overflow: auto;
  }

  @media (max-width: 760px) {
    .content {
      padding: 12px 14px 40px;
    }
    .top {
      padding: 8px 12px;
    }
    .top-right {
      width: 100%;
      justify-content: space-between;
    }
    .sheet {
      top: auto;
      bottom: 0;
      width: 100vw;
      max-height: 94dvh;
      border-radius: var(--r-lg) var(--r-lg) 0 0;
      border-bottom: 0;
      padding-bottom: env(safe-area-inset-bottom);
    }
  }
</style>
