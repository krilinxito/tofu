<script lang="ts">
  import { tick, untrack } from 'svelte'
  import { app, type Dev } from '../state.svelte'
  import { blueprintRunnable } from '../composer'
  import { choiceOf, groupModels, idFor } from '../efforts'
  import {
    ACCEPT_ATTACHMENTS,
    composeWithImages,
    extractAttachments,
    formatFileSize,
    isSupportedAttachment,
    MAX_ATTACHMENT_BYTES,
    shouldInterceptAttachmentPaste,
  } from '../images'
  import {
    activeMention,
    buildAgentMentions,
    extractAllMentions,
    filterAgentMentions,
    formatMentionSpec,
    insertMention,
    type AgentMentionOption,
    type ParsedMention,
  } from '../mentions'
  import { efforts, modelsLoading, modelsOf, modesFor } from '../models.svelte'
  import { allRolePresets } from '../roles'
  import { kindLabel } from '../sessions'
  import { brief, fromTemplate, ORCHESTRATOR, roleSlug, teamProblem, templates, withBriefs } from '../team'
  import { factoryDirective } from '../factory'
  import { parsePct } from '../usage'
  import type { Blueprint, FactoryConfig, LimitsPatch, Member, Project, RoleFile } from '../types'
  import AgentIcon from './AgentIcon.svelte'
  import Icon from './Icon.svelte'
  import Loading from './Loading.svelte'
  import ProjectDialog from './ProjectDialog.svelte'
  import TeamEditor from './TeamEditor.svelte'

  // Chat-First New Session modal (v0.32, ADR 0040):
  // Single compact top row with direct native selects (Project + New, Device if >1,
  // installed Agent, live-detected Model, inline tune bar for Effort/Permissions/Worktree,
  // and Night/Factory toggle), hero natural-language composer with attachments and
  // installed-only @mentions, primary Start button, and discreet Advanced disclosure.

  const preset = untrack(() => app.newIn)
  const initialOrchestra = preset?.mode === 'orchestra' && !!preset?.team

  let deviceURL = $state(
    (preset && app.dev(preset.device)?.url) || (app.devices.find((d) => d.online)?.url ?? app.devices[0]?.url ?? ''),
  )
  let projectID = $state('')
  let kind = $state(preset?.agents?.[0]?.kind ?? '')
  let model = $state(preset?.agents?.[0]?.model ?? '')
  let effort = $state(preset?.agents?.[0]?.effort ?? '')
  let permMode = $state('')
  let useWorktree = $state(false)

  let factoryOn = $state(false)
  let sessionCap = $state('')
  let weekCap = $state('')
  const limits = $derived.by(() => {
    const out: LimitsPatch = {}
    const own = parsePct(sessionCap)
    const week = parsePct(weekCap)
    if (own) out.session_stop_pct = own
    if (week !== null) out.account_week_stop_pct = week
    return Object.keys(out).length ? out : undefined
  })
  let factoryMode = $state<'bypass' | 'auto' | 'accept-edits'>('bypass')
  let verifyCmd = $state('')
  let quietNight = $state(true)
  let claudeCap = $state(65)
  let agyCap = $state(80)

  let prompt = $state('')
  let stagedFiles = $state<File[]>([])
  let dragOver = $state(false)

  // Inline tune drawer (Effort / Permissions / Worktree) & discreet Advanced disclosure
  let showTune = $state(false)
  let advancedOpen = $state(initialOrchestra)
  let useCustomTeam = $state(initialOrchestra)
  let selectedBlueprint = $state(preset?.team?.blueprint ?? '')
  let members = $state<Member[]>(preset?.team ? preset.team.members.map((m) => ({ ...m })) : [])
  let claudeAuto = $state(!!preset?.team?.claude_auto)
  let maxReviewLoops = $state<number | undefined>(preset?.team?.max_review_loops)

  let projects = $state<Project[] | null>(null)
  let blueprints = $state<Blueprint[]>([])
  let roleFiles = $state<RoleFile[]>([])
  let busy = $state(false)
  let error = $state('')
  let newProject = $state(false)

  let box = $state<HTMLTextAreaElement>()
  let fileInput = $state<HTMLInputElement>()
  let mentionPalEl = $state<HTMLDivElement>()
  let promptCursor = $state(0)
  let mentionIdx = $state(0)
  let mentionDismissed = $state(false)

  const touch = typeof matchMedia === 'function' && matchMedia('(pointer: coarse)').matches
  const dev = $derived(app.dev(deviceURL))
  const available = $derived(dev?.info?.agents ?? [])
  const selectedProject = $derived(projects?.find((p) => p.id === projectID))
  const isGit = $derived(selectedProject ? selectedProject.vcs === 'git' : false)

  const runnableBlueprints = $derived(
    blueprints.filter((bp) => blueprintRunnable(bp, available, dev?.info?.name ?? dev?.name, dev?.info?.tags)),
  )

  const models = $derived(dev && kind ? modelsOf(dev.api, dev.url, kind) : [])
  const loadingModels = $derived(dev && kind ? modelsLoading(dev.url, kind) : false)
  const choices = $derived(groupModels(models))
  const at = $derived(choiceOf(choices, model || undefined))
  const levels = $derived(at.choice?.efforts.length ? at.choice.efforts : (efforts[kind] ?? []))
  const modeList = $derived(modesFor(kind))
  const hasTuneOptions = $derived(
    kind !== 'shell' && (levels.length > 0 || modeList.length > 0 || isGit || kind === 'codex'),
  )
  const hasCustomTune = $derived(!!(effort || permMode || (isGit && useWorktree)))

  // Warm the model cache for all installed coding CLIs so switching agents is instant.
  $effect(() => {
    const d = dev
    const a = available
    if (!d || d.online === false) return
    untrack(() => {
      for (const k of a) {
        if (k && k !== 'shell') modelsOf(d.api, d.url, k)
      }
    })
  })

  $effect(() => {
    if (effort && (at.fixed || !(efforts[kind] ?? []).includes(effort))) effort = ''
    if (permMode && !modeList.some((x) => x.id === permMode)) permMode = ''
  })

  // Auto-focus hero textarea on open.
  $effect(() => {
    const el = box
    if (el) {
      tick().then(() => el.focus())
    }
  })

  // Auto-grow textarea.
  $effect(() => {
    void prompt
    if (!box) return
    box.style.height = 'auto'
    box.style.height = `${Math.max(112, Math.min(box.scrollHeight, 260))}px`
  })

  // Load projects and device blueprints when device changes.
  $effect(() => {
    const d = dev
    const online = d?.online
    void app.wake
    projects = null
    blueprints = []
    error = ''
    if (!d || online === false) return
    untrack(() => app.loadProjects(d, true))
      .then((ps) => {
        if (dev !== d) return
        projects = ps.filter((p) => !p.archived || (preset?.device === d.url && preset.project === p.id))
        projectID = defaultProject(d, projects)
      })
      .catch((e) => {
        if (dev === d) error = e instanceof Error ? e.message : String(e)
      })
    d.api
      .blueprints()
      .then((bps) => {
        if (dev === d) blueprints = bps
      })
      .catch(() => {})
  })

  // Load project roles for @mentions.
  $effect(() => {
    const d = dev
    const p = projectID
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

  // Keep selected agent valid against actually installed CLIs.
  $effect(() => {
    const a = available
    untrack(() => {
      if (!a.length) return
      if (!kind || !a.includes(kind)) {
        kind = a.includes('claude') ? 'claude' : a[0]
        model = ''
        effort = ''
        permMode = ''
      }
    })
  })

  const mentions = $derived(
    buildAgentMentions({
      roleFiles,
      presets: allRolePresets(),
      availableKinds: available,
    }),
  )
  const mentionSpan = $derived(!mentionDismissed ? activeMention(prompt, promptCursor) : null)
  const mentionMatches = $derived(mentionSpan ? filterAgentMentions(mentions, mentionSpan.query, 6) : [])
  const mentionedAgents = $derived(extractAllMentions(prompt, mentions))

  $effect(() => {
    void mentionIdx
    void mentionMatches.length
    mentionPalEl?.querySelector<HTMLElement>('.mp-row.sel')?.scrollIntoView({ block: 'nearest' })
  })

  const isLocalRole = (m: Member) => {
    if (!m.device || !dev) return true
    const t = m.device.toLowerCase()
    if (dev.name?.toLowerCase() === t || dev.info?.name?.toLowerCase() === t) return true
    return (dev.info?.tags ?? []).some((tag) => tag.toLowerCase() === t)
  }

  const teamMissing = $derived(
    useCustomTeam ? members.filter((m) => isLocalRole(m) && !available.includes(m.kind)).map((m) => m.kind) : [],
  )

  const problem = $derived.by(() => {
    if (useCustomTeam) {
      if (teamMissing.length) return `This device has no ${kindLabel[teamMissing[0]] ?? teamMissing[0]}.`
      if (!isGit && members.some((m) => m.worktree)) return 'Turn off worktree or initialize git first.'
      return teamProblem(members)
    }
    if (!kind) return 'No installed agent available.'
    return ''
  })

  function defaultProject(d: Dev, ps: Project[]): string {
    if (preset?.device === d.url && ps.some((p) => p.id === preset.project)) return preset.project
    const recent = [...d.sessions].sort((a, b) => b.updated_at - a.updated_at)[0]?.project
    if (recent && ps.some((p) => p.id === recent)) return recent
    return ps.find((p) => p.id !== 'scratch')?.id ?? ps[0]?.id ?? ''
  }

  function pickKind(next: string) {
    if (next === kind) return
    kind = next
    model = ''
    effort = ''
    permMode = ''
  }

  function pickModel(e: Event & { currentTarget: HTMLSelectElement }) {
    const key = e.currentTarget.value
    if (!key) {
      model = ''
      return
    }
    const c = choices.find((x) => x.key === key)
    model = c ? (idFor(c, at.fixed ?? (effort || undefined)) ?? '') : key
    if (c?.efforts.length) effort = ''
  }

  function pickEffort(e: Event & { currentTarget: HTMLSelectElement }) {
    const lv = e.currentTarget.value
    if (at.fixed && at.choice) {
      if (lv) model = idFor(at.choice, lv) ?? model
    } else {
      effort = lv
    }
  }

  function applyBlueprint(bpId: string) {
    if (!bpId) {
      useCustomTeam = false
      selectedBlueprint = ''
      members = []
      return
    }
    const bp = runnableBlueprints.find((b) => b.id === bpId)
    if (!bp) return
    useCustomTeam = true
    selectedBlueprint = bp.name
    members = bp.team.members.map((m) => ({ ...m }))
    claudeAuto = !!bp.team.claude_auto
    maxReviewLoops = bp.team.max_review_loops
  }

  function enableManualTeam() {
    if (useCustomTeam) {
      useCustomTeam = false
      selectedBlueprint = ''
      return
    }
    useCustomTeam = true
    if (members.length < 2) {
      const hasBoth = available.includes('claude') && available.includes('agy')
      const tpl = (hasBoth ? templates.find((t) => t.id === 'design-code') : null) ?? templates[0]
      const base = fromTemplate(tpl)
      const fallbackKind = available.includes('claude') ? 'claude' : (available.find((k) => k !== 'shell') ?? 'claude')
      members = base.map((m) => ({
        ...m,
        kind: available.includes(m.kind) ? m.kind : fallbackKind,
        model: available.includes(m.kind) ? m.model : undefined,
      }))
    }
  }

  function addFiles(list: File[]) {
    const next = [...stagedFiles]
    const seen = new Set(next.map((f) => `${f.name}:${f.size}`))
    for (const f of list) {
      if (!isSupportedAttachment(f)) {
        error = `Unsupported file type: ${f.name}`
        continue
      }
      if (f.size > MAX_ATTACHMENT_BYTES) {
        error = `${f.name} is larger than 25 MB.`
        continue
      }
      const key = `${f.name}:${f.size}`
      if (!seen.has(key)) {
        seen.add(key)
        next.push(f)
      }
    }
    stagedFiles = next
  }

  function removeFile(idx: number) {
    stagedFiles = stagedFiles.filter((_, i) => i !== idx)
  }

  function onPaste(e: ClipboardEvent) {
    if (!shouldInterceptAttachmentPaste(e.clipboardData)) return
    e.preventDefault()
    addFiles(extractAttachments(e.clipboardData))
  }

  function onDrop(e: DragEvent) {
    dragOver = false
    if (!e.dataTransfer) return
    const files = extractAttachments(e.dataTransfer)
    if (files.length > 0) {
      e.preventDefault()
      addFiles(files)
    }
  }

  function onPromptInput() {
    mentionDismissed = false
    promptCursor = box?.selectionStart ?? prompt.length
    mentionIdx = 0
  }

  function onPromptCursor(e?: Event) {
    if (
      e instanceof KeyboardEvent &&
      (e.key === 'ArrowDown' || e.key === 'ArrowUp' || e.key === 'Escape' || e.key === 'Enter' || e.key === 'Tab')
    ) {
      return
    }
    const next = box?.selectionStart ?? prompt.length
    if (next !== promptCursor) {
      mentionDismissed = false
      promptCursor = next
      mentionIdx = 0
    }
  }

  async function pickMention(opt: AgentMentionOption) {
    if (!mentionSpan) return
    const res = insertMention(prompt, mentionSpan, opt.handle)
    prompt = res.text
    promptCursor = res.cursor
    mentionDismissed = true
    await tick()
    if (box) {
      box.focus()
      box.selectionStart = box.selectionEnd = res.cursor
    }
  }

  function membersFromMentions(list: ParsedMention[]): Member[] {
    const used = new Set<string>([ORCHESTRATOR])
    return list.map((opt, idx) => {
      let role = ORCHESTRATOR
      if (idx > 0) {
        const base = roleSlug(opt.saveAsRole || opt.role || opt.handle) || `worker-${idx}`
        role = base
        let n = 2
        while (used.has(role)) role = `${base}-${n++}`
        used.add(role)
      }
      return {
        role,
        kind: opt.kind,
        model: opt.model,
        effort: opt.effort,
        mode: opt.mode,
        max: opt.max,
        stop_pct: opt.stopPct,
        owns: opt.owns,
        skills: opt.skills,
        worktree: idx > 0 && isGit ? opt.worktree : undefined,
        fresh: idx > 0 ? opt.fresh : undefined,
        native_agent: opt.native_agent,
        note: opt.note || opt.detail,
        context: opt.context,
      }
    })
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

  function modeForFactory(k: string): string | undefined {
    if (k === 'codex') return factoryMode === 'accept-edits' ? 'auto' : factoryMode
    if (k === 'claude' || k === 'agy') return factoryMode
    return undefined
  }

  async function start() {
    if (!dev || !projectID || problem || busy || dev.online === false) return
    busy = true
    error = ''
    try {
      const uploadedMentions: string[] = []
      for (const f of stagedFiles) {
        const res = await dev.api.uploadProjectAttachment(projectID, f)
        uploadedMentions.push(res.mention)
      }
      const composedPrompt = composeWithImages(prompt, uploadedMentions)

      const factory: FactoryConfig | undefined = factoryOn
        ? {
            enabled: true,
            verify_cmd: verifyCmd.trim() || undefined,
            max_attempts: 3,
            quiet_night: quietNight,
            claude_cap_pct: Math.max(0, Math.min(100, Number(claudeCap) || 0)) || undefined,
            agy_cap_pct: Math.max(0, Math.min(100, Number(agyCap) || 0)) || undefined,
          }
        : undefined

      const mentionSquad = !useCustomTeam && mentionedAgents.length >= 2 ? membersFromMentions(mentionedAgents) : null
      let session

      const modeForKind = (k: string, chosen: string): string | undefined => {
        if (!chosen) return undefined
        if (k === 'codex') return chosen === 'accept-edits' ? 'auto' : chosen
        if (k === 'claude' || k === 'agy') return chosen
        return undefined
      }

      if (useCustomTeam || mentionSquad) {
        const rawMembers = useCustomTeam ? members : mentionSquad!
        const inherited = factoryOn ? factoryMode : permMode
        const effectiveMembers = inherited
          ? rawMembers.map((m) => ({
              ...m,
              mode: m.mode || modeForKind(m.kind, inherited),
            }))
          : rawMembers
        const effectiveTeam = withBriefs(
          {
            members: effectiveMembers,
            claude_auto: factoryOn || permMode === 'bypass' || claudeAuto || undefined,
            blueprint: selectedBlueprint || undefined,
            max_review_loops: maxReviewLoops,
          },
          isGit,
        )
        const goal = factoryDirective(composedPrompt, factory)
        ;({ session } = await dev.api.createSession({
          project: projectID,
          team: effectiveTeam,
          task: brief(goal, effectiveTeam, isGit),
          factory,
          limits,
        }))
      } else {
        const soloHit = mentionedAgents.length === 1 ? mentionedAgents[0] : null
        const effKind = soloHit?.kind || kind
        const effModel = soloHit?.model || (effKind === kind ? model : '')
        const effEffort = soloHit?.effort || (effKind === kind ? effort : '')
        const effMode =
          effKind === 'claude' || effKind === 'agy' || effKind === 'codex'
            ? soloHit?.mode || (factoryOn ? modeForFactory(effKind) : modeForKind(effKind, permMode)) || undefined
            : undefined
        const wt =
          (useWorktree || factoryOn || soloHit?.worktree) && isGit && effKind !== 'shell'
            ? makeWorktreeSlug(prompt || 'work')
            : undefined
        const taskText = effKind === 'shell' ? undefined : factoryDirective(composedPrompt, factory) || undefined
        ;({ session } = await dev.api.createSession({
          project: projectID,
          agent: effKind,
          model: effKind === 'shell' ? undefined : effModel || undefined,
          effort: effKind === 'shell' || effKind === 'opencode' ? undefined : effEffort || undefined,
          mode: effMode,
          worktree: wt,
          task: taskText,
          factory,
          limits,
        }))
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

  function onPromptKey(e: KeyboardEvent) {
    if (mentionSpan && mentionMatches.length) {
      if (e.key === 'ArrowDown') {
        e.preventDefault()
        mentionIdx = (mentionIdx + 1) % mentionMatches.length
        return
      }
      if (e.key === 'ArrowUp') {
        e.preventDefault()
        mentionIdx = (mentionIdx - 1 + mentionMatches.length) % mentionMatches.length
        return
      }
      if (e.key === 'Tab' || (e.key === 'Enter' && !e.shiftKey && !e.isComposing && !touch)) {
        e.preventDefault()
        pickMention(mentionMatches[mentionIdx] ?? mentionMatches[0])
        return
      }
      if (e.key === 'Escape') {
        e.preventDefault()
        mentionDismissed = true
        return
      }
    }
    if (e.key === 'Enter' && !e.shiftKey && !e.isComposing && !touch) {
      e.preventDefault()
      start()
    }
  }

  function onWindowKey(e: KeyboardEvent) {
    if (e.defaultPrevented) return
    if (e.key === 'Escape' && !newProject) {
      app.sheet = null
    }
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
    app.notify(`Local git ready on ${result.branch}: ${result.committed_files} file(s) versioned`, 'happy')
  }
</script>

<svelte:window onkeydown={onWindowKey} />

<div class="scrim" role="presentation" onclick={() => (app.sheet = null)}></div>
<div
  class="sheet surface"
  class:wide={advancedOpen && useCustomTeam}
  role="dialog"
  aria-label="New session"
>
  <header>
    <h2 class="title">New session</h2>
    <button type="button" class="btn icon" title="Close" onclick={() => (app.sheet = null)}>
      <Icon name="x" size={16} />
    </button>
  </header>

  <div class="body scroll">
    <!-- Single compact top row: Project, Device (>1), Agent, live-detected Model, Tune, Factory -->
    <div class="top-row">
      <div class="proj-group">
        {#if !projects}
          {#if dev?.online === false}
            <span class="muted small">Device offline</span>
          {:else}
            <Loading size={20} />
          {/if}
        {:else}
          <select class="ctl strong" aria-label="Project" bind:value={projectID} disabled={!projects.length}>
            {#if !projects.length}
              <option value="">No projects</option>
            {:else}
              {#each projects as p (p.id)}
                <option value={p.id}>{p.name}</option>
              {/each}
            {/if}
          </select>
        {/if}
        <button
          type="button"
          class="ctl icon-btn"
          title="New project"
          aria-label="New project"
          disabled={!dev || dev.online === false}
          onclick={() => (newProject = true)}
        >
          <Icon name="plus" size={14} />
        </button>
      </div>

      {#if app.devices.length > 1}
        <select class="ctl" aria-label="Device" bind:value={deviceURL}>
          {#each app.devices as d (d.url)}
            <option value={d.url} disabled={d.online === false}>{d.name || d.url}</option>
          {/each}
        </select>
      {/if}

      <!-- Direct installed-CLI picker -->
      <div class="agent-select-wrap">
        {#if kind}<span class="agent-ico"><AgentIcon {kind} size={14} /></span>{/if}
        <select
          class="ctl strong agent-select"
          aria-label="Agent"
          value={kind}
          disabled={!available.length}
          onchange={(e) => pickKind(e.currentTarget.value)}
        >
          {#each available as k (k)}
            <option value={k}>{kindLabel[k] ?? k}</option>
          {/each}
        </select>
      </div>

      <!-- Direct live-detected Model picker (native select: never clipped) -->
      {#if kind && kind !== 'shell' && kind !== 'codex'}
        <select
          class="ctl model-select"
          aria-label="Model"
          value={at.choice?.key ?? model}
          disabled={loadingModels && !choices.length}
          onchange={pickModel}
        >
          {#if loadingModels && !choices.length}
            <option value="">Detecting models…</option>
          {:else}
            <option value="">Default model</option>
            {#if model && !at.choice}
              <option value={model}>{model}</option>
            {/if}
            {#each choices as c (c.key)}
              <option value={c.key}>{c.name}</option>
            {/each}
          {/if}
        </select>
      {/if}

      {#if hasTuneOptions}
        <button
          type="button"
          class="ctl icon-btn"
          class:on={showTune || hasCustomTune}
          title="Effort, permissions and worktree"
          aria-label="Effort, permissions and worktree"
          aria-expanded={showTune}
          onclick={() => (showTune = !showTune)}
        >
          <Icon name="settings" size={14} />
        </button>
      {/if}

      <button
        type="button"
        class="ctl factory-btn"
        class:on={factoryOn}
        title="Overnight Factory mode with Sleep Safe 5h caps"
        aria-pressed={factoryOn}
        onclick={() => (factoryOn = !factoryOn)}
      >
        <Icon name="moon" size={13} />
        <span>Factory</span>
      </button>
    </div>

    <!-- Inline Effort / Permissions / Worktree bar (zero overlays, zero clipping) -->
    {#if showTune && hasTuneOptions}
      <div class="tune-row">
        {#if kind === 'codex'}
          <input class="ctl codex-model" placeholder="Model (e.g. gpt-5-codex)" bind:value={model} />
        {/if}
        {#if levels.length}
          <select class="ctl" aria-label="Effort" value={at.fixed ?? effort} onchange={pickEffort}>
            {#if !at.fixed}<option value="">Default effort</option>{/if}
            {#each levels as lv (lv)}
              <option value={lv}>Effort: {lv}</option>
            {/each}
          </select>
        {/if}
        {#if modeList.length}
          <select class="ctl" aria-label="Permissions" bind:value={permMode}>
            {#each modeList as md (md.id)}
              <option value={md.id}>{md.name}</option>
            {/each}
          </select>
        {/if}
        {#if isGit && kind !== 'shell'}
          <label class="pop-chk">
            <input type="checkbox" bind:checked={useWorktree} />
            <span>Isolated git worktree</span>
          </label>
        {/if}
      </div>
    {/if}

    <!-- Hero natural-language composer -->
    <div
      class="composer"
      class:drag={dragOver}
      role="region"
      aria-label="Prompt composer"
      ondragover={(e) => {
        e.preventDefault()
        dragOver = true
      }}
      ondragleave={() => (dragOver = false)}
      ondrop={onDrop}
    >
      {#if mentionSpan && mentionMatches.length}
        <div bind:this={mentionPalEl} class="mention-pal surface" role="listbox" aria-label="Mention agents or roles">
          {#each mentionMatches as opt, idx (opt.handle)}
            {@const spec = formatMentionSpec(opt)}
            <button
              type="button"
              class="mp-row"
              class:sel={idx === mentionIdx}
              onpointerdown={(e) => e.preventDefault()}
              onclick={() => pickMention(opt)}
            >
              <AgentIcon kind={opt.kind} size={13} />
              <span class="mono mp-handle">{opt.label}</span>
              <span class="muted small mp-detail">{opt.detail}</span>
              {#if spec}<span class="mono muted mp-spec">{spec}</span>{/if}
            </button>
          {/each}
        </div>
      {/if}

      <textarea
        bind:this={box}
        bind:value={prompt}
        rows="4"
        disabled={busy || !dev || dev.online === false || (kind === 'shell' && !useCustomTeam)}
        placeholder={factoryOn
          ? 'Describe the batch to run overnight…'
          : kind === 'shell' && !useCustomTeam
            ? 'Shell opens directly in the terminal.'
            : 'Describe what you want to build, plan, or delegate…'}
        onkeydown={onPromptKey}
        oninput={onPromptInput}
        onclick={onPromptCursor}
        onkeyup={onPromptCursor}
        onpaste={onPaste}
      ></textarea>

      {#if mentionedAgents.length > 0 && !useCustomTeam}
        <div class="mention-line">
          <span class="muted small">{mentionedAgents.length >= 2 ? 'Mentions' : 'Target'}</span>
          {#each mentionedAgents as ma, idx (ma.handle)}
            <span class="mention-item">
              <AgentIcon kind={ma.kind} size={12} />
              <span class="mono">{ma.label}</span>
              {#if mentionedAgents.length >= 2 && idx === 0}<span class="muted small">(lead)</span>{/if}
            </span>
          {/each}
        </div>
      {/if}

      {#if stagedFiles.length > 0}
        <div class="files-line">
          {#each stagedFiles as f, idx (`${f.name}-${idx}`)}
            <span class="file-item">
              <Icon name="paperclip" size={12} />
              <span class="file-name">{f.name}</span>
              <span class="muted small mono">{formatFileSize(f.size)}</span>
              <button type="button" class="file-rm" title="Remove attachment" onclick={() => removeFile(idx)}>
                <Icon name="x" size={12} />
              </button>
            </span>
          {/each}
        </div>
      {/if}
    </div>

    <!-- Discreet collapsed Advanced / Blueprints disclosure -->
    <div class="adv-wrap">
      <button
        type="button"
        class="adv-toggle"
        aria-expanded={advancedOpen}
        onclick={() => (advancedOpen = !advancedOpen)}
      >
        <Icon name={advancedOpen ? 'chevron-down' : 'chevron-right'} size={13} />
        <span>Advanced</span>
        {#if useCustomTeam && selectedBlueprint}
          <span class="muted small">{selectedBlueprint}</span>
        {:else if useCustomTeam}
          <span class="muted small">Custom org chart ({members.length} roles)</span>
        {:else if factoryOn}
          <span class="muted small">Sleep Safe caps</span>
        {/if}
      </button>

      {#if advancedOpen}
        <div class="adv-body">
          {#if factoryOn}
            <div class="adv-row">
              <label class="adv-field">
                <span class="muted small">Permissions</span>
                <select class="field" bind:value={factoryMode}>
                  <option value="bypass">Turbo (Full Auto)</option>
                  <option value="auto">Auto</option>
                  <option value="accept-edits">Accept edits</option>
                </select>
              </label>
              <label class="adv-field grow">
                <span class="muted small">Verify command</span>
                <input class="field mono" placeholder="e.g. pnpm test" bind:value={verifyCmd} />
              </label>
            </div>
            <div class="adv-row caps">
              {#if available.includes('claude')}
                <label class="cap-in">
                  <span class="muted small" title="Counts everyone using the account, also outside Tofu">Pause at Claude account 5h</span>
                  <input class="field mono num" type="number" min="0" max="100" bind:value={claudeCap} />%
                </label>
              {/if}
              {#if available.includes('agy')}
                <label class="cap-in">
                  <span class="muted small" title="Counts everyone using the account, also outside Tofu">Pause at Agy account 5h</span>
                  <input class="field mono num" type="number" min="0" max="100" bind:value={agyCap} />%
                </label>
              {/if}
              <label class="pop-chk">
                <input type="checkbox" bind:checked={quietNight} />
                <span>Quiet night</span>
              </label>
            </div>
          {/if}

          <div class="adv-row caps">
            <label class="cap-in">
              <span class="muted small" title="All its agents together, on each subscription. Empty: no limit">Stop the session at (its share of 5h)</span>
              <input class="field mono num" inputmode="decimal" placeholder="off" bind:value={sessionCap} />%
            </label>
            <label class="cap-in">
              <span class="muted small" title="Counts everyone using the account, also outside Tofu. Empty: the default in Usage">Stop when the account's week is at</span>
              <input class="field mono num" inputmode="decimal" placeholder="default" bind:value={weekCap} />%
            </label>
          </div>

          <div class="adv-row bp-row">
            {#if runnableBlueprints.length > 0}
              <label class="adv-field grow">
                <span class="muted small">Saved blueprint</span>
                <select
                  class="field"
                  value={runnableBlueprints.find((b) => b.name === selectedBlueprint)?.id ?? ''}
                  onchange={(e) => applyBlueprint(e.currentTarget.value)}
                >
                  <option value="">None (compose naturally in chat)</option>
                  {#each runnableBlueprints as bp (bp.id)}
                    <option value={bp.id}>{bp.name}</option>
                  {/each}
                </select>
              </label>
            {/if}
            <button type="button" class="ctl" class:on={useCustomTeam} onclick={enableManualTeam}>
              <Icon name="network" size={13} />
              <span>{useCustomTeam ? 'Use single chat' : 'Manual org chart'}</span>
            </button>
          </div>

          {#if useCustomTeam && dev}
            {#key dev.url}
              <TeamEditor
                {dev}
                project={projectID}
                {isGit}
                oninitgit={initLocalGit}
                bind:members
                bind:claudeAuto
                bind:blueprint={selectedBlueprint}
                bind:maxReviewLoops
              />
            {/key}
          {/if}
        </div>
      {/if}
    </div>

    {#if error}<p class="error small">{error}</p>{/if}
  </div>

  <footer>
    <input
      bind:this={fileInput}
      type="file"
      accept={ACCEPT_ATTACHMENTS}
      multiple
      hidden
      onchange={(e) => {
        const list = Array.from(e.currentTarget.files ?? [])
        if (list.length) addFiles(list)
        e.currentTarget.value = ''
      }}
    />
    <button
      type="button"
      class="ctl icon-btn"
      title="Attach images, audio, or files"
      aria-label="Attach files"
      disabled={busy || !projectID || !dev || dev.online === false}
      onclick={() => fileInput?.click()}
    >
      <Icon name="paperclip" size={14} />
    </button>
    {#if problem}<span class="muted small why">{problem}</span>{/if}
    <span class="grow"></span>
    <button
      type="button"
      class="btn primary"
      disabled={busy || !projectID || !!problem || !dev || dev.online === false}
      onclick={start}
    >
      {busy ? 'Starting…' : factoryOn ? 'Start Factory' : useCustomTeam ? 'Start team' : 'Start'}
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
    top: 10vh;
    left: 50%;
    transform: translateX(-50%);
    width: min(680px, calc(100vw - 24px));
    max-height: 82vh;
    display: flex;
    flex-direction: column;
  }
  .sheet.wide {
    top: 4vh;
    width: min(980px, calc(100vw - 28px));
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
    padding: 14px 12px 8px 18px;
  }
  h2 {
    margin: 0;
    font-size: 18px;
    font-weight: 700;
  }
  .body {
    padding: 2px 18px 8px;
    display: flex;
    flex-direction: column;
    gap: 10px;
  }
  .top-row {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px;
  }
  .proj-group {
    display: inline-flex;
    align-items: center;
    gap: 4px;
  }
  .ctl {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    height: 32px;
    padding: 0 10px;
    border: 1px solid var(--line);
    border-radius: 6px;
    background: var(--bg-raise);
    color: var(--fg-soft);
    font-size: 12.5px;
    font-weight: 550;
  }
  .ctl:hover:not(:disabled) {
    background: var(--bg-hover);
    color: var(--fg);
  }
  .ctl.strong {
    color: var(--fg);
    font-weight: 600;
  }
  .ctl.on {
    border-color: var(--ink);
    color: var(--fg);
    background: var(--bg-hover);
  }
  .ctl:disabled {
    opacity: 0.45;
    cursor: default;
  }
  .icon-btn {
    width: 32px;
    padding: 0;
    justify-content: center;
  }
  .agent-select-wrap {
    position: relative;
    display: inline-flex;
    align-items: center;
  }
  .agent-ico {
    position: absolute;
    left: 9px;
    display: inline-flex;
    pointer-events: none;
  }
  .agent-select {
    padding-left: 28px;
  }
  .model-select {
    max-width: 210px;
  }
  .factory-btn {
    margin-left: auto;
  }
  .tune-row {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px 10px;
    padding: 8px 10px;
    border-radius: 6px;
    background: var(--bg-side);
  }
  .codex-model {
    min-width: 170px;
    color: var(--fg);
    background: var(--bg);
  }
  .pop-chk {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font-size: 12.5px;
    color: var(--fg-soft);
    cursor: pointer;
  }
  .composer {
    position: relative;
    display: flex;
    flex-direction: column;
    border: 1px solid var(--line-strong, var(--line));
    border-radius: 6px;
    background: var(--bg);
  }
  .composer:focus-within {
    border-color: var(--ink);
  }
  .composer.drag {
    border-color: var(--ink);
    background: var(--bg-hover);
  }
  textarea {
    width: 100%;
    min-height: 112px;
    padding: 12px 14px;
    border: 0;
    background: transparent;
    color: var(--fg);
    font-size: 14px;
    line-height: 1.5;
    resize: none;
    outline: none;
  }
  .mention-pal {
    position: absolute;
    left: 8px;
    right: 8px;
    bottom: calc(100% + 4px);
    z-index: calc(var(--z-sheet, 120) + 4);
    max-height: 220px;
    overflow-y: auto;
    padding: 4px;
    box-shadow: 0 8px 22px #00000020;
  }
  .mp-row {
    width: 100%;
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 6px 8px;
    border: 0;
    border-radius: 4px;
    background: none;
    text-align: left;
    color: var(--fg);
    font-size: 12.5px;
  }
  .mp-row:hover,
  .mp-row.sel {
    background: var(--bg-hover);
  }
  .mp-handle {
    font-weight: 650;
  }
  .mp-detail {
    flex: 1;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .mp-spec {
    font-size: 11.5px;
  }
  .mention-line,
  .files-line {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 8px;
    padding: 6px 12px;
    border-top: 1px solid var(--line);
    font-size: 12px;
  }
  .mention-item,
  .file-item {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    color: var(--fg);
  }
  .file-name {
    max-width: 180px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .file-rm {
    display: inline-flex;
    padding: 2px;
    border: 0;
    background: none;
    color: var(--muted);
  }
  .file-rm:hover {
    color: var(--fg);
  }
  .adv-wrap {
    display: flex;
    flex-direction: column;
    gap: 10px;
  }
  .adv-toggle {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    align-self: flex-start;
    padding: 2px 0;
    border: 0;
    background: none;
    color: var(--fg-soft);
    font-size: 12.5px;
    font-weight: 600;
  }
  .adv-toggle:hover {
    color: var(--fg);
  }
  .adv-body {
    display: flex;
    flex-direction: column;
    gap: 10px;
    padding-top: 6px;
    border-top: 1px solid var(--line);
  }
  .adv-row {
    display: flex;
    align-items: flex-end;
    flex-wrap: wrap;
    gap: 10px;
  }
  .adv-row.caps {
    align-items: center;
  }
  .adv-field {
    display: flex;
    flex-direction: column;
    gap: 4px;
    min-width: 140px;
  }
  .cap-in {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font-size: 12.5px;
  }
  .num {
    width: 72px;
    height: 30px;
    text-align: right;
  }
  .grow {
    flex: 1;
  }
  .small {
    font-size: 12px;
  }
  .why {
    margin-left: 6px;
  }
  .error {
    margin: 0;
    color: var(--red);
  }
  footer {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 10px 18px 16px;
    border-top: 1px solid var(--line);
  }
  footer .btn.primary {
    height: 34px;
    padding: 0 18px;
  }
</style>
