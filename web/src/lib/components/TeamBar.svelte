<script lang="ts">
  import { app, type Dev } from '../state.svelte'
  import { agentStateText, ago, kindShort, waitingText, waitsFor } from '../sessions'
  import { ORCHESTRATOR } from '../team'
  import { canClear } from '../clear'
  import type { Agent, Handoff, Member, Session } from '../types'
  import ContextMeter from './ContextMeter.svelte'
  import Dot from './Dot.svelte'
  import Icon from './Icon.svelte'

  // An orchestra at work (DESIGN §9.7, §13.1): its org chart with each role's
  // agents, the tasks the orchestrator handed out, and the ones for Claude
  // agents that wait for the user.
  let {
    dev,
    s,
    onselect,
    onclear,
  }: { dev: Dev; s: Session; onselect: (agent: string) => void; onclear?: (a: Agent) => void } = $props()

  const team = $derived(s.team!)
  const live = $derived(s.agents.filter((a) => a.state !== 'ended' && a.role))
  const handoffs = $derived(s.handoffs ?? [])
  const waiting = $derived(handoffs.filter((h) => h.state === 'approval'))
  const recent = $derived(handoffs.filter((h) => h.state !== 'approval').slice(-6).reverse())
  const lead = $derived(team.members.find((m) => m.role === ORCHESTRATOR))
  const others = $derived(team.members.filter((m) => m.role !== ORCHESTRATOR))
  // On a phone it starts folded; its head still says what waits for you.
  let open = $state(!app.narrow)
  let editing = $state<Record<string, string>>({})
  let busy = $state('')
  let error = $state('')

  const stateText: Record<string, string> = {
    starting: 'starting',
    sent: 'sent',
    working: 'working',
    done: 'done',
    needs_input: 'needs you',
    ended: 'stopped',
    refused: 'not sent',
  }
  const roleName = (r: string) => r[0].toUpperCase() + r.slice(1)

  async function answer(h: Handoff, ok: boolean) {
    busy = h.id
    error = ''
    try {
      await dev.api.approveHandoff(s.id, h.id, ok, ok ? editing[h.id] : undefined)
      delete editing[h.id]
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      busy = ''
    }
  }
</script>

