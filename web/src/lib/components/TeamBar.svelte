<script lang="ts">
  import { app, type Dev } from '../state.svelte'
  import { completeRemoteHandoff, dispatchRemoteHandoff, findTargetDevice, isActionableRemote } from '../relay'
  import { agentStateText, ago, kindShort, waitingLabel, waitingText, waitsFor } from '../sessions'
  import { ORCHESTRATOR, inOrder, placed, teamProblem, tidy, withBriefs } from '../team'
  import { canClear } from '../clear'
  import type { Agent, Handoff, Member, Session } from '../types'
  import ContextMeter from './ContextMeter.svelte'
  import Dot from './Dot.svelte'
  import Icon from './Icon.svelte'
  import TeamEditor from './TeamEditor.svelte'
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
  const remoteOpen = $derived(handoffs.filter(isActionableRemote))
  const recent = $derived(
    handoffs
      .filter((h) => h.state !== 'approval' && !isActionableRemote(h))
      .slice(-6)
      .reverse(),
  )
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
  // Live animated edges showing which leads currently have active handoffs.
  const activeEdges = $derived.by(() => {
    const map: Record<string, 'working' | 'approval'> = {}
    for (const h of handoffs) {
      const from = h.by || ORCHESTRATOR
      const key = `${from}>${h.role}`
      if (h.state === 'approval' || h.state === 'remote') map[key] = 'approval'
      else if ((h.state === 'working' || h.state === 'sent' || h.state === 'starting') && map[key] !== 'approval') {
        map[key] = 'working'
      }
    }
    return map
  })

  // Live team editing modal state.
  let editOpen = $state(false)
  let draftMembers = $state<Member[]>([])
  let draftClaudeAuto = $state(false)
  let draftRenames = $state<Record<string, string>>({})
  let savingTeam = $state(false)
  let teamErr = $state('')
  const draftProblem = $derived(editOpen ? teamProblem(draftMembers) : '')

  function openEditTeam() {
    draftMembers = (placed(team.members) ? team.members : tidy(team.members)).map((m) => ({ ...m }))
    draftClaudeAuto = !!team.claude_auto
    draftRenames = {}
    teamErr = ''
    editOpen = true
  }

  async function saveLiveTeam() {
    if (savingTeam || draftProblem) return
    savingTeam = true
    teamErr = ''
    try {
      const next = withBriefs({
        members: draftMembers,
        claude_auto: draftClaudeAuto || undefined,
        plan_first: team.plan_first || undefined,
        blueprint: team.blueprint || undefined,
      })
      await dev.api.updateTeam(s.id, next, Object.keys(draftRenames).length ? draftRenames : undefined)
      await app.refreshDev(dev)
      editOpen = false
      app.notify(
        s.ended_at
          ? 'Team architecture saved. It will apply when you resume this session.'
          : 'Team updated. Tell the orchestrator to run `tofu team` if you added roles.',
        'happy',
      )
    } catch (e) {
      teamErr = e instanceof Error ? e.message : String(e)
    } finally {
      savingTeam = false
    }
  }

  // On a phone it starts folded; its head still says what waits for you.
  let open = $state(!app.narrow)
  let editing = $state<Record<string, string>>({})
  let busy = $state('')
  let error = $state('')

  const stateText: Record<string, string> = {
    remote: 'remote',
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

  async function dispatchRemote(h: Handoff, target: Dev) {
    busy = h.id
    error = ''
    try {
      await dispatchRemoteHandoff(dev, s, h, target)
      await Promise.all([app.refreshDev(dev), app.refreshDev(target)])
      app.notify(`Dispatched ${roleName(h.role)} to ${target.name}`, 'happy')
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      busy = ''
    }
  }

  async function syncRemote(h: Handoff, target: Dev) {
    busy = h.id
    error = ''
    try {
      const done = await completeRemoteHandoff(dev, s, h, target)
      await app.refreshDev(dev)
      if (done) app.notify(`Synced reply from ${target.name}`, 'happy')
      else app.notify(`${roleName(h.role)} on ${target.name} is still working`, 'loaf')
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      busy = ''
    }
  }
</script>

<div class="team" class:open>
  <div class="head-row">
    <button class="head" aria-expanded={open} onclick={() => (open = !open)}>
      <Icon name={open ? 'chevron-down' : 'chevron-right'} size={12} />
      <Icon name="network" size={14} />
      <span>Team</span>
      <span class="muted">
        {live.length} running{handoffs.length ? ` · ${handoffs.filter((h) => h.state === 'done').length}/${handoffs.length} tasks done` : ''}
      </span>
      {#if live.some((a) => a.state === 'needs_input')}<span class="ask">asks you</span>{/if}
      {#if waiting.length}<span class="ask" class:next={live.some((a) => a.state === 'needs_input')}>{waiting.length} to approve</span>{/if}
      {#if remoteOpen.length}<span class="ask remote-pill" class:next={live.some((a) => a.state === 'needs_input') || waiting.length > 0}>{remoteOpen.length} remote</span>{/if}
    </button>
    <button class="edit-btn" title="Edit team roles and org chart" disabled={dev.online === false} onclick={openEditTeam}>
      <Icon name="pencil" size={12} /> Edit team
    </button>
  </div>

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
        <TeamGraph members={chart} height={78} minHeight={200} {activeEdges} label="Team chart: open a role's agent" onselect={openRole}>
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
    {#each remoteOpen as h (h.id)}
      {@const target = h.device ? findTargetDevice(app.devices, h.device) : undefined}
      {@const dispatched = !!h.remote_session && h.state !== 'remote'}
      <div class="remote-card">
        <div class="ahead">
          <Icon name="laptop" size={14} />
          <span><b>{roleName(h.by || ORCHESTRATOR)}</b> → <b>{roleName(h.role)}</b></span>
          <span class="rroute" class:offline={!target}>{dev.name} → {target ? target.name : h.device || 'remote'}</span>
          <span class="muted small">{ago(h.at)}</span>
        </div>
        {#if !target}
          <p class="rwarn"><Icon name="triangle-alert" size={13} /> Target “{h.device || 'unknown'}” is offline or not paired.</p>
        {/if}
        <p class="text">{h.text}</p>
        <div class="actions">
          {#if !dispatched}
            <button class="btn primary" disabled={!target || busy === h.id} onclick={() => target && dispatchRemote(h, target)}>
              Dispatch to {target ? target.name : h.device || 'target'}
            </button>
          {:else}
            <button class="btn primary" disabled={!target || busy === h.id} onclick={() => target && syncRemote(h, target)}>
              Sync reply
            </button>
            {#if target && h.remote_session}
              <button class="btn" onclick={() => (app.route = { name: 'session', device: target.url, id: h.remote_session! })}>
                Open remote session
              </button>
            {/if}
          {/if}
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

{#if editOpen}
  <div class="edit-scrim" role="presentation" onclick={() => (editOpen = false)}></div>
  <div class="edit-sheet surface" role="dialog" aria-label="Edit team">
    <div class="edit-head">
      <h3 class="title">Edit team</h3>
      <button class="btn icon" title="Close" onclick={() => (editOpen = false)}><Icon name="x" /></button>
    </div>
    <div class="edit-body scroll">
      <TeamEditor {dev} project={s.project} live bind:members={draftMembers} bind:claudeAuto={draftClaudeAuto} bind:renames={draftRenames} />
      {#if teamErr}<p class="error">{teamErr}</p>{/if}
    </div>
    <div class="edit-foot">
      {#if draftProblem}<span class="muted small why">{draftProblem}</span>{/if}
      <button class="btn" onclick={() => (editOpen = false)}>Cancel</button>
      <button class="btn primary" disabled={savingTeam || !!draftProblem} onclick={saveLiveTeam}>
        {savingTeam ? 'Saving…' : 'Save team'}
      </button>
    </div>
  </div>
{/if}

{#snippet nodeBody(m: Member)}
  {@const top = m.role === ORCHESTRATOR}
  {@const mine = live.filter((a) => a.role === m.role)}
  {@const asks = asking(m.role).length}
  {@const approve = approving(m.role)}
  {@const w = [...new Set(mine.flatMap(waitsFor))]}
  <span class="nname">
    <span class="mono kind">{kindShort[m.kind] ?? m.kind}</span>
    <span class="rname">{top ? 'Orchestrator' : roleName(m.role)}</span>
    {#if m.device}<span class="dev-pill" title="Runs on {m.device}"><Icon name="laptop" size={10} /> {m.device}</span>{/if}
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
          ><Dot state={a.state} attention={a.attention} waiting={waitingLabel(a)} /></button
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
  .head-row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 4px 6px;
    padding: 2px 10px 2px 0;
  }
  .head {
    flex: 1;
    min-width: 180px;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 5px 7px;
    padding: 5px 12px;
    border: 0;
    background: none;
    color: inherit;
    font-weight: 700;
    text-align: left;
  }
  .head .muted {
    white-space: nowrap;
  }
  .edit-btn {
    flex: none;
    display: inline-flex;
    align-items: center;
    gap: 5px;
    height: 24px;
    padding: 0 9px;
    border: 1px solid var(--line);
    border-radius: 999px;
    background: var(--bg-raise);
    color: var(--fg-soft);
    font-size: 11.5px;
    font-weight: 700;
  }
  .edit-btn:hover {
    border-color: var(--ink);
    color: var(--fg);
  }
  .edit-scrim {
    position: fixed;
    inset: 0;
    z-index: 30;
    background: #2623222e;
    backdrop-filter: blur(1.5px);
  }
  .edit-sheet {
    position: fixed;
    z-index: 31;
    top: 4vh;
    left: 50%;
    transform: translateX(-50%);
    width: min(1040px, calc(100vw - 28px));
    max-height: 92vh;
    display: flex;
    flex-direction: column;
  }
  .edit-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 12px 12px 4px 20px;
  }
  .edit-head h3 {
    margin: 0;
    font-size: 19px;
  }
  .edit-body {
    flex: 1;
    min-height: 0;
    padding: 8px 20px 12px;
  }
  .edit-foot {
    display: flex;
    align-items: center;
    justify-content: flex-end;
    gap: 8px;
    padding: 10px 20px 14px;
    border-top: 1px solid var(--line);
  }
  .edit-foot .why {
    margin-right: auto;
  }
  @media (max-width: 760px) {
    .edit-sheet {
      top: auto;
      bottom: 0;
      width: 100vw;
      max-height: 94dvh;
      border-radius: var(--r-lg) var(--r-lg) 0 0;
      border-bottom: 0;
      padding-bottom: env(safe-area-inset-bottom);
    }
    .edit-head {
      padding: 12px 10px 4px 14px;
    }
    .edit-body {
      padding: 8px 14px 12px;
    }
    .edit-foot {
      padding: 10px 14px 14px;
      flex-wrap: wrap;
    }
  }
  .ask {
    margin-left: auto;
    padding: 1px 8px;
    border-radius: 999px;
    background: var(--amber);
    color: #fff;
    font-size: 11.5px;
    white-space: nowrap;
  }
  .ask.next {
    margin-left: 4px;
  }
  .ask.remote-pill {
    background: var(--blue);
  }
  .dev-pill {
    display: inline-flex;
    align-items: center;
    gap: 3px;
    flex: none;
    max-width: 68px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    padding: 0 5px;
    border: 1px solid color-mix(in srgb, var(--blue) 40%, var(--line));
    border-radius: 999px;
    background: color-mix(in srgb, var(--blue) 10%, transparent);
    color: var(--blue);
    font-size: 10px;
    font-weight: 700;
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
  .remote-card {
    margin: 0 12px 8px;
    padding: 10px 12px;
    border: var(--stroke) solid var(--blue);
    border-radius: 14px;
    background: var(--bg-raise);
  }
  .rroute {
    padding: 1px 7px;
    border: 1px solid var(--line);
    border-radius: 999px;
    background: var(--bg);
    color: var(--fg-soft);
    font-size: 11px;
    font-weight: 650;
  }
  .rroute.offline {
    border-color: color-mix(in srgb, var(--red) 50%, var(--line));
    color: var(--red);
  }
  .rwarn {
    display: flex;
    align-items: center;
    gap: 5px;
    margin: 6px 0 0;
    color: var(--red);
    font-size: 11.5px;
    font-weight: 650;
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
    flex-wrap: wrap;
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
