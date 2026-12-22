<script lang="ts">
  import { untrack } from 'svelte'
  import { app, type Dev } from '../state.svelte'
  import { homeMood } from '../mood'
  import { pairError, parseLink } from '../pairing'
  import { kindLabel } from '../sessions'
  import { choiceOf, groupModels, idFor } from '../efforts'
  import { efforts, modelsOf, modesFor } from '../models.svelte'
  import { brief, fromTemplate, templates, withBriefs } from '../team'
  import type { Blueprint, FactoryConfig, Member, Project } from '../types'
  import AgentIcon from './AgentIcon.svelte'
  import Cat from './Cat.svelte'
  import Icon from './Icon.svelte'
  import { inApp, onPhone } from '../native'
  import ScanButton from './ScanButton.svelte'

  // Prompt-first quick start (ADR 0031): write a prompt right from Home in Solo
  // or 1-click Quick Squad mode, remembering your last project/agent choices.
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

  // Quick composer state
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
    // Urgent / live agent states always take priority; otherwise react to the composer mode.
    if (m.mood !== 'sleepy' && m.mood !== 'loaf') return m.mood
    if (factoryOn) return 'night'
    if (preset !== 'solo') return 'conductor'
    if (prompt.trim()) return 'coding'
    return m.mood
  })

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
        if (dev === d) blueprints = bps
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
    box.style.height = `${Math.min(box.scrollHeight, 180)}px`
  })

  const designCodeTpl = templates.find((t) => t.id === 'design-code') ?? templates[0]
  const activeBlueprint = $derived(preset.startsWith('bp:') ? blueprints.find((b) => `bp:${b.id}` === preset) : undefined)

  function squadMembers(): { members: Member[]; blueprint?: string } | null {
    if (preset === 'design-code') return { members: fromTemplate(designCodeTpl) }
    if (activeBlueprint) return { members: activeBlueprint.team.members.map((x) => ({ ...x })), blueprint: activeBlueprint.name }
    return null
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
          kind === 'claude' || kind === 'agy'
            ? mode || (factory ? (wt && kind === 'claude' ? 'accept-edits' : 'accept-edits') : undefined)
            : undefined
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
  <Cat mood={heroMood} size={app.devices.length ? 116 : 168} />
  {#if inApp && app.devices.length === 0}
    <span class="wordmark">tofu</span>
    {#if app.localError}
      <p class="error">{app.localError}</p>
      <button class="btn primary" onclick={() => app.connectLocal()}>Try again</button>
    {:else}
      <p class="muted">Waking up…</p>
    {/if}
  {:else if onPhone && app.devices.length === 0}
    <span class="wordmark">tofu</span>
    <h1 class="title">Pair this phone</h1>
    <p class="muted">On your computer, open Tofu → Settings → Pair another device, and scan the code. Tailscale must be on.</p>
    <ScanButton big />
    <form class="pair-form" onsubmit={(e) => (e.preventDefault(), add())}>
      <input class="field" placeholder="…or paste the link here" bind:value={link} />
    </form>
    {#if error}<p class="error">{error}</p>{/if}
  {:else if app.devices.length === 0}
    <span class="wordmark">tofu</span>
    <h1 class="title">Pair this browser</h1>
    <p class="muted">Run <code>tofu pair</code> on your computer and open the link it prints.</p>
    <form class="pair-form" onsubmit={(e) => (e.preventDefault(), add())}>
      <input class="field" placeholder="…or paste the link here" bind:value={link} />
    </form>
    {#if error}<p class="error">{error}</p>{/if}
  {:else}
    {#if m.open}
      <button class="line link" onclick={() => (app.route = { name: 'session', ...m.open! })}>{m.line} →</button>
    {:else}
      <p class="line">{m.line}</p>
    {/if}

    <div class="quick">
      <div class="presets" role="tablist" aria-label="Start mode">
        <button class="preset" class:on={preset === 'solo'} onclick={() => (preset = 'solo')}>
          <Icon name="message-circle" size={14} />Solo
        </button>
        {#if hasSquadAgents}
          <button
            class="preset"
            class:on={preset === 'design-code'}
            title="Balanced for $20+$20 plans: Claude Sonnet designs & reviews, Gemini Neon codes"
            onclick={() => (preset = 'design-code')}
          >
            <Icon name="network" size={14} />Design + Code
          </button>
        {/if}
        {#each blueprints.slice(0, 3) as bp (bp.id)}
          <button class="preset" class:on={preset === `bp:${bp.id}`} onclick={() => (preset = `bp:${bp.id}`)}>
            <Icon name="network" size={13} />{bp.name}
          </button>
        {/each}
        <button
          class="preset factory-pill"
          class:on={factoryOn}
          title="Overnight Factory mode: isolated worktree, Verification Gate, Quiet Night, and Sleep Safe quota caps"
          onclick={() => (factoryOn = !factoryOn)}
        >
          <Icon name={factoryOn ? 'moon' : 'zap'} size={13} />{factoryOn ? 'Factory (Night)' : 'Co-Pilot'}
        </button>
        <button class="preset ghost" title="Full New Session & Team Editor" onclick={openCustom}>
          <Icon name="settings" size={13} />Custom…
        </button>
      </div>

      {#if factoryOn}
        <div class="factory-bar">
          <input
            class="pill f-verify mono"
            placeholder="Verify cmd (e.g. pnpm test or go test ./...)"
            bind:value={verifyCmd}
          />
          <button
            type="button"
            class="pill toggle"
            class:on={quietNight}
            title="Suppress intermediate alerts; send 1 morning summary when done or capped"
            onclick={() => (quietNight = !quietNight)}
          >
            <Icon name="moon" size={12} />Quiet night
          </button>
          <label class="cap-field" title="Sleep Safe 5h quota cap for Claude agents (%)">
            <span class="muted small">Claude ≤</span>
            <input class="cap-in mono" type="number" min="0" max="100" bind:value={claudeCap} />%
          </label>
          <label class="cap-field" title="Sleep Safe 5h quota cap for Antigravity/Neon agents (%)">
            <span class="muted small">Neon ≤</span>
            <input class="cap-in mono" type="number" min="0" max="100" bind:value={agyCap} />%
          </label>
        </div>
      {/if}

      <form class="composer" onsubmit={(e) => (e.preventDefault(), quickStart())}>
        <textarea
          bind:this={box}
          bind:value={prompt}
          rows="2"
          placeholder={preset === 'solo'
            ? 'What are we working on? (Enter to start, or leave empty to open chat)'
            : 'Describe the goal for the squad (or leave empty so the lead asks you)…'}
          disabled={busy || !dev || dev.online === false}
          onkeydown={onPromptKey}
        ></textarea>

        <div class="bar">
          <div class="pills">
            {#if app.devices.length > 1}
              <select class="pill" title="Device" bind:value={deviceURL}>
                {#each app.devices as d (d.url)}
                  <option value={d.url} disabled={d.online === false}>{d.name || d.url}</option>
                {/each}
              </select>
            {/if}

            <select class="pill proj" title="Project" bind:value={projectID} disabled={!projects.length}>
              {#if !projects.length}
                <option value="">Loading projects…</option>
              {:else}
                {#each projects as p (p.id)}
                  <option value={p.id}>{p.name}</option>
                {/each}
              {/if}
            </select>

            {#if preset === 'solo'}
              <select class="pill" title="Agent" bind:value={kind} disabled={!available.length}>
                {#each available as k (k)}
                  <option value={k}>{kindLabel[k] ?? k}</option>
                {/each}
              </select>

              {#if kind && kind !== 'shell' && kind !== 'opencode'}
                {#if choices.length}
                  <select class="pill" title="Model" value={at.choice?.key ?? model} onchange={pickModel}>
                    <option value="">Default model</option>
                    {#each choices as c (c.key)}
                      <option value={c.key}>{c.name}</option>
                    {/each}
                  </select>
                {/if}
                {#if levels.length}
                  <select class="pill" title="Effort" value={at.fixed ?? effort} onchange={pickEffort}>
                    {#if !at.fixed}<option value="">Effort</option>{/if}
                    {#each levels as lv (lv)}
                      <option value={lv}>{lv}</option>
                    {/each}
                  </select>
                {/if}
                {#if modeList.length}
                  <select class="pill" title="Permissions" bind:value={mode}>
                    {#each modeList as md (md.id)}
                      <option value={md.id}>{md.name}</option>
                    {/each}
                  </select>
                {/if}
              {/if}

              {#if isGit && kind !== 'shell'}
                <button
                  type="button"
                  class="pill toggle"
                  class:on={useWorktree}
                  title="Start in an isolated git worktree branch"
                  onclick={() => (useWorktree = !useWorktree)}
                >
                  <Icon name="git-branch" size={12} />Worktree
                </button>
              {/if}
            {:else}
              {@const sq = squadMembers()}
              {#if sq}
                <span class="squad-meta muted small">
                  {#each sq.members as mem, idx (mem.role)}
                    {#if idx > 0} · {/if}<AgentIcon kind={mem.kind} size={12} /> {mem.role}
                  {/each}
                </span>
              {/if}
              <button
                type="button"
                class="pill toggle"
                class:on={planFirst}
                title="Lead asks clarifying questions and gets your OK before delegating"
                onclick={() => (planFirst = !planFirst)}
              >
                <Icon name="list-checks" size={12} />Plan first
              </button>
            {/if}
          </div>

          <button
            class="go"
            type="submit"
            title={preset === 'solo' ? 'Start session (Enter)' : 'Start squad (Enter)'}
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
    padding: 24px 18px 32px;
    text-align: center;
  }
  .wordmark {
    margin-top: -6px;
    font-size: 34px;
    font-weight: 850;
    letter-spacing: -0.03em;
  }
  .line {
    margin: 0;
    font-size: 16px;
    font-weight: 700;
    color: var(--fg-soft);
  }
  .link {
    border: 0;
    background: none;
    padding: 4px 10px;
    border-radius: 999px;
    color: var(--fg);
  }
  .link:hover {
    background: var(--bg-hover);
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
  .quick {
    width: min(680px, 100%);
    display: flex;
    flex-direction: column;
    gap: 8px;
    margin-top: 4px;
    text-align: left;
  }
  .presets {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
    padding: 0 2px;
  }
  .preset {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    height: 30px;
    padding: 0 11px;
    border-radius: 999px;
    border: 1px solid var(--line);
    background: var(--bg-raise);
    color: var(--fg-soft);
    font-size: 12.5px;
    font-weight: 700;
  }
  .preset:hover {
    background: var(--bg-hover);
    color: var(--fg);
  }
  .preset.on {
    border-color: var(--ink);
    background: var(--ink);
    color: var(--bg);
  }
  .preset.ghost {
    margin-left: auto;
    background: transparent;
    border-style: dashed;
  }
  .preset.factory-pill.on {
    border-color: var(--amber);
    background: color-mix(in srgb, var(--amber) 20%, var(--bg-raise));
    color: var(--fg);
  }
  .factory-bar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
    padding: 7px 10px;
    border-radius: 12px;
    border: 1px dashed var(--amber);
    background: color-mix(in srgb, var(--amber) 7%, var(--bg-raise));
  }
  .f-verify {
    flex: 1 1 200px;
    max-width: none;
  }
  .cap-field {
    display: inline-flex;
    align-items: center;
    gap: 3px;
    font-size: 11.5px;
    font-weight: 700;
  }
  .cap-in {
    width: 44px;
    height: 24px;
    padding: 0 4px;
    border-radius: 6px;
    border: 1px solid var(--line);
    background: var(--bg);
    color: var(--fg);
    font-size: 11.5px;
    text-align: center;
  }
  .composer {
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding: 12px 12px 10px 14px;
    border-radius: var(--r-lg);
    background: var(--bg-raise);
    border: var(--stroke) solid var(--line);
    box-shadow: var(--shadow);
  }
  .composer:focus-within {
    border-color: var(--ink);
  }
  .composer textarea {
    width: 100%;
    border: 0;
    background: none;
    resize: none;
    outline: none;
    color: var(--fg);
    font-size: 15px;
    line-height: 1.45;
    min-height: 44px;
    max-height: 180px;
    padding: 0;
  }
  .bar {
    display: flex;
    align-items: flex-end;
    gap: 8px;
    padding-top: 6px;
    border-top: 1px solid var(--line);
  }
  .pills {
    flex: 1;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 5px;
    min-width: 0;
  }
  .pill {
    height: 28px;
    padding: 0 8px;
    border-radius: 8px;
    border: 1px solid var(--line);
    background: var(--bg);
    color: var(--fg-soft);
    font-size: 12px;
    font-weight: 700;
    max-width: 155px;
    outline: none;
  }
  .pill.proj {
    color: var(--fg);
    max-width: 170px;
  }
  .pill:hover:not(:disabled),
  .pill:focus {
    border-color: var(--ink);
    color: var(--fg);
  }
  .pill.toggle {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    cursor: pointer;
  }
  .pill.toggle.on {
    border-color: var(--ink);
    background: var(--accent-soft);
    color: var(--fg);
  }
  .squad-meta {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    padding: 0 4px;
    font-weight: 700;
  }
  .go {
    flex: none;
    width: 34px;
    height: 34px;
    border-radius: 999px;
    border: 0;
    background: var(--ink);
    color: var(--bg);
    display: grid;
    place-items: center;
  }
  .go:disabled {
    opacity: 0.35;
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
</style>
