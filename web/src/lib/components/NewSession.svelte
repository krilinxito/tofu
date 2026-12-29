<script lang="ts">
  import Loading from './Loading.svelte'
  import { untrack } from 'svelte'
  import { app, type Dev } from '../state.svelte'
  import { kindLabel } from '../sessions'
  import type { FactoryConfig, Member, Project } from '../types'
  import { brief, fromTemplate, teamProblem, templates, withBriefs } from '../team'
  import AgentIcon from './AgentIcon.svelte'
  import AgentSpec from './AgentSpec.svelte'
  import DeviceResources from './DeviceResources.svelte'
  import Icon from './Icon.svelte'
  import ProjectDialog from './ProjectDialog.svelte'
  import TeamEditor from './TeamEditor.svelte'
  import type { IconName } from '../icons'

  // New session: device → project → solo (agents with their model and
  // effort) or orchestra (an org chart) → title (DESIGN §13.1). The session
  // runs on the chosen device; any paired client can open it.

  // Opened from a project's + in the sidebar, or cloned from an existing session.
  const preset = untrack(() => app.newIn)
  let deviceURL = $state(
    (preset && app.dev(preset.device)?.url) || (app.devices.find((d) => d.online)?.url ?? app.devices[0]?.url ?? ''),
  )
  let projectID = $state('')
  let kinds = $state<string[]>(preset?.agents?.map((a) => a.kind) ?? [])
  type Spec = { model: string; effort: string; mode: string }
  let specs = $state<Record<string, Spec>>(
    Object.fromEntries((preset?.agents ?? []).map((a) => [a.kind, { model: a.model ?? '', effort: a.effort ?? '', mode: '' }])),
  )
  let mode = $state<'solo' | 'orchestra'>(preset?.mode ?? 'solo')
  let factoryOn = $state(false)
  let factoryMode = $state<'bypass' | 'auto' | 'accept-edits'>('bypass')
  let verifyCmd = $state('')
  let quietNight = $state(true)
  let claudeCap = $state(65)
  let agyCap = $state(80)
  let task = $state('')
  const defaultTpl = templates.find((t) => t.id === 'design-code') ?? templates[0]
  let members = $state<Member[]>(preset?.team ? preset.team.members.map((m) => ({ ...m })) : fromTemplate(defaultTpl))
  let userPickedTeam = !!preset?.team
  let claudeAuto = $state(!!preset?.team?.claude_auto)
  let planFirst = $state(!!preset?.team?.plan_first)
  let blueprint = $state(preset?.team?.blueprint ?? '')
  let maxReviewLoops = $state<number | undefined>(preset?.team?.max_review_loops)
  let showBrief = $state(false)
  let title = $state('')
  let projects = $state<Project[] | null>(null)
  let busy = $state(false)
  let error = $state('')
  let newProject = $state(false)

  const dev = $derived(app.dev(deviceURL))
  const available = $derived(dev?.info?.agents ?? [])
  const selectedProject = $derived(projects?.find((p) => p.id === projectID))
  const isGit = $derived(selectedProject ? selectedProject.vcs === 'git' : true)
  const specOf = (k: string): Spec => specs[k] ?? { model: '', effort: '', mode: '' }
  $effect(() => {
    for (const k of kinds) if (!untrack(() => specs[k])) specs[k] = { model: '', effort: '', mode: '' }
  })
  // Local team roles must use an agent this device has; remote roles run on their target device.
  const isLocalRole = (m: Member) => {
    if (!m.device || !dev) return true
    const t = m.device.toLowerCase()
    if (dev.name?.toLowerCase() === t || dev.info?.name?.toLowerCase() === t) return true
    return (dev.info?.tags ?? []).some((tag) => tag.toLowerCase() === t)
  }
  const missing = $derived(mode === 'orchestra' ? members.filter((m) => isLocalRole(m) && !available.includes(m.kind)).map((m) => m.kind) : [])
  const problem = $derived(
    mode === 'solo'
      ? kinds.length
        ? ''
        : 'Pick an agent.'
      : missing.length
        ? `This device has no ${kindLabel[missing[0]] ?? missing[0]}.`
        : !isGit && members.some((m) => m.worktree)
          ? 'A role has “Own git worktree” enabled, which needs local git (initialize git or turn it off).'
          : teamProblem(members),
  )
  // Each role's brief goes with the team: the daemon types it before the
  // role's first task (ADR 0025).
  const team = $derived(
    withBriefs(
      {
        members,
        claude_auto: claudeAuto || undefined,
        plan_first: planFirst || undefined,
        blueprint: blueprint || undefined,
        max_review_loops: maxReviewLoops,
      },
      isGit,
    ),
  )

  $effect(() => {
    const d = dev
    const online = d?.online
    void app.wake
    projects = null
    error = ''
    if (!d || online === false) return
    untrack(() => app.loadProjects(d, true))
      .then((ps) => {
        if (dev !== d) return
        // Archived projects are put away, unless this sheet was opened for one.
        projects = ps.filter((p) => !p.archived || (preset?.device === d.url && preset.project === p.id))
        projectID = defaultProject(d, projects)
      })
      .catch((e) => {
        if (dev === d) error = e instanceof Error ? e.message : String(e)
      })
  })
  // Default agent: Claude Code if the device has it; default orchestra template
  // falls back to templates[0] if device doesn't have both claude & agy.
  $effect(() => {
    const a = available
    untrack(() => {
      const keep = kinds.filter((k) => a.includes(k))
      if (!keep.length && a.length) kinds = [a.includes('claude') ? 'claude' : a[0]]
      else if (keep.length !== kinds.length) kinds = keep
      if (!userPickedTeam && a.length && !(a.includes('claude') && a.includes('agy'))) {
        members = fromTemplate(templates[0])
        userPickedTeam = true
      }
    })
  })

  function defaultProject(d: Dev, ps: Project[]): string {
    if (preset?.device === d.url && ps.some((p) => p.id === preset.project)) return preset.project
    const recent = [...d.sessions].sort((a, b) => b.updated_at - a.updated_at)[0]?.project
    if (recent && ps.some((p) => p.id === recent)) return recent
    return ps.find((p) => p.id !== 'scratch')?.id ?? ps[0]?.id ?? ''
  }

  function toggle(k: string) {
    kinds = kinds.includes(k) ? kinds.filter((x) => x !== k) : [...kinds, k]
  }

  function osIcon(d: Dev): IconName {
    const tags = d.info?.tags ?? []
    if (tags.includes('laptop') || d.info?.os === 'darwin') return 'laptop'
    if (tags.includes('phone')) return 'smartphone'
    return 'monitor'
  }

  async function start() {
    if (!dev || !projectID || problem) return
    busy = true
    error = ''
    try {
      const factory: FactoryConfig | undefined = factoryOn
        ? {
            enabled: true,
            verify_cmd: verifyCmd.trim() || undefined,
            quiet_night: quietNight,
            claude_cap_pct: Math.max(0, Math.min(100, Number(claudeCap) || 0)) || undefined,
            agy_cap_pct: Math.max(0, Math.min(100, Number(agyCap) || 0)) || undefined,
          }
        : undefined
      const modeForFactory = (k: string) =>
        k === 'codex'
          ? factoryMode === 'accept-edits'
            ? 'auto'
            : factoryMode
          : k === 'claude' || k === 'agy'
            ? factoryMode
            : undefined
      let session
      if (mode === 'orchestra') {
        const effectiveTeam = factoryOn
          ? {
              ...team,
              claude_auto: true,
              members: team.members.map((m) => ({
                ...m,
                mode: modeForFactory(m.kind) ?? m.mode,
              })),
            }
          : team
        ;({ session } = await dev.api.createSession({ project: projectID, title: title.trim(), team: effectiveTeam, task: brief(task, effectiveTeam, isGit), factory }))
      } else {
        const [first, ...rest] = kinds
        const s = (k: string) => ({
          model: specOf(k).model || undefined,
          effort: specOf(k).effort || undefined,
          mode: factoryOn ? (modeForFactory(k) ?? (specOf(k).mode || undefined)) : specOf(k).mode || undefined,
        })
        ;({ session } = await dev.api.createSession({ project: projectID, title: title.trim(), agent: first, ...s(first), task: task.trim() || undefined, factory }))
        for (const k of rest) await dev.api.addAgent(session.id, { kind: k, ...s(k) })
      }
      await app.refreshDev(dev)
      app.route = { name: 'session', device: dev.url, id: session.id }
      app.sheet = null
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      busy = false
    }
  }

  function onkey(e: KeyboardEvent) {
    if (e.defaultPrevented) return
    if (e.key === 'Escape' && !newProject) app.sheet = null
  }

  async function projectMade(p: Project) {
    newProject = false
    if (!dev) return
    projects = (await app.loadProjects(dev, true)).filter((x) => !x.archived || x.id === p.id)
    projectID = p.id
  }

  async function initLocalGit() {
    if (!dev || !projectID) return
    const { project: updated, result } = await dev.api.initProjectGit(projectID)
    projects = (projects ?? []).map((p) => (p.id === updated.id ? updated : p))
    await app.loadProjects(dev, true)
    const skipped = result.skipped_large?.length
      ? ` · ${result.skipped_large.length} heavy file(s) (> 5 MB) kept local only`
      : ''
    app.notify(`Local git ready on ${result.branch}: ${result.committed_files} file(s) versioned${skipped}`, 'happy')
  }
