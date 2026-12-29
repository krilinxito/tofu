<script lang="ts">
  import { untrack } from 'svelte'
  import { app, type Dev } from '../state.svelte'
  import { dialog } from '../dialog.svelte'
  import { kindLabel } from '../sessions'
  import {
    MAX_CONTEXT,
    MAX_MEMBERS,
    MAX_PER_ROLE,
    ORCHESTRATOR,
    architecture,
    canReport,
    duplicateRole,
    fromTemplate,
    inOrder,
    leadOf,
    nextRoleName,
    placed,
    renamed,
    reportsOf,
    roleBrief,
    roleSlug,
    teamProblem,
    templates,
    tidy,
    withoutRole,
  } from '../team'
  import { allRolePresets, deleteCustomRole, saveCustomRole, type RolePreset } from '../roles'
  import { FALLBACK_KINDS, formatTargetLabel } from '../fallback'
  import type { Blueprint, FallbackTarget, Member } from '../types'
  import AgentIcon from './AgentIcon.svelte'
  import AgentSpec from './AgentSpec.svelte'
  import Icon from './Icon.svelte'

  // The org chart of an orchestra (DESIGN §9.7, §13.1, ADR 0025): a graph of
  // roles, each under the lead that hands it tasks. Used both in NewSession
  // and (with live=true) to edit a running team.
  let {
    dev,
    project = '',
    isGit = true,
    oninitgit,
    live = false,
    suggestedName = '',
    members = $bindable(),
    claudeAuto = $bindable(false),
    planFirst = $bindable(false),
    blueprint = $bindable(''),
    maxReviewLoops = $bindable<number | undefined>(undefined),
    renames = $bindable<Record<string, string>>({}),
  }: {
    dev: Dev
    project?: string
    isGit?: boolean
    oninitgit?: () => Promise<void> | void
    live?: boolean
    suggestedName?: string
    members: Member[]
    claudeAuto: boolean
    planFirst?: boolean
    blueprint?: string
    maxReviewLoops?: number
    renames?: Record<string, string>
  } = $props()

  const kinds = $derived((dev.info?.agents ?? []).filter((k) => k !== 'shell'))
  const claudeBelow = $derived(members.some((m) => m.role !== ORCHESTRATOR && m.kind === 'claude'))
  const chartProblem = $derived(teamProblem(members))
  let picked = $state(untrack(() => (live ? '' : `t:${templates[0].id}`)))
  let selected = $state(ORCHESTRATOR)
  let saved = $state<Blueprint[]>([])
  let shared = $state<Blueprint[]>([])
  let busy = $state(false)
  let error = $state('')
  let showBrief = $state(false)
  let rolePresets = $state<RolePreset[]>(allRolePresets())

  // Undo / redo history for structural edits (preserving live rename map in sync).
  const MAX_HIST = 30
  interface HistEntry {
    members: Member[]
    renames: Record<string, string>
  }
  let past = $state.raw<HistEntry[]>([])
  let future = $state.raw<HistEntry[]>([])
  const clone = (ms: Member[]) =>
    ms.map((m) => ({ ...m, fallback: m.fallback ? m.fallback.map((t) => ({ ...t })) : undefined }))
  const snap = (): HistEntry => ({ members: clone(members), renames: { ...renames } })

  function commit(next: Member[], nextRenames?: Record<string, string>) {
    past = [...past.slice(-(MAX_HIST - 1)), snap()]
    future = []
    members = next
    if (nextRenames !== undefined) renames = nextRenames
  }
  function undo() {
    if (!past.length) return
    future = [...future, snap()]
    const prev = past[past.length - 1]
    members = prev.members
    renames = { ...prev.renames }
    past = past.slice(0, -1)
    if (!members.some((m) => m.role === selected)) selected = ORCHESTRATOR
  }
  function redo() {
    if (!future.length) return
    past = [...past, snap()]
    const next = future[future.length - 1]
    members = next.members
    renames = { ...next.renames }
    future = future.slice(0, -1)
    if (!members.some((m) => m.role === selected)) selected = ORCHESTRATOR
  }

  const sel = $derived(members.find((m) => m.role === selected))
  const current = $derived(saved.find((b) => `d:${b.id}` === picked))
  const leads = $derived(sel ? members.filter((m) => m.role === leadOf(sel) || canReport(members, m.role, sel.role)) : [])
  const otherDevices = $derived(
    app.devices
      .filter((d) => d.url !== dev.url)
      .map((d) => {
        const name = d.info?.name || d.name
        const tags = (d.info?.tags ?? []).filter(Boolean)
        return {
          url: d.url,
          value: name,
          label: tags.length ? `${name} (${tags.join(', ')})` : name,
        }
      }),
  )
  const deviceTags = $derived.by(() => {
    const seen = new Set(otherDevices.map((d) => d.value.toLowerCase()))
    const tags: string[] = []
    for (const d of app.devices) {
      for (const raw of d.info?.tags ?? []) {
        const t = raw.trim()
        if (!t) continue
        const low = t.toLowerCase()
        if (seen.has(low)) continue
        seen.add(low)
        tags.push(t)
      }
    }
    return tags
  })
  const knownDeviceValues = $derived(new Set([...otherDevices.map((d) => d.value), ...deviceTags]))

  if (!placed(untrack(() => members))) members = tidy(untrack(() => members))

  $effect(() => {
    const d = dev
    const p = project
    untrack(() => load(d, p))
  })

  async function load(d: Dev, p: string) {
    error = ''
    try {
      saved = await d.api.blueprints()
      if (live && blueprint && !picked) {
        const match = saved.find((b) => b.name === blueprint)
        if (match) picked = `d:${match.id}`
      }
    } catch {
      saved = [] // an older daemon has none
    }
    try {
      shared = p ? await d.api.projectBlueprints(p) : []
    } catch {
      shared = []
    }
  }

  function useTeam(id: string, ms: Member[], plan = false, name = '', loops?: number) {
    picked = id
    commit(placed(ms) ? ms.map((m) => ({ ...m })) : tidy(ms))
    planFirst = plan
    blueprint = name
    maxReviewLoops = loops
    selected = ORCHESTRATOR
  }
  const useBlueprint = (prefix: string, b: Blueprint) =>
    useTeam(`${prefix}:${b.id}`, b.team.members, !!b.team.plan_first, b.name, b.team.max_review_loops)

  function update(role: string, change: Partial<Member>) {
    members = members.map((m) => (m.role === role ? { ...m, ...change } : m))
  }

  function addRoleFallback(m: Member) {
    const cur = m.fallback ? m.fallback.map((t) => ({ ...t })) : []
    if (cur.length >= 6) return
    const avail = kinds.length ? kinds : [...FALLBACK_KINDS]
    const used = new Set([m.kind, ...cur.map((t) => t.kind)])
    const nextKind = avail.find((k) => !used.has(k)) ?? avail.find((k) => k !== m.kind) ?? avail[0] ?? 'agy'
    update(m.role, { fallback: [...cur, { kind: nextKind }] })
  }

  function patchRoleFallback(m: Member, idx: number, patch: Partial<FallbackTarget>, resetSpec = false) {
    const cur = (m.fallback ?? []).map((t, i) =>
      i !== idx ? t : resetSpec ? { kind: patch.kind ?? t.kind } : { ...t, ...patch },
    )
    update(m.role, { fallback: cur.length ? cur : undefined })
  }

  function moveRoleFallback(m: Member, idx: number, dir: -1 | 1) {
    const cur = [...(m.fallback ?? [])]
    const to = idx + dir
    if (to < 0 || to >= cur.length) return
    ;[cur[idx], cur[to]] = [cur[to], cur[idx]]
    update(m.role, { fallback: cur })
  }

  function removeRoleFallback(m: Member, idx: number) {
    const cur = (m.fallback ?? []).filter((_, i) => i !== idx)
    update(m.role, { fallback: cur.length ? cur : undefined })
  }

  function addRole(targetLead?: string, at?: { x: number; y: number }, preset?: RolePreset) {
    if (members.length >= MAX_MEMBERS) return
    const baseName = preset?.member.role ?? 'role'
    const role = nextRoleName(members, baseName)
    const wanted = targetLead ?? sel?.role ?? ORCHESTRATOR
    const kind = preset && kinds.includes(preset.member.kind) ? preset.member.kind : kinds.includes('agy') ? 'agy' : kinds[0] ?? 'claude'
    const lead = canReport([...members, { role, kind }], wanted, role) ? wanted : ORCHESTRATOR
    const l = members.find((m) => m.role === lead)
    const below = reportsOf(members, lead)
    const x = at ? at.x : below.length ? Math.max(...below.map((m) => m.x ?? 0)) + 196 : (l?.x ?? 12)
    const y = at ? at.y : (l?.y ?? 12) + 104
    const base: Member = preset
      ? {
          ...preset.member,
          role,
          kind,
          worktree: isGit ? preset.member.worktree : undefined,
          reports_to: lead === ORCHESTRATOR ? '' : lead,
          x,
          y,
        }
      : { role, kind, max: 1, reports_to: lead === ORCHESTRATOR ? '' : lead, x, y }
    commit([...members, base])
    selected = role
  }

  async function saveRoleAsPreset(m: Member) {
    const name = await dialog.text({
      title: 'Save as reusable role preset',
      body: 'Reuse this role’s agent, model, permissions and instructions in any team.',
      input: m.role === ORCHESTRATOR ? 'Lead' : m.role,
      ok: 'Save role',
    })
    if (!name?.trim()) return
    saveCustomRole(name.trim(), m)
    rolePresets = allRolePresets()
    app.notify(`Saved role preset “${name.trim()}”`, 'happy')
  }

  function removeCustomPreset(p: RolePreset) {
    deleteCustomRole(p.id)
    rolePresets = allRolePresets()
  }

  function duplicate(role: string) {
    const res = duplicateRole(members, role)
    if (!res) return
    commit(res.members)
    selected = res.created
  }

  function remove(role: string) {
    if (role === ORCHESTRATOR) return
    commit(withoutRole(members, role))
    if (selected === role) selected = ORCHESTRATOR
  }

  function rename(from: string, el: HTMLInputElement) {
    const to = roleSlug(el.value)
    if (!to || to === ORCHESTRATOR || (to !== from && members.some((m) => m.role === to))) {
      error = to === ORCHESTRATOR ? '“orchestrator” is reserved.' : !to ? 'Use letters, digits or -.' : `“${to}” already exists.`
      el.value = from
      return
    }
    error = ''
    if (to === from) {
      el.value = from
      return
    }
    // Track transitive renames for live teams: if A -> B -> C, map A -> C.
    const nextRenames = { ...renames }
    let orig = from
    for (const [k, v] of Object.entries(nextRenames)) {
      if (v === from) {
        orig = k
        break
      }
    }
    if (orig === to) delete nextRenames[orig]
    else nextRenames[orig] = to

    commit(renamed(members, from, to), nextRenames)
    selected = to
  }

  function connect(lead: string, report: string) {
    if (!canReport(members, lead, report)) return
    commit(members.map((m) => (m.role === report ? { ...m, reports_to: lead === ORCHESTRATOR ? '' : lead } : m)))
  }

  function onkey(e: KeyboardEvent) {
    if (!(e.ctrlKey || e.metaKey) || e.altKey) return
    if ((e.target as HTMLElement)?.matches('input, textarea, select')) return
    if (e.key.toLowerCase() === 'z') {
      e.preventDefault()
      if (e.shiftKey) redo()
      else undo()
    }
  }

  async function act(f: () => Promise<void>) {
    busy = true
    error = ''
    try {
      await f()
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      busy = false
    }
  }

  const arch = () => architecture({ members, plan_first: planFirst, max_review_loops: maxReviewLoops })

  const saveAs = () =>
    act(async () => {
      const name = await dialog.text({
        title: 'Save as a blueprint',
        body: 'The roles, who reports to whom and their instructions. No goal.',
        input: blueprint || suggestedName,
        ok: 'Save',
      })
      if (!name?.trim()) return
      const b = await dev.api.saveBlueprint({ name: name.trim(), team: arch() })
      saved = await dev.api.blueprints()
      picked = `d:${b.id}`
      blueprint = b.name
      app.notify(`Saved blueprint “${b.name}”`, 'happy')
    })

  const saveChanges = () =>
    act(async () => {
      if (!current) return
      await dev.api.saveBlueprint({ name: current.name, team: arch() }, current.id)
      saved = await dev.api.blueprints()
      app.notify(`Updated blueprint “${current.name}”`, 'happy')
    })

  const renameBlueprint = () =>
    act(async () => {
      if (!current) return
      const name = await dialog.text({ title: 'Rename the blueprint', input: current.name, ok: 'Rename' })
      if (!name?.trim() || name.trim() === current.name) return
      await dev.api.saveBlueprint({ name: name.trim(), team: current.team }, current.id)
      saved = await dev.api.blueprints()
      blueprint = name.trim()
    })

  const deleteBlueprint = () =>
    act(async () => {
      if (!current) return
      const ok = await dialog.confirm({ title: `Delete “${current.name}”?`, body: 'Sessions started from it keep their team.', ok: 'Delete', danger: true })
      if (!ok) return
      await dev.api.deleteBlueprint(current.id)
      saved = await dev.api.blueprints()
      picked = ''
    })

  const exportBlueprint = () =>
    act(async () => {
      const name = await dialog.text({
        title: 'Put it in the project',
        body: 'Writes .tofu/blueprints/<name>.json, so it travels with git and every device opening the project sees it.',
        input: blueprint || current?.name || suggestedName,
        ok: 'Write it',
      })
      if (!name?.trim()) return
      try {
        await dev.api.exportBlueprint(project, { name: name.trim(), team: arch() })
      } catch (e) {
        if (!(e instanceof Error && /already has/.test(e.message))) throw e
        const ok = await dialog.confirm({ title: 'Replace it?', body: e.message, ok: 'Replace', danger: true })
        if (!ok) return
        await dev.api.exportBlueprint(project, { name: name.trim(), team: arch() }, true)
      }
      shared = await dev.api.projectBlueprints(project)
      app.notify(`Saved “${name.trim()}” to .tofu/blueprints`, 'happy')
    })
