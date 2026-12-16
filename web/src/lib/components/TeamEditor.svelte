<script lang="ts">
  import { untrack } from 'svelte'
  import { app, type Dev } from '../state.svelte'
  import { dialog } from '../dialog.svelte'
  import { kindLabel, kindShort } from '../sessions'
  import {
    MAX_CONTEXT,
    ORCHESTRATOR,
    architecture,
    canReport,
    fromTemplate,
    inOrder,
    leadOf,
    placed,
    renamed,
    reportsOf,
    roleBrief,
    roleSlug,
    templates,
    tidy,
    withoutRole,
  } from '../team'
  import type { Blueprint, Member } from '../types'
  import AgentSpec from './AgentSpec.svelte'
  import Icon from './Icon.svelte'
  import TeamGraph from './TeamGraph.svelte'

  // The org chart of an orchestra (DESIGN §9.7, §13.1, ADR 0025): a graph of
  // roles, each under the lead that hands it tasks. Roles under the same
  // lead work side by side. It starts from a template or a saved blueprint
  // (this device's or the project's), and can be saved as one: the
  // architecture only, no goal.
  let {
    dev,
    project = '',
    members = $bindable(),
    claudeAuto = $bindable(false),
    planFirst = $bindable(false),
    blueprint = $bindable(''),
  }: {
    dev: Dev
    project?: string
    members: Member[]
    claudeAuto: boolean
    planFirst: boolean
    blueprint?: string // the name of the blueprint it came from
  } = $props()

  const kinds = $derived((dev.info?.agents ?? []).filter((k) => k !== 'shell'))
  const claudeBelow = $derived(members.some((m) => m.role !== ORCHESTRATOR && m.kind === 'claude'))
  let picked = $state(`t:${templates[0].id}`)
  let selected = $state(ORCHESTRATOR)
  let saved = $state<Blueprint[]>([])
  let shared = $state<Blueprint[]>([])
  let busy = $state(false)
  let error = $state('')
  let showBrief = $state(false)

  const sel = $derived(members.find((m) => m.role === selected))
  const current = $derived(saved.find((b) => `d:${b.id}` === picked))
  const leads = $derived(sel ? members.filter((m) => m.role === leadOf(sel) || canReport(members, m.role, sel.role)) : [])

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
    } catch (e) {
      saved = [] // an older daemon has none
    }
    try {
      shared = p ? await d.api.projectBlueprints(p) : []
    } catch {
      shared = []
    }
  }

  function useTeam(id: string, ms: Member[], plan = false, name = '') {
    picked = id
    members = placed(ms) ? ms.map((m) => ({ ...m })) : tidy(ms)
    planFirst = plan
    blueprint = name
    selected = ORCHESTRATOR
  }
  const useBlueprint = (prefix: string, b: Blueprint) => useTeam(`${prefix}:${b.id}`, b.team.members, !!b.team.plan_first, b.name)

  function update(role: string, change: Partial<Member>) {
    members = members.map((m) => (m.role === role ? { ...m, ...change } : m))
  }

  function addRole() {
    let n = members.length
    while (members.some((m) => m.role === `role-${n}`)) n++
    const role = `role-${n}`
    const lead = sel && canReport([...members, { role, kind: 'agy' }], sel.role, role) ? sel.role : ORCHESTRATOR
    const l = members.find((m) => m.role === lead)
    const below = reportsOf(members, lead)
    const x = below.length ? Math.max(...below.map((m) => m.x ?? 0)) + 196 : (l?.x ?? 12)
    members = [
      ...members,
      { role, kind: kinds.includes('agy') ? 'agy' : kinds[0], max: 1, reports_to: lead === ORCHESTRATOR ? '' : lead, x, y: (l?.y ?? 12) + 104 },
    ]
    selected = role
  }

  function remove(role: string) {
    members = withoutRole(members, role)
    selected = ORCHESTRATOR
  }

  function rename(from: string, value: string) {
    const to = roleSlug(value)
    if (!to || to === from || to === ORCHESTRATOR || members.some((m) => m.role === to)) return
    members = renamed(members, from, to)
    selected = to
  }

  function connect(lead: string, report: string) {
    update(report, { reports_to: lead === ORCHESTRATOR ? '' : lead })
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

  const arch = () => architecture({ members, plan_first: planFirst })

  const saveAs = () =>
    act(async () => {
      const name = await dialog.text({ title: 'Save as a blueprint', body: 'The roles, who reports to whom and their instructions. No goal.', input: blueprint, ok: 'Save' })
      if (!name?.trim()) return
      const b = await dev.api.saveBlueprint({ name: name.trim(), team: arch() })
      saved = await dev.api.blueprints()
      picked = `d:${b.id}`
      blueprint = b.name
    })

  const saveChanges = () =>
    act(async () => {
      if (!current) return
      await dev.api.saveBlueprint({ name: current.name, team: arch() }, current.id)
      saved = await dev.api.blueprints()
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
        input: blueprint || current?.name || '',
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
    })
</script>

<div class="team">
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

  <div class="bar">
    <button class="btn small" onclick={addRole} disabled={members.length >= 8}><Icon name="plus" size={13} /> Add role</button>
    <button class="btn small" onclick={() => (members = tidy(members))} title="Line the chart up as a tree"><Icon name="workflow" size={13} /> Tidy</button>
    <span class="grow"></span>
    {#if current}
      <button class="btn small" disabled={busy} onclick={saveChanges} title="Save the chart into “{current.name}”">Save changes</button>
      <button class="btn icon small" disabled={busy} onclick={renameBlueprint} title="Rename the blueprint" aria-label="Rename the blueprint"><Icon name="pencil" size={13} /></button>
      <button class="btn icon small" disabled={busy} onclick={deleteBlueprint} title="Delete the blueprint" aria-label="Delete the blueprint"><Icon name="trash-2" size={13} /></button>
    {/if}
    <button class="btn small" disabled={busy} onclick={saveAs}>Save as blueprint</button>
    {#if project}
      <button class="btn icon small" disabled={busy} onclick={exportBlueprint} title="Put this blueprint in the project (.tofu/blueprints)" aria-label="Put this blueprint in the project"><Icon name="folder" size={13} /></button>
    {/if}
  </div>
  {#if error}<p class="error small">{error}</p>{/if}

  {#if app.narrow}
    <ul class="list" aria-label="Team chart">
      {#each inOrder(members) as { m, depth } (m.role)}
        <li style:padding-left="{depth * 16}px">
          <button class="row" class:sel={selected === m.role} onclick={() => (selected = m.role)}>{@render card(m)}</button>
        </li>
      {/each}
    </ul>
  {:else}
    <TeamGraph
      {members}
      {selected}
      editable
      label="Team chart: drag a card to move it, drag its dot onto another card to make that one report to it"
      onselect={(r) => (selected = r)}
      onmove={(r, x, y) => update(r, { x, y })}
      onconnect={connect}
    >
      {#snippet node(m)}{@render card(m)}{/snippet}
    </TeamGraph>
    <p class="muted small hint">Drag a card to move it. Drag the dot under a card onto another to make that one report to it. Roles under the same lead work side by side.</p>
  {/if}

  {#if sel}
    {@const top = sel.role === ORCHESTRATOR}
    {@const i = members.indexOf(sel)}
    <div class="detail">
      <div class="dhead">
        <span class="kind mono">{kindShort[sel.kind] ?? sel.kind}</span>
        {#if top}
          <span class="role">Orchestrator</span>
        {:else}
          {#key sel.role}
            <input class="role field" aria-label="Role" value={sel.role} onchange={(e) => rename(sel.role, e.currentTarget.value)} />
          {/key}
          <button class="btn icon" title="Remove this role" aria-label="Remove this role" onclick={() => remove(sel.role)}><Icon name="x" size={14} /></button>
        {/if}
      </div>
      <div class="kinds">
        {#each kinds as k (k)}
          <button class:sel={sel.kind === k} onclick={() => update(sel.role, { kind: k, model: undefined, effort: undefined, mode: undefined })}>{kindLabel[k] ?? k}</button>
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
              {#each [1, 2, 3, 4] as n (n)}<option value={n}>{n}</option>{/each}
            </select>
          </label>
          <label class="wide">
            <span class="label">What it does</span>
            <input class="field" maxlength="400" placeholder="e.g. Writes the UI" value={sel.note ?? ''} oninput={(e) => update(sel.role, { note: e.currentTarget.value })} />
          </label>
        </div>
      {/if}
      <label class="ctx">
        <span class="label">Instructions <span class="muted small">(optional: how it should work, what it must know)</span></span>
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
      {#if !top}
        <button class="linkish" aria-expanded={showBrief} onclick={() => (showBrief = !showBrief)}>
          <Icon name={showBrief ? 'chevron-down' : 'chevron-right'} size={12} /> What a new {sel.role} gets before its first task
        </button>
        {#if showBrief}<pre class="brief">{roleBrief({ members, claude_auto: claudeAuto, plan_first: planFirst }, sel)}</pre>{/if}
      {/if}
    </div>
  {/if}

  <label class="check plan">
    <input type="checkbox" bind:checked={planFirst} />
    <span>
      <b>Plan first.</b>
      <span class="muted">The orchestrator asks you questions until the architecture is settled, writes the plan down and waits for your OK before it hands out work.</span>
    </span>
  </label>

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
    <span class="mono kind">{kindShort[m.kind] ?? m.kind}</span>
    <span class="rname">{m.role === ORCHESTRATOR ? 'Orchestrator' : m.role}</span>
    {#if m.subagents}<span class="flag" title="May use subagents">+sub</span>{/if}
  </span>
  <span class="muted small sub">
    {m.model || 'default model'}{m.role !== ORCHESTRATOR && (m.max ?? 1) > 1 ? ` · ×${m.max}` : ''}{m.context?.trim() ? ' · instructions' : ''}
  </span>
{/snippet}

<style>
  .team {
    display: flex;
    flex-direction: column;
    gap: 10px;
  }
  .from {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .templates {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(150px, 1fr));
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
  .hint {
    margin: -4px 0 0;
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
    gap: 4px;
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
  }
  .dhead {
    display: flex;
    align-items: center;
    gap: 8px;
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
    gap: 2px;
    padding: 3px;
    border-radius: 999px;
    background: var(--bg-hover);
    align-self: flex-start;
  }
  .kinds button,
  .seg button {
    padding: 3px 10px;
    border: 0;
    border-radius: 999px;
    background: none;
    color: var(--fg-soft);
    font-weight: 650;
    font-size: 12.5px;
  }
  .kinds button.sel,
  .seg button.sel {
    background: var(--bg-raise);
    color: var(--fg);
    box-shadow: 0 0 0 var(--stroke) var(--ink);
  }
  .more {
    display: grid;
    grid-template-columns: minmax(110px, 1fr) 70px 2fr;
    gap: 8px;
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
  .more .field {
    height: 34px;
    padding: 0 8px;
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
    border-radius: 999px;
    background: var(--bg-hover);
    align-self: flex-start;
  }
  .auto p {
    margin: 0;
  }
  .error {
    margin: 0;
    color: var(--danger, #c33);
  }
  @media (max-width: 560px) {
    .more {
      grid-template-columns: 1fr 70px;
    }
    .more .wide {
      grid-column: 1 / -1;
    }
  }
</style>
