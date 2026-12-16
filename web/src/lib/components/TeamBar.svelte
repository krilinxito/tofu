<script lang="ts">
  import { app, type Dev } from '../state.svelte'
  import { agentStateText, ago, kindShort, waitingText, waitsFor } from '../sessions'
  import { ORCHESTRATOR, inOrder, placed, tidy } from '../team'
  import { canClear } from '../clear'
  import type { Agent, Handoff, Member, Session } from '../types'
  import ContextMeter from './ContextMeter.svelte'
  import Dot from './Dot.svelte'
  import Icon from './Icon.svelte'
  import TeamGraph from './TeamGraph.svelte'

  // An orchestra at work (DESIGN §9.7, §13.1, ADR 0025): its org chart as a
  // graph with each role's agents, flagged when one asks the user something
  // (a tap opens its tab, where the question is answered), the subagents at
  // work, the tasks handed out, and the ones for Claude agents that wait for
  // the user.
  let {
    dev,
    s,
    onselect,
    onclear,
  }: { dev: Dev; s: Session; onselect: (agent: string, sub?: string) => void; onclear?: (a: Agent) => void } = $props()

  const team = $derived(s.team!)
  const live = $derived(s.agents.filter((a) => a.state !== 'ended' && a.role))
  const handoffs = $derived(s.handoffs ?? [])
  const waiting = $derived(handoffs.filter((h) => h.state === 'approval'))
  const recent = $derived(handoffs.filter((h) => h.state !== 'approval').slice(-6).reverse())
  const chart = $derived(placed(team.members) ? team.members : tidy(team.members))
  // Subagents at work inside the team's agents (DESIGN §9.5).
  const subs = $derived(live.flatMap((a) => (a.subagents ?? []).filter((x) => x.state !== 'ended').map((x) => ({ a, x }))))
  const asking = (role: string) => live.filter((a) => a.role === role && a.state === 'needs_input')
  const approving = (role: string) => waiting.filter((h) => h.role === role).length
  const memberOf = (role: string) => team.members.find((m) => m.role === role)
  let showBrief = $state<Record<string, boolean>>({})

  /** A tap on a role opens the agent that needs the user, else its first. */
  function openRole(role: string) {
    const mine = live.filter((a) => a.role === role)
    const a = mine.find((x) => x.state === 'needs_input') ?? mine[0]
    if (a) onselect(a.id)
  }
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
    {#if live.some((a) => a.state === 'needs_input')}<span class="ask">asks you</span>{/if}
    {#if waiting.length}<span class="ask" class:next={live.some((a) => a.state === 'needs_input')}>{waiting.length} to approve</span>{/if}
  </button>

  {#if open}
    {#if app.narrow}
      <ul class="list" aria-label="Team chart">
        {#each inOrder(chart) as { m, depth } (m.role)}
          <li style:padding-left="{depth * 14}px">
            <div class="lnode" role="button" tabindex="0" onclick={() => openRole(m.role)} onkeydown={(e) => e.key === 'Enter' && openRole(m.role)}>
              {@render node(m)}
            </div>
          </li>
        {/each}
      </ul>
    {:else}
      <div class="graph">
        <TeamGraph members={chart} height={78} label="Team chart: open a role's agent" onselect={openRole}>
          {#snippet node(m)}{@render nodeBody(m)}{/snippet}
        </TeamGraph>
      </div>
    {/if}

    {#if subs.length}
      <ul class="subs" aria-label="Subagents at work">
        {#each subs as { a, x } (a.id + x.id)}
          <li>
            <button class="task" onclick={() => onselect(a.id, x.id)} title="Read what it does">
              <span class="st working">subagent</span>
              <span class="who">{a.role ? roleName(a.role) : ''}</span>
              <span class="what">{x.description || x.type || 'Subagent'}</span>
              <span class="muted small">{ago(x.started_at)}</span>
            </button>
          </li>
        {/each}
      </ul>
    {/if}

    {#each waiting as h (h.id)}
      <div class="approve">
        <div class="ahead">
          <Icon name="send" size={14} />
          <span><b>{roleName(h.by || ORCHESTRATOR)}</b> → <b>{roleName(h.role)}</b></span>
          <span class="muted small">{ago(h.at)}</span>
        </div>
        {#if editing[h.id] !== undefined}
          <textarea class="field" rows="4" bind:value={editing[h.id]}></textarea>
        {:else}
          <p class="text">{h.text}</p>
        {/if}
        {#if !h.to && memberOf(h.role)?.brief}
          <button class="linkish" aria-expanded={!!showBrief[h.id]} onclick={() => (showBrief[h.id] = !showBrief[h.id])}>
            <Icon name={showBrief[h.id] ? 'chevron-down' : 'chevron-right'} size={12} /> A new {h.role} gets its role's brief first
          </button>
          {#if showBrief[h.id]}<pre class="rbrief">{memberOf(h.role)?.brief}</pre>{/if}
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

{#snippet nodeBody(m: Member)}
  {@const top = m.role === ORCHESTRATOR}
  {@const mine = live.filter((a) => a.role === m.role)}
  {@const asks = asking(m.role).length}
  {@const approve = approving(m.role)}
  {@const w = [...new Set(mine.flatMap(waitsFor))]}
  <span class="nname">
    <span class="mono kind">{kindShort[m.kind] ?? m.kind}</span>
    <span class="rname">{top ? 'Orchestrator' : roleName(m.role)}</span>
    {#if asks}<span class="flag ask-flag" title="An agent of this role asks you something: tap to answer">asks you</span>
    {:else if approve}<span class="flag" title="Tasks for it wait for your approval">{approve} to approve</span>{/if}
  </span>
  <span class="muted small line">
    {#if w.length}<span class="waits">{waitingText(w)}</span>{:else}{m.model || 'default'}{!top ? ` · ${mine.length}/${m.max || 1}` : ''}{/if}
  </span>
  {#if mine.length}
    <span class="dots">
      {#each mine as a (a.id)}
        <button class="dot" data-nodrag title={`Open ${m.role} · ${agentStateText(a)}`} onclick={() => onselect(a.id)}
          ><Dot state={a.state} attention={a.attention} waiting={waitsFor(a).length ? waitingText(waitsFor(a)) : ''} /></button
        >
        {#if onclear}<span data-nodrag><ContextMeter c={a.context} compact onclear={() => onclear(a)} clearable={canClear(a)} /></span>{/if}
      {/each}
      {#if mine.some((a) => a.subagents?.some((x) => x.state !== 'ended'))}
        <span class="muted small" title="Subagents at work">+{mine.reduce((n, a) => n + (a.subagents?.filter((x) => x.state !== 'ended').length ?? 0), 0)} sub</span>
      {/if}
    </span>
  {/if}
{/snippet}

{#snippet node(m: Member)}{@render nodeBody(m)}{/snippet}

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
  .ask.next {
    margin-left: 4px;
  }
  .graph {
    padding: 2px 12px 8px;
  }
  .graph :global(.scroll) {
    max-height: 260px;
  }
  .list {
    margin: 0;
    padding: 2px 12px 8px;
    list-style: none;
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .lnode {
    display: flex;
    flex-direction: column;
    gap: 1px;
    padding: 6px 10px;
    border: var(--stroke) solid var(--line);
    border-radius: 12px;
    background: var(--bg-raise);
  }
  .rname {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .flag {
    margin-left: auto;
    flex: none;
    padding: 0 6px;
    border-radius: 999px;
    background: var(--bg-hover);
    font-size: 10.5px;
    font-weight: 700;
    color: var(--amber);
  }
  .ask-flag {
    background: var(--amber);
    color: #fff;
  }
  .line {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .subs {
    margin: 0;
    padding: 0 6px 4px;
    list-style: none;
  }
  .linkish {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    padding: 0;
    border: 0;
    background: none;
    color: var(--fg-soft);
    font-size: 12px;
  }
  .rbrief {
    margin: 4px 0;
    padding: 6px 8px;
    max-height: 160px;
    overflow: auto;
    white-space: pre-wrap;
    font-size: 11px;
    border-radius: 8px;
    background: var(--bg-hover);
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