<div class="team" class:open>
  <button class="head" aria-expanded={open} onclick={() => (open = !open)}>
    <Icon name={open ? 'chevron-down' : 'chevron-right'} size={12} />
    <Icon name="network" size={14} />
    <span>Team</span>
    <span class="muted">
      {live.length} running{handoffs.length ? ` · ${handoffs.filter((h) => h.state === 'done').length}/${handoffs.length} tasks done` : ''}
    </span>
    {#if waiting.length}<span class="ask">{waiting.length} to approve</span>{/if}
  </button>

  {#if open}
    <div class="chart">
      {#if lead}{@render node(lead, true)}{/if}
      <span class="arrow" aria-hidden="true">→</span>
      <div class="row">
        {#each others as m (m.role)}{@render node(m, false)}{/each}
      </div>
    </div>

    {#each waiting as h (h.id)}
      <div class="approve">
        <div class="ahead">
          <Icon name="send" size={14} />
          <span><b>Orchestrator</b> → <b>{roleName(h.role)}</b></span>
          <span class="muted small">{ago(h.at)}</span>
        </div>
        {#if editing[h.id] !== undefined}
          <textarea class="field" rows="4" bind:value={editing[h.id]}></textarea>
        {:else}
          <p class="text">{h.text}</p>
        {/if}
        <div class="actions">
          <button class="btn primary" disabled={busy === h.id} onclick={() => answer(h, true)}>Send</button>
          {#if editing[h.id] === undefined}
            <button class="btn" onclick={() => (editing[h.id] = h.text)}>Edit</button>
          {/if}
          <button class="btn" disabled={busy === h.id} onclick={() => answer(h, false)}>Don't send</button>
        </div>
      </div>
    {/each}
    {#if error}<p class="error">{error}</p>{/if}

    {#if recent.length}
      <ul class="tasks">
        {#each recent as h (h.id)}
          <li>
            <button class="task" disabled={!h.to} onclick={() => h.to && onselect(h.to)} title={h.text}>
              <span class="st {h.state}">{stateText[h.state] ?? h.state}</span>
              <span class="who">{roleName(h.role)}</span>
              <span class="what">{h.text}</span>
              <span class="muted small">{ago(h.done_at ?? h.at)}</span>
            </button>
          </li>
        {/each}
      </ul>
    {/if}
  {/if}
</div>

{#snippet node(m: Member, top: boolean)}
  {@const mine = live.filter((a) => a.role === m.role)}
  <div class="node" class:top>
    <span class="nname">
      <span class="mono kind">{kindShort[m.kind] ?? m.kind}</span>
      {top ? 'Orchestrator' : roleName(m.role)}
    </span>
    <span class="muted small">{m.model || 'default'}{!top ? ` · ${mine.length}/${m.max || 1}` : ''}</span>
    {#if mine.length}
      <span class="dots">
        {#each mine as a (a.id)}
          <button class="dot" title={`Open ${m.role} · ${agentStateText(a)}`} onclick={() => onselect(a.id)}
            ><Dot state={a.state} attention={a.attention} waiting={waitsFor(a).length ? waitingText(waitsFor(a)) : ''} /></button
          >
          {#if onclear}<ContextMeter c={a.context} compact onclear={() => onclear(a)} clearable={canClear(a)} />{/if}
        {/each}
      </span>
      {@const w = [...new Set(mine.flatMap(waitsFor))]}
      {#if w.length}<span class="waits small">{waitingText(w)}</span>{/if}
    {/if}
  </div>
{/snippet}

<style>
  .team {
    flex: none;
    border-bottom: 1px solid var(--line);
    font-size: 12.5px;
    color: var(--fg-soft);
  }
  .head {
    display: flex;
    align-items: center;
    gap: 7px;
    width: 100%;
    padding: 6px 12px;
    border: 0;
    background: none;
    color: inherit;
    font-weight: 700;
    text-align: left;
  }
  .ask {
    margin-left: auto;
    padding: 1px 8px;
    border-radius: 999px;
    background: var(--amber);
    color: #fff;
    font-size: 11.5px;
  }
  .chart {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 2px 12px 8px;
    overflow-x: auto;
    scrollbar-width: none;
  }
  .row {
    display: flex;
    gap: 6px;
  }
  .arrow {
    color: var(--muted);
  }
  .node {
    display: flex;
    flex-direction: column;
    gap: 1px;
    flex: none;
    min-width: 110px;
    padding: 6px 10px;
    border: var(--stroke) solid var(--line);
    border-radius: 12px;
    background: var(--bg-raise);
  }
  .node.top {
    border-color: var(--ink);
  }
  .nname {
    display: flex;
    align-items: center;
    gap: 6px;
    color: var(--fg);
    font-weight: 750;
  }
  .kind {
    font-size: 10.5px;
    color: var(--muted);
  }
  .small {
    font-size: 11px;
  }
  .waits {
    color: var(--blue);
  }
  .dots {
    display: flex;
    gap: 2px;
    margin-top: 2px;
  }
  .dot {
    display: grid;
    place-items: center;
    width: 18px;
    height: 18px;
    padding: 0;
    border: 0;
    border-radius: 6px;
    background: none;
  }
  .dot:hover {
    background: var(--bg-hover);
  }
  .approve {
    margin: 0 12px 8px;
    padding: 10px 12px;
    border: var(--stroke) solid var(--amber);
    border-radius: 14px;
    background: var(--bg-raise);
  }
  .ahead {
    display: flex;
    align-items: center;
    gap: 6px;
    color: var(--fg);
  }
  .ahead .small {
    margin-left: auto;
  }
  .text {
    margin: 6px 0;
    max-height: 140px;
    overflow: auto;
    white-space: pre-wrap;
    color: var(--fg);
  }
  textarea {
    width: 100%;
    margin: 6px 0;
    padding: 8px 10px;
    resize: vertical;
  }
  .actions {
    display: flex;
    gap: 6px;
  }
  .actions .btn {
    height: 30px;
    padding: 0 14px;
  }
  .error {
    margin: 0 12px 8px;
    color: var(--red);
  }
  .tasks {
    margin: 0;
    padding: 0 6px 6px;
    list-style: none;
  }
  .task {
    display: flex;
    align-items: center;
    gap: 8px;
    width: 100%;
    padding: 3px 6px;
    border: 0;
    border-radius: 8px;
    background: none;
    color: inherit;
    text-align: left;
  }
  .task:hover:not(:disabled) {
    background: var(--bg-hover);
  }
  .st {
    flex: none;
    min-width: 62px;
    font-weight: 700;
    font-size: 11px;
    color: var(--muted);
  }
  .st.working,
  .st.starting,
  .st.sent {
    color: var(--blue);
  }
  .st.done {
    color: var(--green, var(--fg-soft));
  }
  .st.needs_input {
    color: var(--amber);
  }
  .who {
    flex: none;
    font-weight: 700;
    color: var(--fg);
  }
  .what {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
</style>