</script>

<svelte:window onkeydown={onkey} />

<div class="team">
  {#if !isGit && project}
    <div class="nogit">
      <div class="nogit-head">
        <Icon name="folder" size={14} />
        <b>This folder doesn’t use git yet</b>
        {#if oninitgit}
          <button
            class="btn small"
            disabled={busy}
            onclick={() =>
              act(async () => {
                await oninitgit()
              })}
          >
            <Icon name="git-branch" size={13} /> Initialize local git
          </button>
        {/if}
      </div>
      <p class="muted small">
        Orchestra still works without git (Tofu tracks disk changes with snapshots), and parallel workers share this folder—assign distinct folders per role.
      </p>
      <ul class="nogit-tips muted small">
        <li><b>Worth versioning locally (no GitHub needed):</b> source code, scripts (<code>.luau</code>, <code>.ts</code>, <code>.py</code>, <code>.go</code>), UI, configs &amp; plans (<code>.json</code>, <code>.md</code>) — unlocks parallel worktrees, diffs &amp; easy rollback.</li>
        <li><b>Kept local only (auto-ignored):</b> secrets (<code>.env</code>), caches/builds, temp/lock files &amp; heavy binaries over 5 MB (<code>.rbxl</code> scenes, large 3D models/renders).</li>
      </ul>
    </div>
  {/if}

  {#if !live}
    <div class="from">
      <span class="label">Start from</span>
      <div class="templates" role="radiogroup" aria-label="Start from">
        {#each templates as t (t.id)}
          <button class="tpl" class:sel={picked === `t:${t.id}`} role="radio" aria-checked={picked === `t:${t.id}`} onclick={() => useTeam(`t:${t.id}`, fromTemplate(t))}>
            <span class="tname">{t.name}</span>
            <span class="muted small">{t.hint}</span>
          </button>
        {/each}
        {#each saved as b (b.id)}
          <button class="tpl" class:sel={picked === `d:${b.id}`} role="radio" aria-checked={picked === `d:${b.id}`} onclick={() => useBlueprint('d', b)}>
            <span class="tname"><Icon name="workflow" size={12} /> {b.name}</span>
            <span class="muted small">Saved · {b.team.members.length - 1} roles{b.team.plan_first ? ' · plans first' : ''}</span>
          </button>
        {/each}
        {#each shared as b (b.id)}
          <button class="tpl" class:sel={picked === `p:${b.id}`} role="radio" aria-checked={picked === `p:${b.id}`} onclick={() => useBlueprint('p', b)}>
            <span class="tname"><Icon name="folder" size={12} /> {b.name}</span>
            <span class="muted small">In this project · {b.team.members.length - 1} roles</span>
          </button>
        {/each}
      </div>
    </div>
  {/if}

  <div class="bar">
    <button class="btn small" onclick={() => addRole()} disabled={members.length >= MAX_MEMBERS}><Icon name="plus" size={13} /> Add role</button>
    <button class="btn small" onclick={undo} disabled={!past.length} title="Undo (Ctrl+Z)">Undo</button>
    <button class="btn small" onclick={redo} disabled={!future.length} title="Redo (Ctrl+Shift+Z)">Redo</button>
    <span class="muted small count">{members.length - 1}/{MAX_MEMBERS - 1} roles</span>
    <span class="grow"></span>
    {#if current}
      <button class="btn small" disabled={busy || !!chartProblem} onclick={saveChanges} title="Save the chart into “{current.name}”">Save changes</button>
      {#if !live}
        <button class="btn icon small" disabled={busy} onclick={renameBlueprint} title="Rename the blueprint" aria-label="Rename the blueprint"><Icon name="pencil" size={13} /></button>
        <button class="btn icon small" disabled={busy} onclick={deleteBlueprint} title="Delete the blueprint" aria-label="Delete the blueprint"><Icon name="trash-2" size={13} /></button>
      {/if}
    {/if}
    <button class="btn small" disabled={busy || !!chartProblem} onclick={saveAs}>Save as blueprint</button>
    {#if project}
      <button class="btn icon small" disabled={busy || !!chartProblem} onclick={exportBlueprint} title="Put this blueprint in the project (.tofu/blueprints)" aria-label="Put this blueprint in the project"><Icon name="folder" size={13} /></button>
    {/if}
  </div>
  {#if error}<p class="error small">{error}</p>{/if}

  <div class="workspace" class:split={!app.narrow}>
    <div class="chart-col">
      <ul class="list editorial-roles" aria-label="Team roles">
        {#each inOrder(members) as { m, depth } (m.role)}
          <li style:padding-left="{depth * 18}px">
            <div class="role-row-wrap">
              <button type="button" class="row" class:sel={selected === m.role} onclick={() => (selected = m.role)}>
                {@render card(m)}
              </button>
              {#if m.role !== ORCHESTRATOR}
                <div class="row-acts">
                  <button type="button" class="btn icon small-act" title="Duplicate role" onclick={() => duplicate(m.role)}>
                    <Icon name="copy" size={12} />
                  </button>
                  <button type="button" class="btn icon small-act danger" title="Remove role" onclick={() => remove(m.role)}>
                    <Icon name="trash-2" size={12} />
                  </button>
                </div>
              {/if}
            </div>
          </li>
        {/each}
      </ul>
      {#if members.length < MAX_MEMBERS}
        <div class="role-presets">
          <span class="label">Quick add role:</span>
          {#each rolePresets as rp (rp.id)}
            <span class="rp-chip">
              <button
                type="button"
                class="rp-add"
                title={rp.member.note || rp.name}
                onclick={() => addRole(undefined, undefined, rp)}
                >
                  <AgentIcon kind={rp.member.kind} size={12} />+{rp.name}
                </button>
                {#if !rp.builtin}
                  <button type="button" class="rp-del" title="Delete custom preset" onclick={() => removeCustomPreset(rp)}>
                    <Icon name="x" size={11} />
                  </button>
                {/if}
              </span>
            {/each}
          </div>
        {/if}
    </div>

    {#if sel}
      {@const top = sel.role === ORCHESTRATOR}
      {@const i = members.indexOf(sel)}
      <div class="detail">
        <div class="dhead">
          <span class="kind" title={kindLabel[sel.kind] ?? sel.kind}><AgentIcon kind={sel.kind} size={16} /></span>
          {#if top}
            <span class="role">Orchestrator</span>
          {:else}
            {#key sel.role}
              <input class="role field" aria-label="Role" value={sel.role} onchange={(e) => rename(sel.role, e.currentTarget)} />
            {/key}
            {#if members.length < MAX_MEMBERS}
              <button class="btn icon" title="Duplicate this role" aria-label="Duplicate this role" onclick={() => duplicate(sel.role)}><Icon name="copy" size={14} /></button>
            {/if}
            <button class="btn icon" title="Save as reusable role preset" aria-label="Save as reusable role preset" onclick={() => saveRoleAsPreset(sel)}><Icon name="download" size={14} /></button>
            <button class="btn icon" title="Remove this role" aria-label="Remove this role" onclick={() => remove(sel.role)}><Icon name="x" size={14} /></button>
          {/if}
        </div>
        <div class="kinds">
          {#each kinds as k (k)}
            <button class:sel={sel.kind === k} onclick={() => update(sel.role, { kind: k, model: undefined, effort: undefined, mode: undefined })}>
              <AgentIcon kind={k} size={14} />{kindLabel[k] ?? k}
            </button>
          {/each}
        </div>
        <AgentSpec {dev} kind={sel.kind} bind:model={members[i].model} bind:effort={members[i].effort} bind:mode={members[i].mode} />
        {#if !top}
          <div class="more">
            <label>
              <span class="label">Reports to</span>
              <select class="field" value={leadOf(sel)} onchange={(e) => connect(e.currentTarget.value, sel.role)}>
                {#each leads as l (l.role)}<option value={l.role}>{l.role === ORCHESTRATOR ? 'Orchestrator' : l.role}</option>{/each}
              </select>
            </label>
            <label>
              <span class="label">At once</span>
              <select class="field" value={sel.max ?? 1} onchange={(e) => update(sel.role, { max: Number(e.currentTarget.value) })}>
                {#each Array.from({ length: MAX_PER_ROLE }, (_, k) => k + 1) as n (n)}<option value={n}>{n}</option>{/each}
              </select>
            </label>
            <label class="wide">
              <span class="label">Runs on device / tag</span>
              <div class="dev-pick">
                <select
                  class="field"
                  aria-label="Runs on device or tag"
                  value={sel.device ?? ''}
                  onchange={(e) => update(sel.role, { device: e.currentTarget.value || undefined })}
                >
                  <option value="">This device (local)</option>
                  {#if otherDevices.length}
                    <optgroup label="Paired devices">
                      {#each otherDevices as d (d.url)}
                        <option value={d.value}>{d.label}</option>
                      {/each}
                    </optgroup>
                  {/if}
                  {#if deviceTags.length}
                    <optgroup label="Device tags">
                      {#each deviceTags as tag (tag)}
                        <option value={tag}>#{tag}</option>
                      {/each}
                    </optgroup>
                  {/if}
                  {#if sel.device && !knownDeviceValues.has(sel.device)}
                    <option value={sel.device}>Custom: {sel.device}</option>
                  {/if}
                </select>
                <input
                  class="field"
                  maxlength="64"
                  aria-label="Custom device or tag"
                  placeholder="Custom tag…"
                  value={sel.device ?? ''}
                  oninput={(e) => update(sel.role, { device: e.currentTarget.value.trim() || undefined })}
                />
              </div>
            </label>
            <label class="wide">
              <span class="label">What it does</span>
              <input class="field" maxlength="400" placeholder="e.g. Writes the UI" value={sel.note ?? ''} oninput={(e) => update(sel.role, { note: e.currentTarget.value })} />
            </label>
            <label class="wide">
              <span class="label">Owns / folders <span class="muted small">(optional — avoids parallel clashes)</span></span>
              <input class="field mono" maxlength="200" placeholder="e.g. models/, assets/ or src/ui/" value={sel.owns ?? ''} oninput={(e) => update(sel.role, { owns: e.currentTarget.value })} />
            </label>
            <label class="wide">
              <span class="label">Linked skills <span class="muted small">(optional, comma-separated)</span></span>
              <input
                class="field mono"
                maxlength="200"
                placeholder="e.g. anti-slop, godot-shaders"
                value={(sel.skills ?? []).join(', ')}
                oninput={(e) => {
                  const sk = e.currentTarget.value
                    .split(',')
                    .map((x) => x.trim().replace(/^\/+/, ''))
                    .filter(Boolean)
                  update(sel.role, { skills: sk.length ? sk : undefined })
                }}
              />
            </label>
          </div>
        {/if}
        <label class="ctx">
          <span class="label">Instructions <span class="muted small">(optional)</span></span>
          <textarea
            class="field"
            rows="3"
            maxlength={MAX_CONTEXT}
            placeholder={top ? 'e.g. Keep the public API small. Ask me before adding a dependency.' : 'e.g. Use the existing components in src/lib/ui. Run pnpm test before you answer.'}
            value={sel.context ?? ''}
            oninput={(e) => update(sel.role, { context: e.currentTarget.value })}
          ></textarea>
        </label>
        <label class="check">
          <input type="checkbox" checked={!!sel.subagents} onchange={(e) => update(sel.role, { subagents: e.currentTarget.checked })} />
          May use subagents of its own
        </label>
        {#if sel.kind === 'claude' || sel.kind === 'agy' || sel.kind === 'opencode'}
          <label class="check">
            <input type="checkbox" checked={!!sel.native_agent} onchange={(e) => update(sel.role, { native_agent: e.currentTarget.checked || undefined })} />
            <span>
              Native <code>--agent</code> mode
              <span class="muted small"> — syncs project agent file so instructions survive <code>/clear</code> with 0 re-injection</span>
            </span>
          </label>
        {/if}
        {#if !top}
          <label class="check">
            <input type="checkbox" checked={!!sel.fresh} onchange={(e) => update(sel.role, { fresh: e.currentTarget.checked || undefined })} />
            <span>
              Fresh context per task
              <span class="muted small"> — clears idle worker before each new task (great for independent code/UI)</span>
            </span>
          </label>
          <label class="check" class:disabled={!isGit && !sel.worktree}>
            <input
              type="checkbox"
              checked={!!sel.worktree}
              disabled={!isGit && !sel.worktree}
              onchange={(e) => update(sel.role, { worktree: e.currentTarget.checked || undefined })}
            />
            <span>
              Own git worktree
              <span class="muted small">
                {#if !isGit} — needs local git in this project{:else} — isolates parallel edits on its own branch{/if}
              </span>
            </span>
          </label>
        {/if}
        <div class="budgets">
          <label>
            <span class="label">Warn at % <span class="muted small">(5h)</span></span>
            <input
              class="field"
              type="number"
              min="0"
              max="1000"
              step="1"
              placeholder="default"
              value={sel.warn_pct ?? ''}
              oninput={(e) => {
                const v = e.currentTarget.value.trim()
                update(sel.role, { warn_pct: v === '' ? undefined : Math.max(0, Number(v)) })
              }}
            />
          </label>
          <label>
            <span class="label">Stop at % <span class="muted small">(5h cap)</span></span>
            <input
              class="field"
              type="number"
              min="0"
              max="1000"
              step="1"
              placeholder="default"
              value={sel.stop_pct ?? ''}
              oninput={(e) => {
                const v = e.currentTarget.value.trim()
                update(sel.role, { stop_pct: v === '' ? undefined : Math.max(0, Number(v)) })
              }}
            />
          </label>
        </div>
        <div class="role-fb">
          <div class="role-fb-head">
            <span class="label">Fallback chain <span class="muted small">(optional — overrides Settings for this role)</span></span>
            {#if (sel.fallback?.length ?? 0) < 6}
              <button type="button" class="linkish" onclick={() => addRoleFallback(sel)}>
                <Icon name="plus" size={12} />Add backup
              </button>
            {/if}
          </div>
          {#if sel.fallback?.length}
            <div class="role-fb-list">
              {#each sel.fallback as step, idx (idx)}
                <div class="role-fb-step">
                  <div class="role-fb-top">
                    <span class="role-fb-num mono">{idx + 1}</span>
                    <AgentIcon kind={step.kind} size={13} />
                    <select
                      class="field role-fb-kind"
                      aria-label="Role fallback provider"
                      value={step.kind}
                      onchange={(e) => patchRoleFallback(sel, idx, { kind: e.currentTarget.value }, true)}
                    >
                      {#each FALLBACK_KINDS as k (k)}
                        <option value={k}>{kindLabel[k] ?? k}</option>
                      {/each}
                    </select>
                    <span class="grow"></span>
                    <button
                      type="button"
                      class="btn icon tiny"
                      title="Move up"
                      disabled={idx === 0}
                      onclick={() => moveRoleFallback(sel, idx, -1)}
                    >
                      <Icon name="arrow-up" size={11} />
                    </button>
                    <button
                      type="button"
                      class="btn icon tiny"
                      title="Move down"
                      disabled={idx === (sel.fallback?.length ?? 0) - 1}
                      onclick={() => moveRoleFallback(sel, idx, 1)}
                    >
                      <Icon name="arrow-down" size={11} />
                    </button>
                    <button
                      type="button"
                      class="btn icon tiny danger"
                      title="Remove backup"
                      onclick={() => removeRoleFallback(sel, idx)}
                    >
                      <Icon name="x" size={11} />
                    </button>
                  </div>
                  <AgentSpec
                    {dev}
                    kind={step.kind}
                    bind:model={
                      () => step.model,
                      (v) => patchRoleFallback(sel, idx, { model: v })
                    }
                    bind:effort={
                      () => step.effort,
                      (v) => patchRoleFallback(sel, idx, { effort: v })
                    }
                    bind:mode={
                      () => step.mode,
                      (v) => patchRoleFallback(sel, idx, { mode: v })
                    }
                  />
                </div>
              {/each}
            </div>
          {:else}
            <p class="muted small role-fb-empty">Uses this device’s global fallback rules from Settings.</p>
          {/if}
        </div>
        {#if !top}
          <button class="linkish" aria-expanded={showBrief} onclick={() => (showBrief = !showBrief)}>
            <Icon name={showBrief ? 'chevron-down' : 'chevron-right'} size={12} /> What a new {sel.role} gets before its first task
          </button>
          {#if showBrief}<pre class="brief">{roleBrief({ members, claude_auto: claudeAuto, plan_first: planFirst }, sel, isGit)}</pre>{/if}
        {/if}
      </div>
    {/if}
  </div>

  {#if !live}
    <label class="check plan">
      <input type="checkbox" bind:checked={planFirst} />
      <span>
        <b>Plan first.</b>
        <span class="muted">The orchestrator asks you questions until the architecture is settled, writes the plan down and waits for your OK before it hands out work.</span>
      </span>
    </label>
  {/if}

  <div class="loop-cap">
    <label>
      <span class="label">Review loop cap</span>
      <select
        class="field"
        value={maxReviewLoops === undefined ? 'default' : String(maxReviewLoops)}
        onchange={(e) => {
          const v = e.currentTarget.value
          maxReviewLoops = v === 'default' ? undefined : Number(v)
        }}
      >
        <option value="default">Default (3 rounds)</option>
        <option value="1">1 round</option>
        <option value="2">2 rounds</option>
        <option value="3">3 rounds</option>
        <option value="4">4 rounds</option>
        <option value="5">5 rounds</option>
        <option value="6">6 rounds</option>
        <option value="8">8 rounds</option>
        <option value="10">10 rounds</option>
        <option value="0">Unlimited</option>
      </select>
    </label>
    <span class="muted small">Holds round N+1 for your approval when automated review/bounce rounds hit the cap.</span>
  </div>

  {#if claudeBelow}
    <div class="auto">
      <span class="label">Tasks for Claude agents</span>
      <div class="seg" role="radiogroup">
        <button class:sel={!claudeAuto} role="radio" aria-checked={!claudeAuto} onclick={() => (claudeAuto = false)}>Ask me first</button>
        <button class:sel={claudeAuto} role="radio" aria-checked={claudeAuto} onclick={() => (claudeAuto = true)}>Automatic</button>
      </div>
      <p class="muted small">
        {#if claudeAuto}
          <Icon name="triangle-alert" size={13} /> Claude agents get tasks from another agent with no one looking. Anthropic's terms limit automated use of a subscription, so this is at your own risk.
        {:else}
          When a lead hands a Claude agent a task, you see it and send it with one tap (also from your phone).
        {/if}
      </p>
    </div>
  {/if}
</div>

{#snippet card(m: Member)}
  <span class="nname">
    <span class="kind" title={kindLabel[m.kind] ?? m.kind}><AgentIcon kind={m.kind} size={14} /></span>
    <span class="rname">{m.role === ORCHESTRATOR ? 'Orchestrator' : m.role}</span>
    {#if m.device}<span class="dev-badge" title="Runs on {m.device}"><Icon name="laptop" size={10} /> {m.device}</span>{/if}
    {#if m.worktree}<span class="flag" title="Runs in its own git worktree">wt</span>{/if}
    {#if m.fresh}<span class="flag" title="Clears context before each new task">fresh</span>{/if}
    {#if m.stop_pct}<span class="flag" title="Stops at {m.stop_pct}% of 5h window">≤{m.stop_pct}%</span>{/if}
    {#if m.fallback?.length}<span class="flag" title={`Fallback: ${m.fallback.map((t) => formatTargetLabel(t)).join(' → ')}`}>relay ×{m.fallback.length}</span>{/if}
    {#if m.subagents}<span class="flag" title="May use subagents">+sub</span>{/if}
  </span>
  <span class="muted small sub">
    {m.model || 'default model'}{m.role !== ORCHESTRATOR && (m.max ?? 1) > 1 ? ` · ×${m.max}` : ''}{m.owns?.trim() ? ` · ${m.owns.trim()}` : ''}{m.context?.trim() ? ' · instructions' : ''}
  </span>
{/snippet}

<style>
  .team {
    display: flex;
    flex-direction: column;
    gap: 10px;
  }
  .loop-cap {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px 12px;
    padding-top: 6px;
    border-top: 1px solid var(--line);
  }
  .loop-cap label {
    display: inline-flex;
    align-items: center;
    gap: 8px;
  }
  .loop-cap select {
    width: auto;
    height: 30px;
  }
  .from {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .templates {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(170px, 1fr));
    gap: 6px;
  }
  .tpl {
    display: flex;
    flex-direction: column;
    gap: 2px;
    padding: 8px 10px;
    border: var(--stroke) solid var(--line);
    border-radius: 12px;
    background: var(--bg-raise);
    text-align: left;
  }
  .tpl.sel {
    border-color: var(--ink);
  }
  .tname {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    font-weight: 750;
    font-size: 13px;
  }
  .small {
    font-size: 11.5px;
  }
  .bar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
  }
  .count {
    font-variant-numeric: tabular-nums;
  }
  .grow {
    flex: 1;
  }
  .btn.small {
    height: 28px;
    padding: 0 10px;
    font-size: 12.5px;
    gap: 4px;
  }
  .btn.icon.small {
    width: 28px;
    padding: 0;
  }
  .workspace {
    display: flex;
    flex-direction: column;
    gap: 10px;
  }
  .workspace.split {
    display: grid;
    grid-template-columns: minmax(0, 1.35fr) minmax(300px, 0.95fr);
    align-items: start;
    gap: 12px;
  }
  @media (max-width: 820px) {
    .workspace.split {
      grid-template-columns: 1fr;
    }
  }
  .chart-col {
    display: flex;
    flex-direction: column;
    gap: 6px;
    min-width: 0;
  }
  .nname {
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
  }
  .rname {
    font-weight: 800;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .kind {
    font-size: 11px;
    color: var(--muted);
  }
  .flag {
    font-size: 10px;
    color: var(--muted);
    border: 1px solid var(--line);
    border-radius: 6px;
    padding: 0 4px;
  }
  .dev-badge {
    display: inline-flex;
    align-items: center;
    gap: 3px;
    flex: none;
    max-width: 72px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 10px;
    font-weight: 700;
    color: var(--blue);
    border: 1px solid color-mix(in srgb, var(--blue) 40%, var(--line));
    background: color-mix(in srgb, var(--blue) 10%, transparent);
    border-radius: 6px;
    padding: 0 4px;
  }
  .dev-pick {
    display: grid;
    grid-template-columns: minmax(0, 1.25fr) minmax(0, 0.75fr);
    gap: 6px;
  }
  @media (max-width: 520px) {
    .dev-pick {
      grid-template-columns: 1fr;
    }
  }
  .sub {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .list {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 5px;
  }
  .role-row-wrap {
    display: flex;
    align-items: center;
    gap: 4px;
  }
  .role-row-wrap .row {
    flex: 1;
    min-width: 0;
  }
  .row-acts {
    display: inline-flex;
    align-items: center;
    gap: 2px;
    flex: none;
  }
  .small-act {
    width: 26px;
    height: 26px;
  }
  .list .row {
    display: flex;
    flex-direction: column;
    gap: 2px;
    width: 100%;
    min-height: 52px;
    padding: 6px 10px;
    border: var(--stroke) solid var(--line);
    border-radius: 12px;
    background: var(--bg-raise);
    text-align: left;
  }
  .list .row.sel {
    border-color: var(--ink);
  }
  .detail {
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding: 10px 12px;
    border: var(--stroke) solid var(--ink);
    border-radius: 14px;
    background: var(--bg-raise);
    min-width: 0;
  }
  .dhead {
    display: flex;
    align-items: center;
    gap: 6px;
  }
  .role {
    flex: 1;
    min-width: 0;
    font-weight: 800;
  }
  input.role {
    height: 30px;
    padding: 0 8px;
  }
  .kinds {
    display: inline-flex;
    flex-wrap: wrap;
    max-width: 100%;
    gap: 2px;
    padding: 3px;
    border-radius: 16px;
    background: var(--bg-hover);
    align-self: flex-start;
  }
  .kinds button,
  .seg button {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    padding: 4px 10px;
    border: 0;
    border-radius: 4px;
    background: none;
    color: var(--fg-soft);
    font-weight: 650;
    font-size: 12.5px;
  }
  .kinds button.sel,
  .seg button.sel {
    background: var(--bg-raise);
    color: var(--fg);
    box-shadow: 0 0 0 1px var(--ink);
  }
  .more {
    display: grid;
    grid-template-columns: minmax(100px, 1fr) 64px;
    gap: 8px;
  }
  .more .wide {
    grid-column: 1 / -1;
  }
  .more label,
  .ctx {
    display: flex;
    flex-direction: column;
    gap: 3px;
    min-width: 0;
  }
  .more .label,
  .ctx .label {
    font-size: 11px;
  }
  .more .field,
  .budgets .field {
    height: 34px;
    padding: 0 8px;
  }
  .budgets {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 8px;
  }
  .budgets label {
    display: flex;
    flex-direction: column;
    gap: 3px;
    min-width: 0;
  }
  .budgets .label {
    font-size: 11px;
  }
  .ctx textarea {
    resize: vertical;
  }
  .check {
    display: flex;
    align-items: flex-start;
    gap: 8px;
    font-size: 12.5px;
  }
  .check input {
    margin-top: 2px;
  }
  .plan {
    padding: 8px 10px;
    border: var(--stroke) solid var(--line);
    border-radius: 12px;
  }
  .check.disabled {
    opacity: 0.6;
  }
  .nogit {
    display: flex;
    flex-direction: column;
    gap: 5px;
    padding: 9px 11px;
    border: var(--stroke) solid var(--line);
    border-radius: 12px;
    background: var(--bg-raise);
  }
  .nogit-head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
    font-size: 12.5px;
  }
  .nogit-head .btn {
    margin-left: auto;
  }
  .nogit p {
    margin: 0;
  }
  .nogit-tips {
    margin: 0;
    padding-left: 16px;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .nogit-tips code {
    font-size: 11px;
  }
  .linkish {
    align-self: flex-start;
    display: inline-flex;
    align-items: center;
    gap: 4px;
    padding: 0;
    border: 0;
    background: none;
    color: var(--fg-soft);
    font-size: 12px;
  }
  .brief {
    margin: 0;
    padding: 8px 10px;
    max-height: 220px;
    overflow: auto;
    white-space: pre-wrap;
    font-size: 11.5px;
    border-radius: 10px;
    background: var(--bg-hover);
  }
  .auto {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .seg {
    display: inline-flex;
    gap: 2px;
    padding: 3px;
    border: 1px solid var(--line);
    border-radius: 6px;
    background: var(--bg-side);
    align-self: flex-start;
  }
  .auto p {
    margin: 0;
  }
  .error {
    margin: 0;
    color: var(--red, #c33);
  }
  .role-presets {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 5px;
    margin-top: 6px;
  }
  .rp-chip {
    display: inline-flex;
    align-items: center;
    border: 1px solid var(--line);
    border-bottom: 2px solid var(--line-strong, var(--line));
    border-radius: 5px;
    background: var(--bg-raise);
    overflow: hidden;
  }
  .rp-add {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    height: 26px;
    padding: 0 9px;
    border: 0;
    background: none;
    color: var(--fg-soft);
    font-size: 12px;
    font-weight: 700;
  }
  .rp-add:hover {
    background: var(--bg-hover);
    color: var(--fg);
  }
  .rp-del {
    display: grid;
    place-items: center;
    width: 22px;
    height: 26px;
    padding: 0;
    border: 0;
    border-left: 1px solid var(--line);
    background: none;
    color: var(--muted);
  }
  .rp-del:hover {
    color: var(--red);
    background: var(--bg-hover);
  }
  .role-fb {
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding-top: 6px;
    border-top: 1px solid var(--line);
  }
  .role-fb-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }
  .role-fb-empty {
    margin: 0;
  }
  .role-fb-list {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .role-fb-step {
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 7px 9px;
    border: 1px solid var(--line);
    border-radius: 5px;
    background: var(--bg);
  }
  .role-fb-top {
    display: flex;
    align-items: center;
    gap: 6px;
  }
  .role-fb-num {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 18px;
    height: 18px;
    border-radius: 3px;
    border: 1px solid var(--line-strong);
    background: var(--bg-side);
    font-size: 10.5px;
    font-weight: 700;
    color: var(--fg-soft);
    flex: none;
  }
  .role-fb-kind {
    height: 28px;
    padding: 0 7px;
    width: auto;
  }
  .role-fb .tiny {
    width: 22px;
    height: 22px;
  }
  .role-fb .grow {
    flex: 1;
  }
</style>
