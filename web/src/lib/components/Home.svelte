<script lang="ts">
  import { untrack } from 'svelte'
  import { app } from '../state.svelte'
  import { homeMood } from '../mood'
  import { pairError, parseLink } from '../pairing'
  import { kindLabel } from '../sessions'
  import { choiceOf, groupModels, idFor } from '../efforts'
  import { efforts, modelsOf, modesFor } from '../models.svelte'
  import { remember } from '../tabs'
  import { brief, fromTemplate, templates, withBriefs } from '../team'
  import type { Blueprint, FactoryConfig, Member, Project } from '../types'
  import AgentIcon from './AgentIcon.svelte'
  import Cat from './Cat.svelte'
  import CatLounge from './CatLounge.svelte'
  import Icon from './Icon.svelte'
  import { inApp, onPhone } from '../native'
  import ScanButton from './ScanButton.svelte'

  // Two-axis Home workspace (v0.25):
  //   Top:    Tofu Cat Lounge — every live agent as a living cat (click to open)
  //   Axis 1: Co-Pilot (Day, live with you) vs Factory (Night, autonomous + caps)
  //   Axis 2: One unified composer choosing Project + Who (Solo agent / Squad / Blueprint)
  const QUICK_KEY = 'tofu.quick'
  interface QuickSaved {
    device?: string
    project?: string
    preset?: string // 'solo' | 'design-code' | 'bp:<id>'
    kind?: string
    model?: string
    effort?: string
    mode?: string
    worktree?: boolean
    planFirst?: boolean
    factory?: boolean
    verifyCmd?: string
    quietNight?: boolean
    claudeCap?: number
    agyCap?: number
  }
  function loadQuick(): QuickSaved {
    try {
      return JSON.parse(localStorage.getItem(QUICK_KEY) ?? '{}') as QuickSaved
    } catch {
      return {}
    }
  }
  const saved = loadQuick()

  let link = $state('')
  let error = $state('')

  // Composer state
  let deviceURL = $state(saved.device ?? '')
  let projectID = $state(saved.project ?? '')
  let preset = $state(saved.preset ?? 'solo')
  let kind = $state(saved.kind ?? '')
  let model = $state(saved.model ?? '')
  let effort = $state(saved.effort ?? '')
  let mode = $state(saved.mode ?? '')
  let useWorktree = $state(!!saved.worktree)
  let planFirst = $state(!!saved.planFirst)
  let factoryOn = $state(!!saved.factory)
  let showCaps = $state(false)
  let verifyCmd = $state(saved.verifyCmd ?? '')
  let quietNight = $state(saved.quietNight ?? true)
  let claudeCap = $state(saved.claudeCap ?? 65)
  let agyCap = $state(saved.agyCap ?? 80)
  let prompt = $state('')
  let busy = $state(false)
  let startError = $state('')
  let projects = $state<Project[]>([])
  let blueprints = $state<Blueprint[]>([])
  let box: HTMLTextAreaElement | undefined = $state()

  const touch = typeof matchMedia === 'function' && matchMedia('(pointer: coarse)').matches
  const m = $derived(homeMood({ devices: app.devices, live: app.sessions.live }))
  const heroMood = $derived.by(() => {
    if (factoryOn) return 'night'
    if (preset !== 'solo') return 'conductor'
    if (prompt.trim()) return 'coding'
    return m.mood === 'sleepy' || m.mood === 'loaf' ? m.mood : 'loaf'
  })

  // Live sessions across all paired devices for the Cat Lounge.
  const loungeSources = $derived(app.sessions.live.map((s) => ({ device: s.device, session: s })))

  // Pick an online device automatically if saved device isn't present.
  $effect(() => {
    const devs = app.devices
    if (!devs.length) return
    const cur = untrack(() => deviceURL)
    if (!cur || !devs.some((d) => d.url === cur && d.online !== false)) {
      const next = devs.find((d) => d.online !== false) ?? devs[0]
      if (next && next.url !== cur) deviceURL = next.url
    }
  })

  const dev = $derived(app.dev(deviceURL) ?? app.devices.find((d) => d.online !== false) ?? app.devices[0])
  const available = $derived(dev?.info?.agents ?? [])
  const hasSquadAgents = $derived(available.includes('claude') && available.includes('agy'))
  const selectedProject = $derived(projects.find((p) => p.id === projectID))
  const isGit = $derived(selectedProject ? selectedProject.vcs === 'git' : false)

  // Load projects & device blueprints whenever the active device comes online.
  $effect(() => {
    const d = dev
    if (!d || d.online === false) {
      projects = []
      blueprints = []
      return
    }
    untrack(() => app.loadProjects(d, false))
      .then((ps) => {
        if (dev !== d) return
        const active = ps.filter((p) => !p.archived)
        projects = active
        const cur = untrack(() => projectID)
        if (!cur || !active.some((p) => p.id === cur)) {
          const recent = [...d.sessions].sort((a, b) => b.updated_at - a.updated_at)[0]?.project
          projectID =
            (recent && active.some((p) => p.id === recent) ? recent : '') ||
            active.find((p) => p.id !== 'scratch')?.id ||
            active[0]?.id ||
            ''
        }
      })
      .catch(() => {})
    d.api
      .blueprints()
      .then((bps) => {
        if (dev !== d) return
        blueprints = bps
        const curPreset = untrack(() => preset)
        if (curPreset.startsWith('bp:') && !bps.some((b) => `bp:${b.id}` === curPreset)) {
          preset = 'solo'
        }
      })
      .catch(() => {})
  })

  // Keep selected solo agent valid for this device.
  $effect(() => {
    const a = available
    if (!a.length) return
    untrack(() => {
      if (!kind || !a.includes(kind)) {
        kind = a.includes('claude') ? 'claude' : a[0]
      }
      if (preset === 'design-code' && !hasSquadAgents) preset = 'solo'
    })
  })

  // Models, efforts & modes for Solo pickers.
  const models = $derived(dev && kind ? modelsOf(dev.api, dev.url, kind) : [])
  const choices = $derived(groupModels(models))
  const at = $derived(choiceOf(choices, model || undefined))
  const levels = $derived(at.choice?.efforts.length ? at.choice.efforts : (efforts[kind] ?? []))
  const modeList = $derived(modesFor(kind))

  $effect(() => {
    if (effort && (at.fixed || !(efforts[kind] ?? []).includes(effort))) effort = ''
    if (mode && !modeList.some((x) => x.id === mode)) mode = ''
  })

  // Persist quick choices.
  $effect(() => {
    try {
      const payload: QuickSaved = {
        device: deviceURL || undefined,
        project: projectID || undefined,
        preset,
        kind: kind || undefined,
        model: model || undefined,
        effort: effort || undefined,
        mode: mode || undefined,
        worktree: useWorktree || undefined,
        planFirst: planFirst || undefined,
        factory: factoryOn || undefined,
        verifyCmd: verifyCmd || undefined,
        quietNight,
        claudeCap,
        agyCap,
      }
      localStorage.setItem(QUICK_KEY, JSON.stringify(payload))
    } catch {
      /* ignore storage errors */
    }
  })

  // Auto-grow composer textarea.
  $effect(() => {
    void prompt
    if (!box) return
    box.style.height = 'auto'
    box.style.height = `${Math.min(box.scrollHeight, 160)}px`
  })

  const designCodeTpl = templates.find((t) => t.id === 'design-code') ?? templates[0]
  const activeBlueprint = $derived(preset.startsWith('bp:') ? blueprints.find((b) => `bp:${b.id}` === preset) : undefined)

  // Unified "Who" selector value: "solo:<kind>" | "design-code" | "bp:<id>"
  const whoValue = $derived(preset === 'solo' ? `solo:${kind}` : preset)
  function pickWho(e: Event & { currentTarget: HTMLSelectElement }) {
    const v = e.currentTarget.value
    if (v.startsWith('solo:')) {
      const nextKind = v.slice(5)
      preset = 'solo'
      if (nextKind !== kind) {
        kind = nextKind
        model = ''
        effort = ''
        mode = ''
      }
    } else {
      preset = v
    }
  }

  function squadMembers(): { members: Member[]; blueprint?: string } | null {
    if (preset === 'design-code') return { members: fromTemplate(designCodeTpl) }
    if (activeBlueprint) return { members: activeBlueprint.team.members.map((x) => ({ ...x })), blueprint: activeBlueprint.name }
    return null
  }

  const previewKinds = $derived.by(() => {
    const sq = squadMembers()
    if (sq) return sq.members.map((mem) => ({ kind: mem.kind, role: mem.role }))
    return []
  })

  function openLoungeCat(device: string, sessionId: string, agentId?: string) {
    if (agentId) remember(device, sessionId, agentId)
    app.route = { name: 'session', device, id: sessionId }
  }

  function makeWorktreeSlug(text: string): string {
    const clean = text
      .toLowerCase()
      .normalize('NFD')
      .replace(/[\u0300-\u036f]/g, '')
      .replace(/[^a-z0-9]+/g, '-')
      .replace(/^-+|-+$/g, '')
      .slice(0, 22)
    const suffix = Math.random().toString(36).slice(2, 6)
    return clean ? `${clean}-${suffix}` : `work-${suffix}`
  }

  function pickModel(e: Event & { currentTarget: HTMLSelectElement }) {
    const c = choices.find((x) => x.key === e.currentTarget.value)
    model = c ? (idFor(c, at.fixed ?? (effort || undefined)) ?? '') : ''
    if (c?.efforts.length) effort = ''
  }

  function pickEffort(e: Event & { currentTarget: HTMLSelectElement }) {
    if (at.fixed && at.choice) model = idFor(at.choice, e.currentTarget.value) ?? ''
    else effort = e.currentTarget.value
  }

  function openCustom() {
    if (!dev) return app.newSession()
    const sq = squadMembers()
    if (sq) {
      app.newIn = {
        device: dev.url,
        project: projectID,
        mode: 'orchestra',
        team: { members: sq.members, plan_first: planFirst || undefined, blueprint: sq.blueprint },
      }
      app.sheet = 'new'
      return
    }
    app.newIn = {
      device: dev.url,
      project: projectID,
      mode: 'solo',
      agents: kind ? [{ kind, model: model || undefined, effort: effort || undefined }] : undefined,
    }
    app.sheet = 'new'
  }

  function buildFactoryConfig(): FactoryConfig | undefined {
    if (!factoryOn) return undefined
    return {
      enabled: true,
      verify_cmd: verifyCmd.trim() || undefined,
      max_attempts: 3,
      quiet_night: quietNight,
      claude_cap_pct: claudeCap > 0 ? claudeCap : undefined,
      agy_cap_pct: agyCap > 0 ? agyCap : undefined,
    }
  }

  function factoryDirective(base: string, fc?: FactoryConfig): string {
    if (!fc?.enabled) return base
    const lines = [
      base.trim(),
      '',
      '[Factory mode: work autonomously on `.tofu/cards` via `tofu tasks ready` / `claim` / `done` (or `tofu mcp`), save key decisions to `tofu mem`, and call `tofu tasks block <id> "<reason>"` if verification fails 3 times rather than looping.]',
    ]
    if (fc.verify_cmd) lines.push(`[Verification gate: \`${fc.verify_cmd}\`]`)
    return lines.filter((x, i) => i > 0 || x).join('\n')
  }

  async function quickStart() {
    if (!dev || !projectID || busy || dev.online === false) return
    busy = true
    startError = ''
    try {
      const sq = squadMembers()
      const factory = buildFactoryConfig()
      let session
      if (sq) {
        const teamMembers = factory
          ? sq.members.map((mem) => ({
              ...mem,
              fresh: mem.role === 'orchestrator' ? mem.fresh : true,
              worktree: isGit && mem.role !== 'orchestrator' ? true : mem.worktree,
              mode: mem.mode || (mem.kind === 'agy' || mem.kind === 'claude' ? 'accept-edits' : undefined),
            }))
          : sq.members
        const team = withBriefs(
          {
            members: teamMembers,
            claude_auto: factory ? true : undefined,
            plan_first: factory ? false : planFirst || undefined,
            blueprint: sq.blueprint,
          },
          isGit,
        )
        const goal = factoryDirective(prompt, factory)
        ;({ session } = await dev.api.createSession({
          project: projectID,
          team,
          factory,
          task: brief(goal, team, isGit),
        }))
      } else {
        if (!kind) return
        const wt = (useWorktree || factoryOn) && isGit && kind !== 'shell' ? makeWorktreeSlug(prompt || 'factory') : undefined
        const effectiveMode =
          kind === 'claude' || kind === 'agy' ? mode || (factory ? 'accept-edits' : undefined) : undefined
        const taskText = kind === 'shell' ? undefined : factoryDirective(prompt, factory) || undefined
        ;({ session } = await dev.api.createSession({
          project: projectID,
          agent: kind,
          model: kind === 'shell' || kind === 'opencode' ? undefined : model || undefined,
          effort: kind === 'shell' || kind === 'opencode' ? undefined : effort || undefined,
          mode: effectiveMode,
          worktree: wt,
          factory,
          task: taskText,
        }))
      }
      prompt = ''
      await app.refreshDev(dev)
      app.route = { name: 'session', device: dev.url, id: session.id }
    } catch (e) {
      startError = e instanceof Error ? e.message : String(e)
    } finally {
      busy = false
    }
  }

  function onPromptKey(e: KeyboardEvent) {
    if (e.key === 'Enter' && !e.shiftKey && !e.isComposing && !touch) {
      e.preventDefault()
      quickStart()
    }
  }

  async function add() {
    const p = parseLink(link)
    if (!p) {
      error = 'That isn’t a pairing link.'
      return
    }
    error = ''
    try {
      await app.pair(p)
    } catch (e) {
      error = pairError(e)
    }
  }