</script>

<svelte:window onkeydown={onkey} />

<div class="scrim" role="presentation" onclick={() => (app.sheet = null)}></div>
<div class="sheet surface" class:wide={mode === 'orchestra'} role="dialog" aria-label="New session">
  <header>
    <h2 class="title">New session</h2>
    <button class="btn icon" title="Close" onclick={() => (app.sheet = null)}><Icon name="x" /></button>
  </header>

  <div class="body scroll">
    <section>
      <span class="label">Runs on</span>
      <div class="options">
        {#each app.devices as d (d.url)}
          <button
            class="opt"
            class:sel={d.url === deviceURL}
            disabled={d.online === false}
            onclick={() => (deviceURL = d.url)}
          >
            <Icon name={osIcon(d)} size={17} />
            <span class="opt-main">
              <span>{d.name || d.url}</span>
              <span class="muted small">
                {d.online === false ? d.error : [app.isLocal(d.url) ? 'this device' : '', ...(d.info?.tags ?? [])].filter(Boolean).join(' · ') || d.info?.os || ''}
              </span>
              {#if d.online !== false}
                <DeviceResources dev={d} compact />
              {/if}
            </span>
            {#if d.url === deviceURL}<Icon name="check" size={16} />{/if}
          </button>
        {/each}
      </div>
    </section>

    <section>
      <span class="label">Project</span>
      {#if !projects}
        {#if dev?.online === false}<p class="muted small">Device offline</p>{:else}<Loading size={32} />{/if}
      {:else}
        <div class="options">
          {#each projects as p (p.id)}
            <button class="opt" class:sel={p.id === projectID} onclick={() => (projectID = p.id)}>
              <Icon name={p.vcs ? 'git-branch' : 'folder'} size={16} />
              <span class="opt-main">
                <span>{p.name}</span>
                <span class="muted small mono path">{p.root}</span>
              </span>
              {#if p.id === projectID}<Icon name="check" size={16} />{/if}
            </button>
          {/each}
          <button class="opt add" onclick={() => (newProject = true)}>
            <Icon name="plus" size={16} />
            <span class="opt-main">New project…</span>
          </button>
        </div>
      {/if}
    </section>

    <section>
      <span class="label">How it works</span>
      <div class="modes" role="radiogroup" aria-label="How it works">
        <button class="mode" class:sel={mode === 'solo'} role="radio" aria-checked={mode === 'solo'} onclick={() => (mode = 'solo')}>
          <Icon name="message-circle" size={18} />
          <span class="opt-main"><span>Solo</span><span class="muted small">You talk to each agent yourself</span></span>
        </button>
        <button class="mode" class:sel={mode === 'orchestra'} role="radio" aria-checked={mode === 'orchestra'} onclick={() => (mode = 'orchestra')}>
          <Icon name="network" size={18} />
          <span class="opt-main"><span>Orchestra</span><span class="muted small">Best for parallel or multi-model work; Solo is faster for small linear tasks</span></span>
        </button>
      </div>
    </section>

    {#if mode === 'solo'}
      <section>
        <span class="label">Agents</span>
        <div class="chips">
          {#each available as k (k)}
            <button class="chip" class:sel={kinds.includes(k)} onclick={() => toggle(k)}>
              <AgentIcon kind={k} size={16} />{kindLabel[k] ?? k}
            </button>
          {/each}
        </div>
        {#if dev}
          {#each kinds.filter((k) => k !== 'shell' && specs[k]) as k (k)}
            <div class="spec">
              {#if kinds.filter((k) => k !== 'shell').length > 1}<span class="muted small spec-head"><AgentIcon kind={k} size={13} />{kindLabel[k] ?? k}</span>{/if}
              <AgentSpec {dev} kind={k} bind:model={specs[k].model} bind:effort={specs[k].effort} bind:mode={specs[k].mode} />
            </div>
          {/each}
        {/if}
      </section>
      {#if kinds[0] && kinds[0] !== 'shell'}
        <section>
          <textarea class="field" rows="2" placeholder="First message (optional)" bind:value={task}></textarea>
        </section>
      {/if}
    {:else if dev}
      <section>
        <span class="label">Team</span>
        {#key dev.url}
          <TeamEditor {dev} project={projectID} {isGit} oninitgit={initLocalGit} bind:members bind:claudeAuto bind:planFirst bind:blueprint bind:maxReviewLoops />
        {/key}
      </section>
      <section>
        <span class="label">Goal <span class="muted small">(optional)</span></span>
        <textarea
          class="field"
          rows="3"
          placeholder={planFirst ? 'What should the team build? Or leave it empty: the orchestrator asks you.' : 'What should the team get done? Or leave it empty: the orchestrator asks you.'}
          bind:value={task}
        ></textarea>
        <button class="linkish" aria-expanded={showBrief} onclick={() => (showBrief = !showBrief)}>
          <Icon name={showBrief ? 'chevron-down' : 'chevron-right'} size={12} /> What the orchestrator gets
        </button>
        {#if showBrief}<pre class="brief">{brief(task, team, isGit)}</pre>{/if}
      </section>
    {/if}

    <section>
      <label class="factory-toggle">
        <input type="checkbox" bind:checked={factoryOn} />
        <Icon name="moon" size={14} />
        <span><strong>Factory mode</strong> <span class="muted small">— overnight autonomous run with Sleep Safe 5h caps &amp; verify gate</span></span>
      </label>
      {#if factoryOn}
        <div class="factory-opts">
          <div class="caps-row">
            <label>Permissions
              <select class="field" bind:value={factoryMode}>
                <option value="bypass">Turbo (Full Auto)</option>
                <option value="auto">Auto</option>
                <option value="accept-edits">Accept edits</option>
              </select>
            </label>
          </div>
          <input class="field mono" placeholder="Verify command (optional, e.g. pnpm test)" bind:value={verifyCmd} />
          <div class="caps-row">
            <label>Claude cap <input class="field mono num" type="number" min="0" max="100" bind:value={claudeCap} />%</label>
            <label>Agy cap <input class="field mono num" type="number" min="0" max="100" bind:value={agyCap} />%</label>
            <label class="qn"><input type="checkbox" bind:checked={quietNight} /> Quiet night</label>
          </div>
        </div>
      {/if}
    </section>

    <section>
      <input class="field" placeholder="Title (optional)" bind:value={title} onkeydown={(e) => e.key === 'Enter' && start()} />
    </section>

    {#if error}<p class="error">{error}</p>{/if}
  </div>

  <footer>
    {#if problem && (mode === 'orchestra' || !kinds.length)}<span class="muted small why">{problem}</span>{/if}
    <button class="btn primary" disabled={busy || !projectID || !!problem || !dev} onclick={start}>
      {busy ? 'Starting…' : mode === 'orchestra' ? 'Start the team' : 'Start'}
    </button>
  </footer>
</div>

{#if newProject && dev}
  <ProjectDialog {dev} onclose={() => (newProject = false)} ondone={projectMade} />
{/if}

<style>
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
    width: min(620px, calc(100vw - 24px));
    max-height: 84vh;
    display: flex;
    flex-direction: column;
    transition: width 0.16s ease;
  }
  .sheet.wide {
    top: 4vh;
    width: min(1040px, calc(100vw - 28px));
    max-height: 92vh;
  }
  @media (max-width: 760px) {
    .sheet {
      top: auto;
      bottom: 0;
      width: 100vw;
      max-height: 92dvh;
      border-radius: var(--r-lg) var(--r-lg) 0 0;
      border-bottom: 0;
      padding-bottom: env(safe-area-inset-bottom);
    }
  }
  header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 14px 12px 4px 20px;
  }
  h2 {
    margin: 0;
    font-size: 22px;
    font-weight: 800;
  }
  .body {
    padding: 4px 20px 8px;
  }
  section {
    display: flex;
    flex-direction: column;
    gap: 6px;
    margin-top: 16px;
  }
  .options {
    display: flex;
    flex-direction: column;
  }
  .opt {
    display: flex;
    align-items: center;
    gap: 12px;
    padding: 9px 12px;
    border: 0;
    border-radius: 14px;
    background: none;
    text-align: left;
    color: var(--fg-soft);
    font-weight: 650;
  }
  .opt:hover:not(:disabled) {
    background: var(--bg-hover);
  }
  .opt.sel {
    color: var(--fg);
    background: var(--bg-hover);
  }
  .opt.add {
    color: var(--muted);
  }
  .opt:disabled {
    opacity: 0.45;
    cursor: default;
  }
  .opt-main {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
  }
  .small {
    font-size: 12px;
  }
  .path {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .chips {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
  }
  .chip {
    display: flex;
    align-items: center;
    gap: 8px;
    height: 36px;
    padding: 0 14px;
    border: 1px solid var(--line);
    border-bottom: 2px solid var(--line-strong, var(--line));
    border-radius: 6px;
    background: var(--bg-raise);
    color: var(--fg-soft);
    font-weight: 650;
  }
  .chip.sel {
    border-color: var(--ink);
    border-bottom-color: var(--ink);
    color: var(--fg);
  }
  .error {
    color: var(--red);
    font-size: 13px;
  }
  .modes {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 6px;
  }
  .mode {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 10px 12px;
    border: var(--stroke) solid var(--line);
    border-radius: 14px;
    background: var(--bg-raise);
    text-align: left;
    color: var(--fg-soft);
    font-weight: 700;
  }
  .mode.sel {
    border-color: var(--ink);
    color: var(--fg);
  }
  .spec {
    display: flex;
    flex-direction: column;
    gap: 4px;
    margin-top: 4px;
  }
  .spec-head {
    display: inline-flex;
    align-items: center;
    gap: 5px;
  }
  textarea.field {
    resize: vertical;
    padding: 8px 12px;
  }
  .linkish {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    align-self: flex-start;
    padding: 2px 0;
    border: 0;
    background: none;
    color: var(--fg-soft);
    font-size: 12.5px;
    font-weight: 650;
  }
  .brief {
    margin: 0;
    padding: 10px 12px;
    max-height: 240px;
    overflow: auto;
    border-radius: 12px;
    background: var(--bg-hover);
    font-size: 11.5px;
    white-space: pre-wrap;
  }
  .why {
    margin-right: auto;
    align-self: center;
  }
  .factory-toggle {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 8px 10px;
    border: 1px solid var(--line);
    border-radius: 6px;
    background: var(--bg-side);
    cursor: pointer;
    font-size: 13px;
  }
  .factory-opts {
    display: flex;
    flex-direction: column;
    gap: 8px;
    margin-top: 8px;
    padding: 10px;
    border: 1px solid var(--line);
    border-bottom: 2px solid var(--ink);
    border-radius: 6px;
    background: var(--bg-raise);
  }
  .caps-row {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 12px;
    font-size: 12.5px;
    color: var(--fg-soft);
  }
  .caps-row label {
    display: inline-flex;
    align-items: center;
    gap: 5px;
  }
  .caps-row .num {
    width: 58px;
    height: 28px;
    text-align: right;
  }
  .caps-row .qn {
    cursor: pointer;
  }
  footer {
    display: flex;
    justify-content: flex-end;
    padding: 12px 20px 18px;
  }
  footer .btn {
    height: 34px;
    padding: 0 20px;
  }
</style>
