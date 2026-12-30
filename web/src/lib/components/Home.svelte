<script lang="ts">
  import { tick, untrack } from 'svelte'
  import { app } from '../state.svelte'
  import { blueprintRunnable } from '../composer'
  import { homeMood } from '../mood'
  import {
    ACCEPT_ATTACHMENTS,
    composeWithImages,
    extractAttachments,
    formatFileSize,
    isSupportedAttachment,
    MAX_ATTACHMENT_BYTES,
    shouldInterceptAttachmentPaste,
  } from '../images'
  import { pairError, parseLink } from '../pairing'
  import { kindLabel } from '../sessions'
  import { choiceOf, groupModels, idFor } from '../efforts'
  import { efforts, modelsOf, modesFor } from '../models.svelte'
  import { remember } from '../tabs'
  import { ORCHESTRATOR, brief, fromTemplate, roleSlug, templates, withBriefs } from '../team'
  import {
    activeMention,
    applyEffortToOption,
    buildAgentMentions,
    extractAllMentions,
    filterAgentMentions,
    formatMentionSpec,
    insertMention,
    type AgentMentionOption,
    type ParsedMention,
  } from '../mentions'
  import { allRolePresets } from '../roles'
  import type { Blueprint, FactoryConfig, Member, Project, RoleFile } from '../types'
  import AgentIcon from './AgentIcon.svelte'
  import Cat from './Cat.svelte'
  import CatLounge from './CatLounge.svelte'
  import CliBanner from './CliBanner.svelte'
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
  let factoryOn = $state(!!saved.factory)
  let factoryMode = $state<'bypass' | 'auto' | 'accept-edits'>('bypass')
  let showOpts = $state(false)
  let verifyCmd = $state(saved.verifyCmd ?? '')
  let quietNight = $state(saved.quietNight ?? true)
  let claudeCap = $state(saved.claudeCap ?? 65)
  let agyCap = $state(saved.agyCap ?? 80)
  let prompt = $state('')
  let stagedFiles = $state<File[]>([])
  let dragOver = $state(false)
  let busy = $state(false)
  let startError = $state('')
  let projects = $state<Project[]>([])
  let blueprints = $state<Blueprint[]>([])
  let roleFiles = $state<RoleFile[]>([])
  let promptCursor = $state(0)
  let homeMentionIdx = $state(0)
  let homeMentionDismissed = $state(false)
  let box: HTMLTextAreaElement | undefined = $state()
  let fileInput: HTMLInputElement | undefined = $state()
  let mentionPalEl: HTMLDivElement | undefined = $state()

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
  const runnableBlueprints = $derived(
    blueprints.filter((bp) => blueprintRunnable(bp, available, dev?.info?.name ?? dev?.name, dev?.info?.tags)),
  )
  const selectedProject = $derived(projects.find((p) => p.id === projectID))
  const isGit = $derived(selectedProject ? selectedProject.vcs === 'git' : false)
  const hasCustomOpts = $derived(
    factoryOn
      ? !!(verifyCmd.trim() || !quietNight || claudeCap !== 65 || agyCap !== 80 || (preset === 'solo' && effort))
      : !!(preset === 'solo' && (effort || mode || (isGit && useWorktree))),
  )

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

  const homeMentions = $derived(
    buildAgentMentions({
      roleFiles,
      presets: allRolePresets(),
      availableKinds: available,
    }),
  )
  const homeMentionSpan = $derived(!homeMentionDismissed ? activeMention(prompt, promptCursor) : null)
  const homeMentionMatches = $derived(homeMentionSpan ? filterAgentMentions(homeMentions, homeMentionSpan.query, 6) : [])
  const mentionedAgents = $derived(extractAllMentions(prompt, homeMentions))
  let mentionOverrides = $state<Record<string, Partial<ParsedMention>>>({})
  let editingMention = $state('')
  let saveRoleName = $state('')
  let savingRole = $state(false)

  const resolvedMentions = $derived<ParsedMention[]>(
    mentionedAgents.map((ma) => {
      const ov = mentionOverrides[ma.handle]
      return ov ? { ...ma, ...ov } : ma
    }),
  )

  const editingTarget = $derived(resolvedMentions.find((m) => m.handle === editingMention) ?? null)

  function toggleMentionEditor(ma: ParsedMention) {
    if (editingMention === ma.handle) {
      editingMention = ''
      return
    }
    editingMention = ma.handle
    saveRoleName = ma.saveAsRole || ma.role || ma.handle
  }

  function patchMention(ma: ParsedMention, patch: Partial<ParsedMention>) {
    const cur = mentionOverrides[ma.handle] ?? {}
    mentionOverrides = { ...mentionOverrides, [ma.handle]: { ...cur, ...patch } }
  }

  function patchMentionEffort(ma: ParsedMention, rawEffort: string) {
    if (!rawEffort) {
      const base = homeMentions.find((o) => o.handle === ma.handle)
      patchMention(ma, { effort: undefined, model: base?.model })
      return
    }
    const updated = applyEffortToOption(ma, rawEffort)
    patchMention(ma, { effort: updated.effort, model: updated.model })
  }

  async function persistMentionAsRole(ma: ParsedMention, slugRaw: string) {
    if (!dev || !projectID || savingRole || dev.online === false) return
    const slug = roleSlug(slugRaw || ma.saveAsRole || ma.handle)
    if (!slug) return
    savingRole = true
    try {
      await dev.api.saveRole(projectID, slug, {
        kind: ma.kind,
        model: ma.model || undefined,
        effort: ma.effort || undefined,
        mode: ma.mode || undefined,
        owns: ma.owns || undefined,
        skills: ma.skills,
        worktree: ma.worktree || undefined,
        fresh: ma.fresh || undefined,
        native_agent: ma.native_agent || undefined,
        note: ma.note || ma.detail || undefined,
        body: ma.context || '',
      })
      roleFiles = await dev.api.roles(projectID).catch(() => roleFiles)
      app.notify(`Saved role @${slug} (.tofu/roles/${slug}.md)`, 'happy')
      editingMention = ''
    } catch (e) {
      startError = e instanceof Error ? e.message : String(e)
    } finally {
      savingRole = false
    }
  }

  function onHomeInput() {
    homeMentionDismissed = false
    promptCursor = box?.selectionStart ?? prompt.length
    homeMentionIdx = 0
  }

  function onHomeCursor(e?: Event) {
    if (
      e instanceof KeyboardEvent &&
      (e.key === 'ArrowDown' || e.key === 'ArrowUp' || e.key === 'Escape' || e.key === 'Enter' || e.key === 'Tab')
    ) {
      return
    }
    const next = box?.selectionStart ?? prompt.length
    if (next !== promptCursor) {
      homeMentionDismissed = false
      promptCursor = next
      homeMentionIdx = 0
    }
  }

  $effect(() => {
    void homeMentionIdx
    void homeMentionMatches.length
    mentionPalEl?.querySelector<HTMLElement>('.mp-row.sel')?.scrollIntoView({ block: 'nearest' })
  })

  async function pickHomeMention(opt: AgentMentionOption) {
    if (!homeMentionSpan) return
    const res = insertMention(prompt, homeMentionSpan, opt.handle)
    prompt = res.text
    promptCursor = res.cursor
    homeMentionDismissed = true
    await tick()
    if (box) {
      box.focus()
      box.selectionStart = box.selectionEnd = res.cursor
    }
  }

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
      if ((preset === 'design-code' || preset === 'claude-neon-helium') && !hasSquadAgents) preset = 'solo'
      if (preset.startsWith('bp:') && !runnableBlueprints.some((b) => `bp:${b.id}` === preset)) preset = 'solo'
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
  const visualSwarmTpl = templates.find((t) => t.id === 'claude-neon-helium') ?? templates[0]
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
    if (preset === 'claude-neon-helium') return { members: fromTemplate(visualSwarmTpl) }
    if (activeBlueprint) return { members: activeBlueprint.team.members.map((x) => ({ ...x })), blueprint: activeBlueprint.name }
    return null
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

  const previewKinds = $derived.by(() => {
    if (resolvedMentions.length > 0) {
      return resolvedMentions.map((opt, i) => ({
        kind: opt.kind,
        role: i === 0 && resolvedMentions.length > 1 ? 'orchestrator' : opt.saveAsRole || opt.handle,
      }))
    }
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
    const mentionSq = resolvedMentions.length >= 2 ? { members: membersFromMentions(resolvedMentions), blueprint: undefined } : null
    const sq = mentionSq ?? squadMembers()
    if (sq) {
      app.newIn = {
        device: dev.url,
        project: projectID,
        mode: 'orchestra',
        team: { members: sq.members, blueprint: sq.blueprint },
      }
      app.sheet = 'new'
      return
    }
    const soloHit = resolvedMentions.length === 1 ? resolvedMentions[0] : null
    const effKind = soloHit?.kind || kind
    app.newIn = {
      device: dev.url,
      project: projectID,
      mode: 'solo',
      agents: effKind
        ? [{ kind: effKind, model: soloHit?.model || model || undefined, effort: soloHit?.effort || effort || undefined }]
        : undefined,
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

  function addFiles(list: File[]) {
    const next = [...stagedFiles]
    const seen = new Set(next.map((f) => `${f.name}:${f.size}`))
    for (const f of list) {
      if (!isSupportedAttachment(f)) {
        startError = `Unsupported file type: ${f.name}`
        continue
      }
      if (f.size > MAX_ATTACHMENT_BYTES) {
        startError = `${f.name} is larger than 25 MB.`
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

  async function quickStart() {
    if (!dev || !projectID || busy || dev.online === false) return
    busy = true
    startError = ''
    try {
      const uploadedMentions: string[] = []
      for (const f of stagedFiles) {
        const res = await dev.api.uploadProjectAttachment(projectID, f)
        uploadedMentions.push(res.mention)
      }
      const composedPrompt = composeWithImages(prompt, uploadedMentions)

      // Persist any `@... guárdalo como rol <slug>` roles into .tofu/roles/<slug>.md first.
      const toSave = resolvedMentions.filter((m) => m.saveAsRole)
      for (const m of toSave) {
        const slug = roleSlug(m.saveAsRole!)
        if (!slug) continue
        await dev.api
          .saveRole(projectID, slug, {
            kind: m.kind,
            model: m.model || undefined,
            effort: m.effort || undefined,
            mode: m.mode || undefined,
            owns: m.owns || undefined,
            skills: m.skills,
            worktree: m.worktree || undefined,
            fresh: m.fresh || undefined,
            native_agent: m.native_agent || undefined,
            note: m.note || m.detail || undefined,
            body: m.context || '',
          })
          .then(() => app.notify(`Saved role @${slug}`, 'happy'))
          .catch(() => {})
      }

      const mentionSq = resolvedMentions.length >= 2 ? { members: membersFromMentions(resolvedMentions) } : null
      const sq = mentionSq ?? squadMembers()
      const factory = buildFactoryConfig()
      let session
      const modeForKind = (k: string, chosen: string): string | undefined => {
        if (!chosen) return undefined
        if (k === 'codex') return chosen === 'accept-edits' ? 'auto' : chosen
        if (k === 'claude' || k === 'agy') return chosen
        return undefined
      }
      if (sq) {
        const inherited = factory ? factoryMode : mode
        const teamMembers = sq.members.map((mem) => ({
          ...mem,
          fresh: factory ? (mem.role === 'orchestrator' ? mem.fresh : true) : mem.fresh,
          worktree: factory && isGit && mem.role !== 'orchestrator' ? true : mem.worktree,
          mode: mem.mode || modeForKind(mem.kind, inherited),
        }))
        const team = withBriefs(
          {
            members: teamMembers,
            claude_auto: factory || mode === 'bypass' ? true : undefined,
            blueprint: 'blueprint' in sq && typeof sq.blueprint === 'string' ? sq.blueprint : undefined,
          },
          isGit,
        )
        const goal = factoryDirective(composedPrompt, factory)
        ;({ session } = await dev.api.createSession({
          project: projectID,
          team,
          factory,
          task: brief(goal, team, isGit),
        }))
      } else {
        const soloHit = resolvedMentions.length === 1 ? resolvedMentions[0] : null
        const effKind = soloHit?.kind || kind
        if (!effKind) return
        const effModel = soloHit?.model || (effKind === kind ? model : '')
        const effEffort = soloHit?.effort || (effKind === kind ? effort : '')
        const wt =
          (useWorktree || factoryOn || soloHit?.worktree) && isGit && effKind !== 'shell'
            ? makeWorktreeSlug(prompt || 'factory')
            : undefined
        const effectiveMode =
          effKind === 'claude' || effKind === 'agy' || effKind === 'codex'
            ? soloHit?.mode || modeForKind(effKind, factory ? factoryMode : mode) || undefined
            : undefined
        const taskText = effKind === 'shell' ? undefined : factoryDirective(composedPrompt, factory) || undefined
        ;({ session } = await dev.api.createSession({
          project: projectID,
          agent: effKind,
          model: effKind === 'shell' ? undefined : effModel || undefined,
          effort: effKind === 'shell' || effKind === 'opencode' ? undefined : effEffort || undefined,
          mode: effectiveMode,
          worktree: wt,
          factory,
          task: taskText,
        }))
      }
      prompt = ''
      stagedFiles = []
      mentionOverrides = {}
      editingMention = ''
      await app.refreshDev(dev)
      app.route = { name: 'session', device: dev.url, id: session.id }
    } catch (e) {
      startError = e instanceof Error ? e.message : String(e)
    } finally {
      busy = false
    }
  }

  function onPromptKey(e: KeyboardEvent) {
    if (homeMentionSpan && homeMentionMatches.length) {
      if (e.key === 'ArrowDown') {
        e.preventDefault()
        homeMentionIdx = (homeMentionIdx + 1) % homeMentionMatches.length
        return
      }
      if (e.key === 'ArrowUp') {
        e.preventDefault()
        homeMentionIdx = (homeMentionIdx - 1 + homeMentionMatches.length) % homeMentionMatches.length
        return
      }
      if (e.key === 'Tab' || (e.key === 'Enter' && !e.shiftKey && !e.isComposing && !touch)) {
        e.preventDefault()
        pickHomeMention(homeMentionMatches[homeMentionIdx] ?? homeMentionMatches[0])
        return
      }
      if (e.key === 'Escape') {
        e.preventDefault()
        homeMentionDismissed = true
        return
      }
    }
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
      />

      <CliBanner {dev} />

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
        <span class="mode-help muted">
          {factoryOn ? 'It works on its own, for example overnight, and stops at your limits.' : 'You guide it step by step and approve what it asks.'}
        </span>
        {#if app.devices.length > 1}
          <select class="ctl dev-pick" title="Device" bind:value={deviceURL}>
            {#each app.devices as d (d.url)}
              <option value={d.url} disabled={d.online === false}>{d.name || d.url}</option>
            {/each}
          </select>
        {/if}
      </div>

      <!-- Axis 2: Single uncluttered composer -->
      <form
        class="composer"
        class:factory={factoryOn}
        class:drag={dragOver}
        onsubmit={(e) => (e.preventDefault(), quickStart())}
        ondragover={(e) => {
          e.preventDefault()
          dragOver = true
        }}
        ondragleave={() => (dragOver = false)}
        ondrop={onDrop}
      >
        {#if homeMentionSpan && homeMentionMatches.length}
          <div bind:this={mentionPalEl} class="mention-pal surface" role="listbox" aria-label="Mention agents or roles">
            <div class="mp-head">
              <strong>Agents &amp; Roles</strong>
            </div>
            {#each homeMentionMatches as opt, idx (opt.handle)}
              {@const spec = formatMentionSpec(opt)}
              <button
                type="button"
                class="mp-row"
                class:sel={idx === homeMentionIdx}
                onpointerdown={(e) => e.preventDefault()}
                onclick={() => pickHomeMention(opt)}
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
          rows="2"
          placeholder={factoryOn
            ? 'Describe the batch to run overnight…'
            : preset === 'solo'
              ? 'Describe what you want to build, plan, or delegate…'
              : 'Describe the goal for the squad…'}
          disabled={busy || !dev || dev.online === false}
          onkeydown={onPromptKey}
          oninput={onHomeInput}
          onclick={onHomeCursor}
          onkeyup={onHomeCursor}
          onpaste={onPaste}
        ></textarea>
        {#if stagedFiles.length > 0}
          <div class="files-strip">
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
        {#if resolvedMentions.length > 0}
          <div class="mention-strip">
            <span class="ms-lbl">{resolvedMentions.length >= 2 ? 'Squad' : 'Target'}</span>
            {#each resolvedMentions as ma, idx (ma.handle)}
              {@const spec = formatMentionSpec(ma)}
              <button
                type="button"
                class="ms-btn"
                class:open={editingMention === ma.handle}
                title="Click to adjust effort, permissions, cap, or save as role"
                onclick={() => toggleMentionEditor(ma)}
              >
                <AgentIcon kind={ma.kind} size={12} />
                <span class="mono">{ma.label}</span>
                {#if resolvedMentions.length >= 2 && idx === 0}<span class="muted small">(lead)</span>{/if}
                {#if spec}<span class="ms-spec mono">{spec}</span>{/if}
                {#if ma.saveAsRole}<span class="ms-save mono">save @{ma.saveAsRole}</span>{/if}
              </button>
            {/each}
          </div>
          {#if editingTarget}
            {@const ed = editingTarget}
            <div class="mention-editor">
              <div class="opt-row">
                <strong class="mono">{ed.label}</strong>
                <select
                  class="ctl"
                  title="Effort"
                  value={ed.effort ?? ''}
                  onchange={(e) => patchMentionEffort(ed, (e.currentTarget as HTMLSelectElement).value)}
                >
                  <option value="">Default effort</option>
                  <option value="low">low</option>
                  <option value="medium">medium</option>
                  <option value="high">high</option>
                  <option value="xhigh">xhigh</option>
                  {#if ed.kind === 'claude'}<option value="max">max</option>{/if}
                </select>
                <select
                  class="ctl"
                  title="Permissions"
                  value={ed.mode ?? ''}
                  onchange={(e) => patchMention(ed, { mode: (e.currentTarget as HTMLSelectElement).value || undefined })}
                >
                  <option value="">Default perms</option>
                  <option value="bypass">Turbo</option>
                  <option value="auto">Auto</option>
                  <option value="accept-edits">Accept edits</option>
                  <option value="plan">Plan</option>
                </select>
                {#if isGit}
                  <label class="chk">
                    <input
                      type="checkbox"
                      checked={!!ed.worktree}
                      onchange={(e) => patchMention(ed, { worktree: (e.currentTarget as HTMLInputElement).checked })}
                    />
                    <span>Worktree</span>
                  </label>
                {/if}
                <label class="cap-field" title="Max 5h quota % before pausing this role">
                  <span class="muted">Cap</span>
                  <input
                    class="cap-in mono"
                    type="number"
                    min="0"
                    max="100"
                    placeholder="—"
                    value={ed.stopPct ?? ''}
                    onchange={(e) => {
                      const n = Number((e.currentTarget as HTMLInputElement).value)
                      patchMention(ed, { stopPct: n > 0 ? Math.min(100, n) : undefined })
                    }}
                  />%
                </label>
                <label class="cap-field" title="Max parallel workers for this role">
                  <span class="muted">×</span>
                  <input
                    class="cap-in mono"
                    type="number"
                    min="1"
                    max="6"
                    value={ed.max ?? 1}
                    onchange={(e) => {
                      const n = Number((e.currentTarget as HTMLInputElement).value)
                      patchMention(ed, { max: n > 1 ? Math.min(6, n) : undefined })
                    }}
                  />
                </label>
              </div>
              <div class="opt-row">
                <span class="muted">Save as role</span>
                <input
                  class="role-name-in mono"
                  placeholder="arquitecto"
                  bind:value={saveRoleName}
                />
                <button
                  type="button"
                  class="ctl save-role-btn"
                  disabled={savingRole || !saveRoleName.trim() || !projectID}
                  onclick={() => persistMentionAsRole(ed, saveRoleName)}
                >
                  {savingRole ? 'Saving…' : 'Save .tofu/roles'}
                </button>
                <button type="button" class="ctl opt-link" onclick={() => (editingMention = '')}>Done</button>
              </div>
            </div>
          {/if}
        {/if}

        {#if showOpts}
          <div class="opt-drawer">
            {#if factoryOn}
              <div class="opt-row">
                <Icon name="check" size={13} />
                <input
                  class="verify-in mono"
                  placeholder="Verify command (e.g. pnpm test)"
                  bind:value={verifyCmd}
                />
              </div>
              <div class="opt-row">
                <label class="chk">
                  <input type="checkbox" bind:checked={quietNight} />
                  <span>Quiet night</span>
                </label>
                <label class="cap-field">
                  <span class="muted">Claude ≤</span>
                  <input class="cap-in mono" type="number" min="0" max="100" bind:value={claudeCap} />%
                </label>
                <label class="cap-field">
                  <span class="muted">Neon ≤</span>
                  <input class="cap-in mono" type="number" min="0" max="100" bind:value={agyCap} />%
                </label>
                {#if preset === 'solo' && kind && kind !== 'shell' && kind !== 'opencode' && levels.length}
                  <select class="ctl" title="Effort" value={at.fixed ?? effort} onchange={pickEffort}>
                    {#if !at.fixed}<option value="">Effort</option>{/if}
                    {#each levels as lv (lv)}
                      <option value={lv}>{lv}</option>
                    {/each}
                  </select>
                {/if}
                <button type="button" class="ctl opt-link" onclick={openCustom}>Advanced…</button>
              </div>
            {:else}
              <div class="opt-row">
                {#if preset === 'solo'}
                  {#if kind && kind !== 'shell' && kind !== 'opencode'}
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
                  {#if isGit && kind !== 'shell'}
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
                {/if}
                <button type="button" class="ctl opt-link" onclick={openCustom}>Advanced…</button>
              </div>
            {/if}
          </div>
        {/if}

        <div class="bar">
          <div class="controls">
            <select class="ctl strong" title="Project" bind:value={projectID} disabled={!projects.length}>
              {#if !projects.length}
                <option value="">Projects…</option>
              {:else}
                {#each projects as p (p.id)}
                  <option value={p.id}>{p.name}</option>
                {/each}
              {/if}
            </select>

            <!-- Unified Who selector: Solo agents + Squads & Blueprints (installed CLIs only) -->
            <select class="ctl strong" title="Agent or squad" value={whoValue} onchange={pickWho}>
              {#if hasSquadAgents || runnableBlueprints.length > 0}
                <optgroup label="Solo">
                  {#each available as k (k)}
                    <option value={`solo:${k}`}>{kindLabel[k] ?? k}</option>
                  {/each}
                </optgroup>
                <optgroup label="Squads">
                  {#if hasSquadAgents}
                    <option value="claude-neon-helium">Claude + Neon + Helium ×3</option>
                    <option value="design-code">Design + Code</option>
                  {/if}
                  {#each runnableBlueprints as bp (bp.id)}
                    <option value={`bp:${bp.id}`}>{bp.name}</option>
                  {/each}
                </optgroup>
              {:else}
                {#each available as k (k)}
                  <option value={`solo:${k}`}>{kindLabel[k] ?? k}</option>
                {/each}
              {/if}
            </select>

            {#if preset === 'solo'}
              {#if kind && kind !== 'shell' && choices.length}
                <select class="ctl" title="Model" value={at.choice?.key ?? model} onchange={pickModel}>
                  <option value="">Default model</option>
                  {#each choices as c (c.key)}
                    <option value={c.key}>{c.name}</option>
                  {/each}
                </select>
              {/if}
            {:else}
              {@const sq = squadMembers()}
              {#if sq}
                {@const sqKinds = sq.members.reduce<{ kind: string; count: number }[]>((acc, m) => {
                  const found = acc.find((x) => x.kind === m.kind)
                  if (found) found.count++
                  else acc.push({ kind: m.kind, count: 1 })
                  return acc
                }, [])}
                <span class="squad-meta muted" title="Roles in this squad">
                  {#each sqKinds as gk (gk.kind)}
                    <span class="sq-item"><AgentIcon kind={gk.kind} size={12} />{#if gk.count > 1}<span class="mono">×{gk.count}</span>{/if}</span>
                  {/each}
                  <span>{sq.members.length} roles</span>
                </span>
              {/if}
            {/if}

            {#if factoryOn}
              <select class="ctl" title="Factory permission mode" bind:value={factoryMode}>
                <option value="bypass">Turbo</option>
                <option value="auto">Auto</option>
                <option value="accept-edits">Accept edits</option>
              </select>
            {/if}
          </div>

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
            class="ctl toggle"
            title="Attach images, audio, or files"
            disabled={busy || !projectID || !dev || dev.online === false}
            onclick={() => fileInput?.click()}
          >
            <Icon name="paperclip" size={14} />Attach
          </button>

          <button
            type="button"
            class="ctl toggle opts-btn"
            class:on={showOpts}
            class:marked={hasCustomOpts}
            title={factoryOn ? 'Verify command, quota caps & options' : 'Effort, permissions & options'}
            aria-expanded={showOpts}
            onclick={() => (showOpts = !showOpts)}
          >
            <Icon name="settings" size={14} />Options
          </button>

          <button
            class="go"
            type="submit"
            title={factoryOn ? 'Start Factory run (Enter)' : preset === 'solo' ? 'Start session (Enter)' : 'Start squad (Enter)'}
            disabled={busy || !projectID || !dev || dev.online === false || (preset === 'solo' && !kind)}
          >
            Start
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
    justify-content: space-between;
    gap: 12px;
    padding: 0 2px;
  }
  .mode-help {
    flex: 1;
    min-width: 0;
    font-size: 13px;
  }
  .dev-pick {
    margin-left: auto;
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

  /* Axis 2: Single flat-surface Hobonichi cardstock composer */
  .composer {
    position: relative;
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
  .composer.drag {
    border-color: var(--ink);
    background: var(--bg-hover);
  }
  .files-strip {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 8px;
    padding: 6px 14px;
    border-top: 1px solid var(--line);
    font-size: 12px;
  }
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
    cursor: pointer;
  }
  .file-rm:hover {
    color: var(--fg);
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

  .mention-pal {
    position: absolute;
    left: 10px;
    right: 10px;
    bottom: calc(100% + 6px);
    z-index: 35;
    padding: 6px;
    border-radius: 10px;
    display: flex;
    flex-direction: column;
    gap: 2px;
    max-height: 220px;
    overflow-y: auto;
  }
  .mp-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 2px 6px 4px;
    font-size: 11.5px;
    border-bottom: 1px solid var(--line);
    margin-bottom: 2px;
  }
  .mp-row {
    display: flex;
    align-items: center;
    gap: 7px;
    width: 100%;
    padding: 5px 7px;
    border: 0;
    border-radius: 6px;
    background: none;
    color: var(--fg);
    font: inherit;
    font-size: 12px;
    text-align: left;
    cursor: pointer;
  }
  .mp-row:hover,
  .mp-row.sel {
    background: var(--bg-hover);
  }
  .mp-handle {
    font-weight: 700;
  }
  .mp-detail {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .mp-spec {
    flex: none;
    font-size: 11px;
    white-space: nowrap;
  }
  .mention-strip {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px 10px;
    padding: 6px 14px;
    border-top: 1px solid var(--line);
    font-size: 12px;
  }
  .ms-lbl {
    font-weight: 650;
    color: var(--muted);
  }
  .ms-btn {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    padding: 2px 5px;
    border: 0;
    border-radius: 5px;
    background: none;
    color: var(--fg);
    font: inherit;
    cursor: pointer;
  }
  .ms-btn:hover,
  .ms-btn.open {
    background: var(--bg-hover);
  }
  .ms-spec {
    color: var(--muted);
    font-size: 11px;
  }
  .ms-save {
    color: var(--blue);
    font-size: 11px;
    font-weight: 650;
  }
  .mention-editor {
    display: flex;
    flex-direction: column;
    gap: 7px;
    padding: 8px 14px;
    border-top: 1px solid var(--line);
    background: var(--bg-side);
    font-size: 12px;
  }
  .role-name-in {
    width: 130px;
    height: 24px;
    padding: 0 7px;
    border-radius: 6px;
    border: 1px solid var(--line);
    background: var(--bg-raise);
    color: var(--fg);
    font-size: 12px;
    outline: none;
  }
  .role-name-in:focus {
    border-color: var(--ink);
  }
  .save-role-btn {
    color: var(--blue);
    font-weight: 700;
    cursor: pointer;
  }
  .opt-drawer {
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding: 8px 14px;
    border-top: 1px solid var(--line);
    background: var(--bg-side);
    font-size: 12px;
  }
  .opt-row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 10px;
    color: var(--fg-soft);
  }
  .opt-link {
    margin-left: auto;
    cursor: pointer;
  }
  .verify-in {
    flex: 1 1 180px;
    min-width: 0;
    border: 0;
    background: none;
    outline: none;
    color: var(--fg);
    font-size: 12.5px;
  }
  .chk {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font-weight: 600;
  }
  .cap-field {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    font-weight: 650;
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

  /* Bottom unified toolbar (single calm row, ghost controls only) */
  .bar {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 7px 10px 7px 12px;
    border-top: 1px solid var(--line);
  }
  .controls {
    flex: 1;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 4px 8px;
    min-width: 0;
  }
  .ctl {
    height: 28px;
    padding: 0 6px;
    border-radius: 6px;
    border: 0;
    background: transparent;
    color: var(--fg-soft);
    font-size: 12.5px;
    font-weight: 600;
    max-width: 175px;
    outline: none;
    transition: background 0.12s ease, color 0.12s ease;
  }
  .ctl.strong {
    color: var(--fg);
    font-weight: 700;
  }
  .ctl:hover:not(:disabled),
  .ctl:focus {
    background: var(--bg-hover);
    color: var(--fg);
  }
  .opts-btn {
    position: relative;
  }
  .ctl.toggle {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    cursor: pointer;
  }
  .ctl.toggle.on {
    background: var(--accent-soft);
    color: var(--fg);
  }
  .opts-btn.on {
    background: var(--bg-hover);
    color: var(--fg);
  }
  .opts-btn.marked::after {
    content: '';
    position: absolute;
    top: 4px;
    right: 4px;
    width: 5px;
    height: 5px;
    border-radius: 50%;
    background: var(--blue);
  }
  .squad-meta {
    display: inline-flex;
    align-items: center;
    gap: 7px;
    padding: 0 4px;
    font-size: 12px;
    font-weight: 600;
  }
  .sq-item {
    display: inline-flex;
    align-items: center;
    gap: 2px;
  }
  .go {
    flex: none;
    padding: 0 16px;
    font-size: 13px;
    font-weight: 750;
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
    .mode-row,
    .bar {
      flex-wrap: wrap;
    }
    .mode-help {
      flex-basis: 100%;
      order: 3;
    }
    .controls {
      flex-basis: 100%;
    }
    .bar .go {
      margin-left: auto;
    }
    .home {
      padding: 12px 12px 24px;
      justify-content: flex-start;
    }
  }
</style>
