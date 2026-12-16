<script lang="ts">
  import type { Dev } from '../state.svelte'
  import { kindLabel, kindShort } from '../sessions'
  import { ORCHESTRATOR, fromTemplate, roleSlug, templates } from '../team'
  import type { Member } from '../types'
  import AgentSpec from './AgentSpec.svelte'
  import Icon from './Icon.svelte'

  // The org chart of an orchestra (DESIGN §9.7, §13.1): the orchestrator on
  // top, the roles it hands tasks to below. Each role says which agent,
  // model and effort, how many may run at once, and what it is for.
  let {
    dev,
    members = $bindable(),
    claudeAuto = $bindable(false),
  }: { dev: Dev; members: Member[]; claudeAuto: boolean } = $props()

  const kinds = $derived((dev.info?.agents ?? []).filter((k) => k !== 'shell'))
  const lead = $derived(members.find((m) => m.role === ORCHESTRATOR))
  const others = $derived(members.filter((m) => m.role !== ORCHESTRATOR))
  const claudeBelow = $derived(others.some((m) => m.kind === 'claude'))
  let picked = $state(templates[0].id)

  function use(id: string) {
    picked = id
    members = fromTemplate(templates.find((t) => t.id === id) ?? templates[0])
  }
  function addRole() {
    let n = others.length + 1
    while (members.some((m) => m.role === `role-${n}`)) n++
    members = [...members, { role: `role-${n}`, kind: kinds.includes('agy') ? 'agy' : kinds[0], max: 1 }]
  }
  function remove(m: Member) {
    members = members.filter((x) => x !== m)
  }
</script>

<div class="team">
  <div class="templates" role="radiogroup" aria-label="Start from">
    {#each templates as t (t.id)}
      <button class="tpl" class:sel={picked === t.id} role="radio" aria-checked={picked === t.id} onclick={() => use(t.id)}>
        <span class="tname">{t.name}</span>
        <span class="muted small">{t.hint}</span>
      </button>
    {/each}
  </div>

  <div class="chart">
    {#if lead}
      <div class="node lead">
        {@render head(lead, true)}
      </div>
    {/if}
    <div class="stem" aria-hidden="true"></div>
    <div class="row">
      {#each others as m, i (i)}
        <div class="node">
          {@render head(m, false)}
        </div>
      {/each}
      <button class="node add" onclick={addRole} disabled={members.length >= 8}>
        <Icon name="plus" size={16} /> Add role
      </button>
    </div>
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
          When the orchestrator hands a Claude agent a task, you see it and send it with one tap (also from your phone).
        {/if}
      </p>
    </div>
  {/if}
</div>

{#snippet head(m: Member, top: boolean)}
  <div class="nhead">
    <span class="kind mono">{kindShort[m.kind] ?? m.kind}</span>
    {#if top}
      <span class="role">Orchestrator</span>
    {:else}
      <input
        class="role field"
        aria-label="Role"
        value={m.role}
        onchange={(e) => (m.role = roleSlug(e.currentTarget.value) || m.role)}
      />
      <button class="btn icon rm" title="Remove this role" onclick={() => remove(m)}><Icon name="x" size={14} /></button>
    {/if}
  </div>
  <div class="kinds">
    {#each kinds as k (k)}
      <button class:sel={m.kind === k} onclick={() => (m.kind = k)}>{kindLabel[k] ?? k}</button>
    {/each}
  </div>
  <AgentSpec {dev} kind={m.kind} bind:model={m.model} bind:effort={m.effort} bind:mode={m.mode} />
  {#if !top}
    <div class="more">
      <label class="max">
        <span class="label">At once</span>
        <select class="field" value={m.max ?? 1} onchange={(e) => (m.max = Number(e.currentTarget.value))}>
          {#each [1, 2, 3, 4] as n (n)}<option value={n}>{n}</option>{/each}
        </select>
      </label>
      <label class="note">
        <span class="label">What it does</span>
        <input class="field" maxlength="400" placeholder="e.g. Writes the UI" bind:value={m.note} />
      </label>
    </div>
  {/if}
{/snippet}

<style>
  .team {
    display: flex;
    flex-direction: column;
    gap: 14px;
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
    font-weight: 750;
    font-size: 13px;
  }
  .small {
    font-size: 11.5px;
  }
  .chart {
    display: flex;
    flex-direction: column;
    align-items: center;
  }
  .node {
    display: flex;
    flex-direction: column;
    gap: 8px;
    width: 100%;
    padding: 10px 12px;
    border: var(--stroke) solid var(--line);
    border-radius: 14px;
    background: var(--bg-raise);
    position: relative;
  }
  .node.lead {
    max-width: 360px;
    border-color: var(--ink);
  }
  .stem {
    width: 2px;
    height: 14px;
    background: var(--line);
  }
  .row {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(210px, 1fr));
    gap: 10px;
    width: 100%;
    padding-top: 12px;
    border-top: 2px solid var(--line);
  }
  .row .node::before {
    content: '';
    position: absolute;
    top: -14px;
    left: 50%;
    width: 2px;
    height: 12px;
    background: var(--line);
  }
  .node.add {
    flex-direction: row;
    align-items: center;
    justify-content: center;
    min-height: 60px;
    border-style: dashed;
    color: var(--muted);
    font-weight: 650;
  }
  .nhead {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .kind {
    font-size: 11px;
    color: var(--muted);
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
    grid-template-columns: 70px 1fr;
    gap: 8px;
  }
  .more label {
    display: flex;
    flex-direction: column;
    gap: 3px;
    min-width: 0;
  }
  .more .label {
    font-size: 11px;
  }
  .more .field {
    height: 34px;
    padding: 0 8px;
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
</style>