</script>

<div class="home scroll">
  {#if app.devices.length === 0}
    <Cat mood={heroMood} size={168} />
    {#if inApp}
      <span class="wordmark">tofu</span>
      {#if app.localError}
        <p class="error">{app.localError}</p>
        <button class="btn primary" onclick={() => app.connectLocal()}>Try again</button>
      {:else}
        <p class="muted">Waking up…</p>
      {/if}
    {:else if onPhone}
      <span class="wordmark">tofu</span>
      <h1 class="title">Pair this phone</h1>
      <p class="muted">On your computer, open Tofu → Settings → Pair another device, and scan the code. Tailscale must be on.</p>
      <ScanButton big />
      <form class="pair-form" onsubmit={(e) => (e.preventDefault(), add())}>
        <input class="field" placeholder="…or paste the link here" bind:value={link} />
      </form>
      {#if error}<p class="error">{error}</p>{/if}
    {:else}
      <span class="wordmark">tofu</span>
      <h1 class="title">Pair this browser</h1>
      <p class="muted">Run <code>tofu pair</code> on your computer and open the link it prints.</p>
      <form class="pair-form" onsubmit={(e) => (e.preventDefault(), add())}>
        <input class="field" placeholder="…or paste the link here" bind:value={link} />
      </form>
      {#if error}<p class="error">{error}</p>{/if}
    {/if}
  {:else}
    {#if app.narrow}
      <div class="mobile-bar">
        <button class="btn icon" title="Sessions" onclick={() => (app.route = { name: 'home' })}>
          <Icon name="arrow-left" size={18} />
        </button>
        <span class="title">Studio</span>
      </div>
    {/if}
    <div class="stage">
      <!-- Living Tofu Cat Lounge (Herdr-inspired studio with every live agent) -->
      <CatLounge
        sources={loungeSources}
        night={factoryOn}
        emptyMood={heroMood}
        emptyLine={factoryOn ? 'Ready for overnight Factory run' : m.line}
        {previewKinds}
        onselect={openLoungeCat}
        ontogglenight={() => (factoryOn = !factoryOn)}
      />

      <!-- Axis 1: Clear 2-mode switch — Co-Pilot (with you) vs Factory (overnight) -->
      <div class="mode-row">
        <div class="seg" role="tablist" aria-label="Workflow mode">
          <button
            type="button"
            role="tab"
            aria-selected={!factoryOn}
            class:on={!factoryOn}
            onclick={() => (factoryOn = false)}
          >
            <Icon name="sun" size={13} />
            <span>Co-Pilot</span>
          </button>
          <button
            type="button"
            role="tab"
            aria-selected={factoryOn}
            class:on={factoryOn}
            class:night-tab={factoryOn}
            onclick={() => (factoryOn = true)}
          >
            <Icon name="moon" size={13} />
            <span>Factory</span>
          </button>
        </div>
        <span class="mode-hint muted">
          {#if factoryOn}
            Worktree + verify gate + Sleep Safe 5h caps
          {:else}
            Interactive session with you in control
          {/if}
        </span>
      </div>

      <!-- Axis 2: Single uncluttered composer -->
      <form class="composer" class:factory={factoryOn} onsubmit={(e) => (e.preventDefault(), quickStart())}>
        <textarea
          bind:this={box}
          bind:value={prompt}
          rows="2"
          placeholder={factoryOn
            ? 'Describe the batch to run overnight (or leave empty to pull from .tofu/cards)…'
            : preset === 'solo'
              ? 'What are we working on? (Enter to start)'
              : 'Describe the goal for the squad (Enter to start)…'}
          disabled={busy || !dev || dev.online === false}
          onkeydown={onPromptKey}
        ></textarea>

        {#if factoryOn}
          <div class="factory-strip">
            <Icon name="check" size={13} />
            <input
              class="verify-in mono"
              placeholder="Verify command (e.g. pnpm test)"
              bind:value={verifyCmd}
            />
            <button
              type="button"
              class="cap-summary"
              title="Adjust Quiet Night and 5h Sleep Safe quota caps"
              onclick={() => (showCaps = !showCaps)}
            >
              {quietNight ? 'Quiet' : 'Alerts'} · Claude ≤{claudeCap}% · Neon ≤{agyCap}%
              <Icon name={showCaps ? 'chevron-down' : 'chevron-right'} size={12} />
            </button>
          </div>
          {#if showCaps}
            <div class="cap-drawer">
              <label class="chk">
                <input type="checkbox" bind:checked={quietNight} />
                <span>Quiet night (1 summary, no spam)</span>
              </label>
              <label class="cap-field">
                <span class="muted">Claude ≤</span>
                <input class="cap-in mono" type="number" min="0" max="100" bind:value={claudeCap} />%
              </label>
              <label class="cap-field">
                <span class="muted">Neon ≤</span>
                <input class="cap-in mono" type="number" min="0" max="100" bind:value={agyCap} />%
              </label>
            </div>
          {/if}
        {/if}

        <div class="bar">
          <div class="controls">
            {#if app.devices.length > 1}
              <select class="ctl" title="Device" bind:value={deviceURL}>
                {#each app.devices as d (d.url)}
                  <option value={d.url} disabled={d.online === false}>{d.name || d.url}</option>
                {/each}
              </select>
            {/if}

            <select class="ctl strong" title="Project" bind:value={projectID} disabled={!projects.length}>
              {#if !projects.length}
                <option value="">Projects…</option>
              {:else}
                {#each projects as p (p.id)}
                  <option value={p.id}>{p.name}</option>
                {/each}
              {/if}
            </select>

            <span class="sep" aria-hidden="true"></span>

            <!-- Unified Who selector: Solo agents + Squads & Blueprints -->
            <select class="ctl strong" title="Who runs this session" value={whoValue} onchange={pickWho}>
              <optgroup label="Solo">
                {#each available as k (k)}
                  <option value={`solo:${k}`}>Solo · {kindLabel[k] ?? k}</option>
                {/each}
              </optgroup>
              {#if hasSquadAgents || blueprints.length > 0}
                <optgroup label="Squads & Blueprints">
                  {#if hasSquadAgents}
                    <option value="design-code">Squad · Design + Code</option>
                  {/if}
                  {#each blueprints as bp (bp.id)}
                    <option value={`bp:${bp.id}`}>Team · {bp.name}</option>
                  {/each}
                </optgroup>
              {/if}
            </select>

            {#if preset === 'solo'}
              {#if kind && kind !== 'shell' && kind !== 'opencode'}
                {#if choices.length}
                  <select class="ctl" title="Model" value={at.choice?.key ?? model} onchange={pickModel}>
                    <option value="">Default model</option>
                    {#each choices as c (c.key)}
                      <option value={c.key}>{c.name}</option>
                    {/each}
                  </select>
                {/if}
                {#if levels.length}
                  <select class="ctl" title="Effort" value={at.fixed ?? effort} onchange={pickEffort}>
                    {#if !at.fixed}<option value="">Effort</option>{/if}
                    {#each levels as lv (lv)}
                      <option value={lv}>{lv}</option>
                    {/each}
                  </select>
                {/if}
                {#if modeList.length}
                  <select class="ctl" title="Permissions" bind:value={mode}>
                    {#each modeList as md (md.id)}
                      <option value={md.id}>{md.name}</option>
                    {/each}
                  </select>
                {/if}
              {/if}
              {#if isGit && kind !== 'shell' && !factoryOn}
                <button
                  type="button"
                  class="ctl toggle"
                  class:on={useWorktree}
                  title="Run in an isolated git worktree branch"
                  onclick={() => (useWorktree = !useWorktree)}
                >
                  <Icon name="git-branch" size={12} />Worktree
                </button>
              {/if}
            {:else}
              {@const sq = squadMembers()}
              {#if sq}
                <span class="squad-meta muted" title="Roles in this squad">
                  {#each sq.members as mem, idx (mem.role)}
                    {#if idx > 0}·{/if}<AgentIcon kind={mem.kind} size={12} />
                  {/each}
                  <span>{sq.members.length} roles</span>
                </span>
              {/if}
              {#if !factoryOn}
                <button
                  type="button"
                  class="ctl toggle"
                  class:on={planFirst}
                  title="Lead aligns on the plan with you before delegating"
                  onclick={() => (planFirst = !planFirst)}
                >
                  <Icon name="list-checks" size={12} />Plan first
                </button>
              {/if}
            {/if}

            <button
              type="button"
              class="ctl icon-only"
              title="Customize agents, roles & team graph…"
              onclick={openCustom}
            >
              <Icon name="settings" size={13} />
            </button>
          </div>

          <button
            class="go"
            type="submit"
            title={factoryOn ? 'Start Factory run (Enter)' : preset === 'solo' ? 'Start session (Enter)' : 'Start squad (Enter)'}
            disabled={busy || !projectID || !dev || dev.online === false || (preset === 'solo' && !kind)}
          >
            <Icon name="arrow-up" size={17} stroke={2.3} />
          </button>
        </div>
      </form>
      {#if startError}<p class="error">{startError}</p>{/if}
    </div>
  {/if}
</div>

<style>
  .home {
    height: 100%;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 12px;
    padding: 20px 24px 28px;
    /* Subtle 3.7mm Hobonichi Tomoe River graph-grid paper texture */
    background-image:
      linear-gradient(to right, var(--grid) 1px, transparent 1px),
      linear-gradient(to bottom, var(--grid) 1px, transparent 1px);
    background-size: 22px 22px;
  }
  .stage {
    width: min(740px, 100%);
    display: flex;
    flex-direction: column;
    gap: 14px;
  }
  .mobile-bar {
    width: 100%;
    display: flex;
    align-items: center;
    gap: 6px;
    margin: -8px 0 4px;
    font-size: 16px;
    font-weight: 700;
  }
  .wordmark {
    margin-top: -6px;
    font-size: 34px;
    font-weight: 850;
    letter-spacing: -0.03em;
  }
  h1 {
    margin: 8px 0 0;
    font-size: 22px;
  }
  p {
    margin: 0;
  }
  .pair-form {
    width: min(380px, 100%);
    margin-top: 6px;
  }

  /* Axis 1: Hobonichi index-tab Co-Pilot vs Factory switch */
  .mode-row {
    display: flex;
    align-items: center;
    gap: 12px;
    flex-wrap: wrap;
    padding: 0 2px;
  }
  .seg {
    display: inline-flex;
    padding: 2px;
    border-radius: 7px;
    background: var(--bg-side);
    border: 1px solid var(--line);
    gap: 2px;
    margin-bottom: 0;
  }
  .seg button {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    height: 27px;
    padding: 0 12px;
    border: 0;
    border-radius: 5px;
    background: transparent;
    color: var(--fg-soft);
    font-size: 12.5px;
    font-weight: 700;
    transition: background 0.15s ease, color 0.15s ease;
  }
  .seg button:hover:not(.on) {
    color: var(--fg);
  }
  .seg button.on {
    background: var(--bg-raise);
    color: var(--fg);
    box-shadow: 0 1px 0 var(--line);
  }
  .seg button.night-tab.on {
    background: var(--ink);
    color: var(--bg);
  }
  .mode-hint {
    font-size: 12.5px;
    font-weight: 600;
  }

  /* Axis 2: Single flat-surface Hobonichi cardstock composer */
  .composer {
    display: flex;
    flex-direction: column;
    border-radius: 10px;
    background: var(--bg-raise);
    border: 1px solid var(--line);
    box-shadow: 0 2px 0 var(--line);
    transition: border-color 0.18s ease, box-shadow 0.18s ease;
  }
  .composer:focus-within {
    border-color: var(--ink);
  }
  .composer.factory {
    border-color: color-mix(in srgb, var(--blue) 45%, var(--line));
  }
  .composer textarea {
    width: 100%;
    border: 0;
    background: none;
    resize: none;
    outline: none;
    color: var(--fg);
    font-size: 15px;
    line-height: 1.5;
    min-height: 52px;
    max-height: 160px;
    padding: 14px 16px 10px;
  }

  /* Inline hairline Factory strip (cool aizome indigo tint) */
  .factory-strip {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 7px 14px;
    border-top: 1px solid var(--line);
    background: color-mix(in srgb, var(--blue) 6%, transparent);
    color: var(--fg-soft);
    font-size: 12px;
  }
  .verify-in {
    flex: 1 1 160px;
    min-width: 0;
    border: 0;
    background: none;
    outline: none;
    color: var(--fg);
    font-size: 12.5px;
  }
  .cap-summary {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    border: 0;
    background: none;
    padding: 2px 6px;
    border-radius: 6px;
    color: var(--fg-soft);
    font-size: 12px;
    font-weight: 700;
    white-space: nowrap;
  }
  .cap-summary:hover {
    background: var(--bg-hover);
    color: var(--fg);
  }
  .cap-drawer {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 14px;
    padding: 8px 14px;
    border-top: 1px solid var(--line);
    font-size: 12px;
    background: var(--bg-side);
  }
  .chk {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font-weight: 650;
  }
  .cap-field {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    font-weight: 700;
  }
  .cap-in {
    width: 44px;
    height: 24px;
    padding: 0 4px;
    border-radius: 6px;
    border: 1px solid var(--line);
    background: var(--bg-raise);
    color: var(--fg);
    font-size: 12px;
    text-align: center;
  }

  /* Bottom unified toolbar (ghost controls, no pill soup) */
  .bar {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 8px 10px 8px 12px;
    border-top: 1px solid var(--line);
  }
  .controls {
    flex: 1;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 4px;
    min-width: 0;
  }
  .sep {
    width: 1px;
    height: 16px;
    background: var(--line);
    margin: 0 3px;
  }
  .ctl {
    height: 28px;
    padding: 0 8px;
    border-radius: 8px;
    border: 1px solid transparent;
    background: transparent;
    color: var(--fg-soft);
    font-size: 12.5px;
    font-weight: 650;
    max-width: 175px;
    outline: none;
    transition: background 0.12s ease, color 0.12s ease, border-color 0.12s ease;
  }
  .ctl.strong {
    color: var(--fg);
    font-weight: 750;
    background: var(--bg-side);
  }
  .ctl:hover:not(:disabled),
  .ctl:focus {
    background: var(--bg-hover);
    color: var(--fg);
  }
  .ctl.toggle {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    cursor: pointer;
  }
  .ctl.toggle.on {
    background: var(--accent-soft);
    border-color: color-mix(in srgb, var(--ink) 28%, transparent);
    color: var(--fg);
  }
  .ctl.icon-only {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 28px;
    padding: 0;
  }
  .squad-meta {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    padding: 0 6px;
    font-size: 12px;
    font-weight: 700;
  }
  .go {
    flex: none;
    width: 32px;
    height: 32px;
    border-radius: 7px;
    border: 0;
    background: var(--ink);
    color: var(--bg);
    display: grid;
    place-items: center;
    transition: transform 0.12s ease, opacity 0.12s ease;
  }
  .go:hover:not(:disabled) {
    transform: translateY(-1px);
  }
  .go:disabled {
    opacity: 0.32;
  }
  .error {
    color: var(--red);
    font-size: 13px;
  }
  code {
    font-family: var(--font-mono);
    background: var(--bg-hover);
    padding: 2px 6px;
    border-radius: 6px;
  }
  @media (max-width: 760px) {
    .home {
      padding: 12px 12px 24px;
      justify-content: flex-start;
    }
    .mode-hint {
      display: none;
    }
  }
</style>
