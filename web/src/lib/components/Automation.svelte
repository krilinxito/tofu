<script lang="ts">
  import { untrack } from 'svelte'
  import { app, type Dev } from '../state.svelte'
  import { dialog } from '../dialog.svelte'
  import { kindLabel, since } from '../sessions'
  import { brief, withBriefs } from '../team'
  import type { Blueprint, Cron, CronRun, Project, Recipe, Team } from '../types'
  import Cat from './Cat.svelte'
  import Icon from './Icon.svelte'
  import Loading from './Loading.svelte'
  import Switch from './Switch.svelte'

  // Automation: scheduled Crons and reusable Recipes per device (ADR 0027).
  type Tab = 'crons' | 'recipes'

  const SCHEDULE_PRESETS = [
    { label: 'Hourly', expr: '@hourly' },
    { label: 'Daily', expr: '@daily' },
    { label: 'Daily 03:00', expr: '0 3 * * *' },
    { label: 'Weekdays 09:00', expr: '0 9 * * 1-5' },
    { label: 'Weekly', expr: '@weekly' },
  ] as const

  const DEFAULT_AGENTS = ['claude', 'agy', 'opencode', 'codex']

  let tab = $state<Tab>('crons')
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
  let recipes = $state<Recipe[]>([])
  let blueprints = $state<Blueprint[]>([])
  let projects = $state<Project[]>([])
  let loading = $state(false)
  let error = $state('')

  // Per-cron transient state.
  let toggling = $state<Record<string, boolean>>({})
  let runningCron = $state<Record<string, boolean>>({})
  let openHistory = $state<Record<string, boolean>>({})
  let runsByCron = $state<Record<string, CronRun[]>>({})
  let loadingRuns = $state<Record<string, boolean>>({})

  async function loadAll(target: Dev | undefined = dev) {
    if (!target || target.online === false) {
      crons = []
      recipes = []
      blueprints = []
      projects = []
      loading = false
      error = ''
      return
    }
    loading = true
    error = ''
    try {
      const [cs, rs, bps, ps] = await Promise.all([
        target.api.crons(),
        target.api.recipes(),
        target.api.blueprints().catch(() => [] as Blueprint[]),
        app.loadProjects(target, true).catch(() => [] as Project[]),
      ])
      if (dev !== target) return
      crons = cs
      recipes = rs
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
      recipes = []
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

  function modeSummary(item: { kind?: string; team?: Team }): string {
    if (item.team) {
      const n = item.team.members?.length ?? 0
      const bp = item.team.blueprint ? ` · ${item.team.blueprint}` : ''
      return `Team · ${n} role${n === 1 ? '' : 's'}${bp}`
    }
    return `Solo · ${agentShort(item.kind)}`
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

  function slugify(name: string): string {
    const s = name
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, '-')
      .replace(/^-+|-+$/g, '')
      .slice(0, 32)
    return s || 'recipe'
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
      if (run.status === 'error') {
        app.notify(run.error || `Cron "${c.name}" failed`, 'grumpy')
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
    if (!dev) return
    loadingRuns[id] = true
    try {
      runsByCron[id] = await dev.api.cronRuns(id)
    } catch (e) {
      app.notify(e instanceof Error ? e.message : String(e), 'grumpy')
    } finally {
      loadingRuns[id] = false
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
    mode: 'solo' | 'blueprint'
    kind: string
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
      mode: prefill?.mode ?? 'solo',
      kind: defaultAgentKind(prefill?.kind),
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
      mode: c.team ? 'blueprint' : 'solo',
      kind: defaultAgentKind(c.kind),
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
    const { team, error: teamErr } = resolveTeam(f.mode, f.blueprintId, f.existingTeam)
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
        kind: team ? undefined : f.kind,
        team,
        prompt: f.prompt.trim() || undefined,
        worktree: team ? false : f.worktree || undefined,
        stop_pct,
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

  // --- Recipe actions & modals ---

  interface RecipeForm {
    id: string
    name: string
    description: string
    mode: 'solo' | 'blueprint'
    kind: string
    blueprintId: string
    existingTeam: Team | null
    prompt: string
    worktree: boolean
    stopPct: string
  }

  let recipeModal = $state<RecipeForm | null>(null)
  let recipeBusy = $state(false)
  let recipeErr = $state('')

  function openNewRecipe() {
    recipeErr = ''
    recipeModal = {
      id: '',
      name: '',
      description: '',
      mode: 'solo',
      kind: defaultAgentKind(),
      blueprintId: blueprints[0]?.id ?? '',
      existingTeam: null,
      prompt: '',
      worktree: false,
      stopPct: '',
    }
  }

  function openEditRecipe(r: Recipe) {
    recipeErr = ''
    const matched = matchBlueprint(r.team)
    recipeModal = {
      id: r.id,
      name: r.name,
      description: r.description ?? '',
      mode: r.team ? 'blueprint' : 'solo',
      kind: defaultAgentKind(r.kind),
      blueprintId: matched.blueprintId,
      existingTeam: matched.existingTeam,
      prompt: r.prompt ?? '',
      worktree: !!r.worktree,
      stopPct: r.stop_pct != null ? String(r.stop_pct) : '',
    }
  }

  async function saveRecipeForm() {
    if (!dev || !recipeModal || recipeBusy) return
    const f = recipeModal
    if (!f.name.trim()) {
      recipeErr = 'Name is required.'
      return
    }
    const { team, error: teamErr } = resolveTeam(f.mode, f.blueprintId, f.existingTeam)
    if (teamErr) {
      recipeErr = teamErr
      return
    }
    const { value: stop_pct, error: pctErr } = parseStopPct(f.stopPct)
    if (pctErr) {
      recipeErr = pctErr
      return
    }
    recipeBusy = true
    recipeErr = ''
    try {
      const payload: Omit<Recipe, 'id'> = {
        name: f.name.trim(),
        description: f.description.trim() || undefined,
        kind: team ? undefined : f.kind,
        team,
        prompt: f.prompt.trim() || undefined,
        worktree: team ? false : f.worktree || undefined,
        stop_pct,
      }
      const saved = await dev.api.saveRecipe(payload, f.id || undefined)
      recipes = f.id ? recipes.map((x) => (x.id === saved.id ? saved : x)) : [saved, ...recipes]
      app.notify(f.id ? `Updated "${saved.name}"` : `Saved "${saved.name}"`, 'happy')
      recipeModal = null
    } catch (e) {
      recipeErr = e instanceof Error ? e.message : String(e)
    } finally {
      recipeBusy = false
    }
  }

  async function removeRecipe(r: Recipe) {
    if (!dev) return
    const ok = await dialog.confirm({
      title: `Delete "${r.name}"?`,
      body: 'This removes the saved recipe. Existing crons and sessions are not affected.',
      ok: 'Delete',
      danger: true,
      mood: 'grumpy',
    })
    if (!ok) return
    try {
      await dev.api.deleteRecipe(r.id)
      recipes = recipes.filter((x) => x.id !== r.id)
      app.notify(`Deleted "${r.name}"`, 'sleepy')
    } catch (e) {
      app.notify(e instanceof Error ? e.message : String(e), 'grumpy')
    }
  }

  function scheduleFromRecipe(r: Recipe) {
    const matched = matchBlueprint(r.team)
    tab = 'crons'
    openNewCron({
      name: r.name,
      mode: r.team ? 'blueprint' : 'solo',
      kind: defaultAgentKind(r.kind),
      blueprintId: matched.blueprintId,
      existingTeam: matched.existingTeam,
      prompt: r.prompt ?? '',
      worktree: !!r.worktree,
      stopPct: r.stop_pct != null ? String(r.stop_pct) : '',
      enabled: true,
    })
  }

  // Run-recipe project picker modal.
  let runRecipeTarget = $state<Recipe | null>(null)
  let runProjectId = $state('')
  let runRecipeBusy = $state(false)
  let runRecipeErr = $state('')

  function openRunRecipe(r: Recipe) {
    runRecipeErr = ''
    runProjectId = defaultProjectID()
    runRecipeTarget = r
  }

  async function startRecipe() {
    if (!dev || !runRecipeTarget || !runProjectId || runRecipeBusy) return
    const r = runRecipeTarget
    runRecipeBusy = true
    runRecipeErr = ''
    try {
      let sessionId = ''
      if (r.team) {
        const team = withBriefs(r.team)
        const { session } = await dev.api.createSession({
          project: runProjectId,
          title: r.name,
          team,
          task: brief(r.prompt ?? '', team),
        })
        sessionId = session.id
        if (r.stop_pct != null && session.agents.length > 0) {
          await dev.api.changeAgent(session.id, session.agents[0].id, { stop_pct: r.stop_pct }).catch(() => {})
        }
      } else if (r.worktree || r.stop_pct != null) {
        const { session } = await dev.api.createSession({
          project: runProjectId,
          title: r.name,
        })
        sessionId = session.id
        try {
          await dev.api.addAgent(session.id, {
            kind: r.kind || defaultAgentKind(),
            model: r.model || undefined,
            effort: r.effort || undefined,
            mode: r.mode || undefined,
            task: r.prompt?.trim() || undefined,
            worktree: r.worktree ? slugify(r.name) : undefined,
            stop_pct: r.stop_pct,
          })
        } catch (err) {
          await dev.api.endSession(session.id).catch(() => {})
          await dev.api.deleteSession(session.id).catch(() => {})
          throw err
        }
      } else {
        const { session } = await dev.api.createSession({
          project: runProjectId,
          title: r.name,
          agent: r.kind || defaultAgentKind(),
          model: r.model || undefined,
          effort: r.effort || undefined,
          mode: r.mode || undefined,
          task: r.prompt?.trim() || undefined,
        })
        sessionId = session.id
      }
      await app.refreshDev(dev)
      runRecipeTarget = null
      app.notify(`Started "${r.name}"`, 'happy')
      app.route = { name: 'session', device: dev.url, id: sessionId }
    } catch (e) {
      runRecipeErr = e instanceof Error ? e.message : String(e)
    } finally {
      runRecipeBusy = false
    }
  }

  function openNew() {
    if (tab === 'crons') openNewCron()
    else openNewRecipe()
  }

  function onKey(e: KeyboardEvent) {
    if (e.key !== 'Escape') return
    if (runRecipeTarget) runRecipeTarget = null
    else if (cronModal) cronModal = null
    else if (recipeModal) recipeModal = null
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
      <h2 class="title">Automation</h2>
      {#if app.devices.length > 1}
        <select class="dev-select" aria-label="Device" bind:value={deviceURL}>
          {#each app.devices as d (d.url)}
            <option value={d.url}>{d.name || d.url}{d.online === false ? ' (offline)' : ''}</option>
          {/each}
        </select>
      {/if}
    </div>

    <div class="top-right">
      <div class="seg tabs" role="tablist" aria-label="Automation sections">
        <button type="button" role="tab" aria-selected={tab === 'crons'} class:sel={tab === 'crons'} onclick={() => (tab = 'crons')}>
          <Icon name="clock" size={14} />
          <span>Crons</span>
          {#if crons.length}<span class="count">{crons.length}</span>{/if}
        </button>
        <button type="button" role="tab" aria-selected={tab === 'recipes'} class:sel={tab === 'recipes'} onclick={() => (tab = 'recipes')}>
          <Icon name="workflow" size={14} />
          <span>Recipes</span>
          {#if recipes.length}<span class="count">{recipes.length}</span>{/if}
        </button>
      </div>

      <button class="btn icon" title="Refresh" disabled={!dev || dev.online === false || loading} onclick={() => loadAll()}>
        <Icon name="refresh-cw" size={15} />
      </button>
      <button class="btn primary" disabled={!dev || dev.online === false} onclick={openNew}>
        <Icon name="plus" size={15} />
        <span>New</span>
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

      {#if tab === 'crons'}
        <p class="info muted">
          <Icon name="clock" size={15} />
          <span>Crons run only while this machine is powered on. Each run starts one session; Tofu never auto-retries.</span>
        </p>

        {#if loading && !crons.length}
          <Loading />
        {:else if !crons.length}
          <div class="none">
            <Cat mood="sleepy" size={64} />
            <span class="muted">No scheduled crons yet</span>
            <button class="btn outline" onclick={() => openNewCron()}>
              <Icon name="plus" size={15} />
              <span>Create a cron</span>
            </button>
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
                    <Icon name={c.team ? 'network' : 'bot'} size={13} />
                    <span>{modeSummary(c)}</span>
                  </span>
                </div>

                {#if c.prompt}
                  <p class="prompt-preview">{c.prompt}</p>
                {/if}

                <div class="card-foot">
                  <div class="last-run">
                    {#if c.last_run_at}
                      <span class="status-dot" class:ok={c.last_status === 'started'} class:bad={c.last_status === 'error'}></span>
                      {#if c.last_session_id}
                        <button
                          type="button"
                          class="link-btn"
                          title="Open last session ({formatTime(c.last_run_at)})"
                          onclick={() => openSession(c.last_session_id!)}
                        >
                          <span>{c.last_status === 'error' ? 'Failed' : 'Ran'} {since(c.last_run_at)}</span>
                        </button>
                      {:else}
                        <span class="small muted" title={c.last_error || formatTime(c.last_run_at)}>
                          {c.last_status === 'error' ? 'Failed' : 'Ran'} {since(c.last_run_at)}
                        </span>
                      {/if}
                      {#if c.last_error}
                        <span class="small err-inline" title={c.last_error}>— {c.last_error}</span>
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
                          <li class="run-row">
                            <span class="status-dot" class:ok={run.status === 'started'} class:bad={run.status === 'error'}></span>
                            <span class="run-status">{run.status}</span>
                            <span class="small muted" title={formatTime(run.started_at)}>{since(run.started_at)} · {formatTime(run.started_at)}</span>
                            {#if run.error}
                              <span class="small err-inline" title={run.error}>{run.error}</span>
                            {/if}
                            <span class="grow"></span>
                            {#if run.session_id}
                              <button type="button" class="link-btn mono small" onclick={() => openSession(run.session_id!)}>
                                Open session
                              </button>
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
      {:else}
        {#if loading && !recipes.length}
          <Loading />
        {:else if !recipes.length}
          <div class="none">
            <Cat mood="sleepy" size={64} />
            <span class="muted">No saved recipes yet</span>
            <button class="btn outline" onclick={openNewRecipe}>
              <Icon name="plus" size={15} />
              <span>Create a recipe</span>
            </button>
          </div>
        {:else}
          <div class="cards">
            {#each recipes as r (r.id)}
              <article class="card">
                <div class="card-head">
                  <div class="card-title-row">
                    <span class="card-name">{r.name}</span>
                    {#if r.worktree}
                      <span class="pill">
                        <Icon name="git-branch" size={11} />
                        <span>worktree</span>
                      </span>
                    {/if}
                    {#if r.stop_pct != null && r.stop_pct > 0}
                      <span class="pill mono">stop ≤ {r.stop_pct}%</span>
                    {/if}
                  </div>
                </div>

                {#if r.description}
                  <p class="recipe-desc">{r.description}</p>
                {/if}

                <div class="meta">
                  <span class="meta-item">
                    <Icon name={r.team ? 'network' : 'bot'} size={13} />
                    <span>{modeSummary(r)}</span>
                  </span>
                </div>

                {#if r.prompt}
                  <p class="prompt-preview">{r.prompt}</p>
                {/if}

                <div class="card-foot">
                  <div class="actions">
                    <button type="button" class="btn primary small-btn" onclick={() => openRunRecipe(r)}>
                      <Icon name="play" size={13} />
                      <span>Run now</span>
                    </button>
                    <button type="button" class="btn small-btn" onclick={() => scheduleFromRecipe(r)}>
                      <Icon name="clock" size={13} />
                      <span>Schedule as Cron</span>
                    </button>
                  </div>

                  <div class="actions">
                    <button type="button" class="btn icon" title="Edit recipe" onclick={() => openEditRecipe(r)}>
                      <Icon name="pencil" size={14} />
                    </button>
                    <button type="button" class="btn icon danger" title="Delete recipe" onclick={() => removeRecipe(r)}>
                      <Icon name="trash-2" size={14} />
                    </button>
                  </div>
                </div>
              </article>
            {/each}
          </div>
        {/if}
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
        <span class="label">Mode</span>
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
        <textarea class="field area" rows="4" placeholder="What should this run do?" bind:value={cronModal.prompt}></textarea>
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

<!-- Create / Edit Recipe Modal -->
{#if recipeModal}
  <div class="scrim" role="presentation" onclick={() => (recipeModal = null)}></div>
  <div class="sheet surface" role="dialog" aria-label={recipeModal.id ? 'Edit recipe' : 'New recipe'}>
    <header class="sheet-head">
      <h3 class="title">{recipeModal.id ? 'Edit recipe' : 'New recipe'}</h3>
      <button type="button" class="btn icon" title="Close" onclick={() => (recipeModal = null)}>
        <Icon name="x" />
      </button>
    </header>

    <div class="sheet-body scroll">
      <label class="form-row">
        <span class="label">Name</span>
        <input class="field" placeholder="PR security review" bind:value={recipeModal.name} />
      </label>

      <label class="form-row">
        <span class="label">Description</span>
        <input class="field" placeholder="Short summary (optional)" bind:value={recipeModal.description} />
      </label>

      <div class="form-row">
        <span class="label">Mode</span>
        <div class="seg mode-seg">
          <button
            type="button"
            class:sel={recipeModal.mode === 'solo'}
            onclick={() => {
              if (recipeModal) recipeModal.mode = 'solo'
            }}
          >
            <Icon name="bot" size={14} />
            <span>Solo</span>
          </button>
          <button
            type="button"
            class:sel={recipeModal.mode === 'blueprint'}
            onclick={() => {
              if (recipeModal) {
                recipeModal.mode = 'blueprint'
                if (!recipeModal.blueprintId && blueprints.length) recipeModal.blueprintId = blueprints[0].id
              }
            }}
          >
            <Icon name="network" size={14} />
            <span>Blueprint</span>
          </button>
        </div>

        {#if recipeModal.mode === 'solo'}
          <select class="field" aria-label="Agent" bind:value={recipeModal.kind}>
            {#each availableAgents as k (k)}
              <option value={k}>{kindLabel[k] ?? k}</option>
            {/each}
          </select>
        {:else if blueprints.length || recipeModal.existingTeam}
          <select class="field" aria-label="Blueprint" bind:value={recipeModal.blueprintId}>
            {#if recipeModal.existingTeam && !blueprints.some((b) => b.name === recipeModal?.existingTeam?.blueprint)}
              <option value="__existing__">Current team ({recipeModal.existingTeam.members.length} roles)</option>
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
        <textarea class="field area" rows="4" placeholder="Instructions sent when starting this recipe…" bind:value={recipeModal.prompt}></textarea>
      </label>

      {#if recipeModal.mode === 'solo'}
        <label class="check-row">
          <input type="checkbox" bind:checked={recipeModal.worktree} />
          <span>Work in a fresh worktree</span>
        </label>
      {/if}

      <label class="form-row">
        <span class="label">Stop budget (%)</span>
        <input class="field" type="number" min="0" max="1000" step="1" placeholder="Optional (uses default)" bind:value={recipeModal.stopPct} />
      </label>

      {#if recipeErr}<p class="error">{recipeErr}</p>{/if}
    </div>

    <footer class="sheet-foot">
      <span class="grow"></span>
      <button type="button" class="btn" onclick={() => (recipeModal = null)}>Cancel</button>
      <button type="button" class="btn primary" disabled={recipeBusy} onclick={saveRecipeForm}>
        {recipeBusy ? 'Saving…' : recipeModal.id ? 'Save changes' : 'Save recipe'}
      </button>
    </footer>
  </div>
{/if}

<!-- Run Recipe Project Picker Modal -->
{#if runRecipeTarget}
  <div class="scrim" role="presentation" onclick={() => (runRecipeTarget = null)}></div>
  <div class="sheet surface compact-sheet" role="dialog" aria-label="Run recipe">
    <header class="sheet-head">
      <h3 class="title">Run "{runRecipeTarget.name}"</h3>
      <button type="button" class="btn icon" title="Close" onclick={() => (runRecipeTarget = null)}>
        <Icon name="x" />
      </button>
    </header>

    <div class="sheet-body">
      <p class="small muted">{modeSummary(runRecipeTarget)}</p>
      <label class="form-row">
        <span class="label">Project</span>
        {#if activeProjects.length || projects.length}
          <select class="field" bind:value={runProjectId}>
            {#each activeProjects.length ? activeProjects : projects as p (p.id)}
              <option value={p.id}>{p.name}</option>
            {/each}
          </select>
        {:else}
          <p class="small muted">No projects registered on this device yet.</p>
        {/if}
      </label>
      {#if runRecipeErr}<p class="error">{runRecipeErr}</p>{/if}
    </div>

    <footer class="sheet-foot">
      <span class="grow"></span>
      <button type="button" class="btn" onclick={() => (runRecipeTarget = null)}>Cancel</button>
      <button type="button" class="btn primary" disabled={runRecipeBusy || !runProjectId} onclick={startRecipe}>
        <Icon name="play" size={14} />
        <span>{runRecipeBusy ? 'Starting…' : 'Start session'}</span>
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
    border-radius: 999px;
    background: var(--bg-raise);
    color: var(--fg);
    font-size: 12.5px;
    font-weight: 600;
  }
  .tabs {
    margin-bottom: 0;
  }
  .tabs button {
    font-size: 13px;
    font-weight: 650;
    padding: 4px 10px;
  }
  .count {
    font-size: 11px;
    color: var(--muted);
    font-variant-numeric: tabular-nums;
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
    gap: 12px;
  }
  .card {
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding: 14px 16px;
    border: 1px solid var(--line);
    border-radius: 14px;
    background: var(--bg-raise);
    transition: border-color 0.12s, opacity 0.12s;
  }
  .card:hover {
    border-color: var(--muted);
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
    padding: 1px 8px;
    border-radius: 999px;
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
    border-radius: 999px;
    border: 1px solid var(--line);
    background: var(--bg-hover);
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
  .recipe-desc {
    margin: 0;
    font-size: 13.5px;
    color: var(--fg-soft);
    line-height: 1.4;
  }
  .prompt-preview {
    margin: 0;
    padding: 8px 10px;
    border-radius: 10px;
    background: var(--bg-side);
    color: var(--fg-soft);
    font-size: 12.5px;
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
    padding-top: 4px;
    border-top: 1px solid var(--line);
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
    border-radius: 50%;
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
    z-index: 30;
  }
  .sheet {
    position: fixed;
    z-index: 31;
    top: 8vh;
    left: 50%;
    transform: translateX(-50%);
    width: min(540px, calc(100vw - 24px));
    max-height: 86vh;
    display: flex;
    flex-direction: column;
  }
  .compact-sheet {
    width: min(440px, calc(100vw - 24px));
    top: 18vh;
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
    border-radius: 999px;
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
