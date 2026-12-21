<script lang="ts">
  import { app, type Dev } from '../state.svelte'
  import { dialog } from '../dialog.svelte'
  import { completeRemoteHandoff, dispatchRemoteHandoff, findTargetDevice, isActionableRemote } from '../relay'
  import { agentStateText, ago, kindLabel, waitingLabel, waitingText, waitsFor } from '../sessions'
  import { ORCHESTRATOR, architecture, inOrder, placed, teamProblem, tidy, withBriefs } from '../team'
  import { canClear } from '../clear'
  import type { Agent, Handoff, Member, Session, Tokens } from '../types'
  import AgentIcon from './AgentIcon.svelte'
  import ContextMeter from './ContextMeter.svelte'
  import Dot from './Dot.svelte'
  import Icon from './Icon.svelte'
  import TeamEditor from './TeamEditor.svelte'
  import TeamGraph, { type EdgeActivity, type NodeLiveState } from './TeamGraph.svelte'

  // An orchestra at work (DESIGN §9.7, §13.1, ADR 0025, ADR 0028): live
  // animated task-flow graph, X-ray team spend meter, shared session board
  // (notes), approval/remote cards, and clickable file chips per handoff.
  let {
    dev,
    s,
    onselect,
    onclear,
    onopenfile,
  }: {
    dev: Dev
    s: Session
    onselect: (agent: string, sub?: string) => void
    onclear?: (a: Agent) => void
    onopenfile?: (path: string) => void
  } = $props()

  const team = $derived(s.team!)
  const live = $derived(s.agents.filter((a) => a.state !== 'ended' && a.role))
  const handoffs = $derived(s.handoffs ?? [])
  const notes = $derived(s.notes ?? [])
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
  let boardOpen = $state(false)
  let noteDraft = $state('')
  let noteBusy = $state(false)

  // Tick every 3s so recently completed "returning" edge animations settle smoothly.
  let nowSec = $state(Math.floor(Date.now() / 1000))
  $effect(() => {
    const t = window.setInterval(() => {
      nowSec = Math.floor(Date.now() / 1000)
    }, 3000)
    return () => clearInterval(t)
  })

  const sumTok = (t?: Tokens) => (t ? t.input + t.output + t.cache_read + t.cache_write : 0)
  const shortTok = (n: number) => (n >= 1_000_000 ? `${(n / 1_000_000).toFixed(1)}M` : n >= 1_000 ? `${Math.round(n / 1_000)}k` : `${n}`)
  const clipText = (t: string, max = 22) => {
    const clean = t.replace(/\s+/g, ' ').trim()
    return clean.length <= max ? clean : clean.slice(0, max - 1) + '…'
  }

  // Team-wide spend X-ray across all agents of this session.
  const teamSpend = $derived.by(() => {
    let claudePct = 0
    let agyPct = 0
    let tokens = 0
    for (const a of s.agents) {
      if (a.kind === 'claude') claudePct += a.usage?.share_5h ?? 0
      else if (a.kind === 'agy') agyPct += a.usage?.share_5h ?? 0
      tokens += sumTok(a.usage?.tokens)
    }
    const parts: string[] = []
    if (claudePct >= 0.5) parts.push(`Claude ${Math.round(claudePct)}%`)
    if (agyPct >= 0.5) parts.push(`Gemini ${Math.round(agyPct)}%`)
    if (tokens > 0) parts.push(`${shortTok(tokens)} tok`)
    return parts.join(' · ')
  })

  /** A tap on a role opens the agent that needs the user, else its first. */
  function openRole(role: string) {
    const mine = live.filter((a) => a.role === role)
    const a = mine.find((x) => x.state === 'needs_input') ?? mine[0]
    if (a) onselect(a.id)
  }

  // Live animated edges showing tasks flowing down (working), answers flowing
  // back up (returning), and blocked/approval states with midpoint task pills.
  const activeEdges = $derived.by(() => {
    const map: Record<string, EdgeActivity> = {}
    const counts: Record<string, number> = {}
    for (const h of handoffs) {
      const from = h.by || ORCHESTRATOR
      const key = `${from}>${h.role}`
      if (h.state === 'approval' || h.state === 'remote') {
        map[key] = {
          state: 'approval',
          label: h.state === 'remote' ? 'Remote' : 'Approve?',
          title: h.text,
          count: (counts[key] = (counts[key] ?? 0) + 1),
        }
      } else if (h.state === 'needs_input') {
        const why = h.reason === 'budget' ? 'Budget cap' : h.reason === 'auth' ? 'Sign in' : 'Needs you'
        if (map[key]?.state !== 'approval') {
          map[key] = { state: 'needs_input', label: why, title: h.text, count: (counts[key] = (counts[key] ?? 0) + 1) }
        }
      } else if (h.state === 'working' || h.state === 'sent' || h.state === 'starting') {
        counts[key] = (counts[key] ?? 0) + 1
        if (map[key]?.state !== 'approval' && map[key]?.state !== 'needs_input') {
          map[key] = {
            state: 'working',
            label: `→ ${clipText(h.text, 20)}`,
            title: h.text,
            count: counts[key],
          }
        }
      } else if (h.state === 'done' && h.done_at && nowSec - h.done_at <= 15) {
        if (!map[key]) {
          const fl = h.files?.length ? `✓ ${h.files.length} ${h.files.length === 1 ? 'file' : 'files'}` : '✓ done'
          map[key] = { state: 'returning', label: fl, title: h.files?.length ? `Changed: ${h.files.join(', ')}` : h.text }
        }
      }
    }
    return map
  })

  // Per-role live visual state for pulsing node rings.
  const nodeStates = $derived.by(() => {
    const map: Record<string, NodeLiveState> = {}
    for (const m of team.members) {
      const mine = live.filter((a) => a.role === m.role)
      if (mine.some((a) => a.state === 'needs_input' || a.state === 'over_limit' || a.state === 'auth_required')) {
        map[m.role] = 'needs_input'
      } else if (mine.some((a) => waitsFor(a).length > 0)) {
        map[m.role] = 'waiting'
      } else if (mine.some((a) => a.state === 'working' || a.state === 'starting')) {
        map[m.role] = 'working'
      } else if (handoffs.some((h) => h.role === m.role && h.state === 'done' && h.done_at && nowSec - h.done_at <= 15)) {
        map[m.role] = 'done'
      }
    }
    return map
  })

  // Live team editing modal state.
  let editOpen = $state(false)
  let draftMembers = $state<Member[]>([])
  let draftClaudeAuto = $state(false)
  let draftPlanFirst = $state(false)
  let draftBlueprint = $state('')
  let draftRenames = $state<Record<string, string>>({})
  let savingTeam = $state(false)
  let savingBlueprint = $state(false)
  let disbanding = $state(false)
  let teamErr = $state('')
  const sessionProject = $derived(dev.projects?.find((p) => p.id === s.project))
  const isGit = $derived(sessionProject ? sessionProject.vcs === 'git' : true)
  const draftProblem = $derived(
    editOpen
      ? !isGit && draftMembers.some((m) => m.worktree)
        ? 'A role has “Own git worktree” enabled, which needs local git (initialize git or turn it off).'
        : teamProblem(draftMembers)
      : '',
  )

  async function initLocalGit() {
    const { result } = await dev.api.initProjectGit(s.project)
    await app.loadProjects(dev, true)
    const skipped = result.skipped_large?.length
      ? ` · ${result.skipped_large.length} heavy file(s) (> 5 MB) kept local only`
      : ''
    app.notify(`Local git ready on ${result.branch}: ${result.committed_files} file(s) versioned${skipped}`, 'happy')
  }

  function openEditTeam() {
    draftMembers = (placed(team.members) ? team.members : tidy(team.members)).map((m) => ({ ...m }))
    draftClaudeAuto = !!team.claude_auto
    draftPlanFirst = !!team.plan_first
    draftBlueprint = team.blueprint ?? ''
    draftRenames = {}
    teamErr = ''
    editOpen = true
  }

  async function saveSessionBlueprint() {
    if (savingBlueprint || dev.online === false) return
    const name = await dialog.text({
      title: 'Save as a blueprint',
      body: 'The roles, who reports to whom and their instructions. No goal and no project.',
      input: team.blueprint || s.title || '',
      ok: 'Save',
    })
    const trimmed = name?.trim()
    if (!trimmed) return
    savingBlueprint = true
    error = ''
    try {
      const existing = (await dev.api.blueprints().catch(() => [])).find((b) => b.name === trimmed)
      let updateId: string | undefined
      if (existing) {
        const replace = await dialog.confirm({
          title: `Update “${existing.name}”?`,
          body: 'A blueprint with this name already exists on this device. Replace it with this session’s workflow?',
          ok: 'Update',
        })
        if (!replace) return
        updateId = existing.id
      }
      const b = await dev.api.saveBlueprint({ name: trimmed, team: architecture({ ...team, members: chart }) }, updateId)
      app.notify(updateId ? `Updated blueprint “${b.name}”` : `Saved blueprint “${b.name}”`, 'happy')
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      savingBlueprint = false
    }
  }

  async function disbandTeam() {
    if (disbanding || dev.online === false) return
    const ok = await dialog.confirm({
      title: 'Disband temporary team?',
      body: 'Stops temporary worker agents and returns this session to solo mode. Your main agent and conversation stay open.',
      ok: 'Disband',
      danger: true,
    })
    if (!ok) return
    disbanding = true
    error = ''
    try {
      await dev.api.disbandTeam(s.id)
      await app.refreshDev(dev)
      app.notify('Temporary team disbanded', 'loaf')
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      disbanding = false
    }
  }

  async function saveLiveTeam() {
    if (savingTeam || draftProblem) return
    savingTeam = true
    teamErr = ''
    try {
      const next = withBriefs(
        {
          members: draftMembers,
          claude_auto: draftClaudeAuto || undefined,
          plan_first: draftPlanFirst || undefined,
          blueprint: draftBlueprint || undefined,
        },
        isGit,
      )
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

  async function pinNote() {
    const text = noteDraft.trim()
    if (!text || noteBusy) return
    noteBusy = true
    error = ''
    try {
      await dev.api.addSessionNote(s.id, text)
      noteDraft = ''
      await app.refreshDev(dev)
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      noteBusy = false
    }
  }

  async function removeNote(id: string) {
    error = ''
    try {
      await dev.api.deleteSessionNote(s.id, id)
      await app.refreshDev(dev)
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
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
    canceled: 'canceled',
  }
  const handoffStateLabel = (h: Handoff) => {
    if (h.state === 'needs_input') {
      if (h.reason === 'budget') return 'budget cap'
      if (h.reason === 'auth') return 'sign in'
    }
    return stateText[h.state] ?? h.state
  }
  const roleName = (r: string) => (r ? r[0].toUpperCase() + r.slice(1) : '')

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
      {#if team.temporary}<span class="temp-pill">Temporary</span>{/if}
      <span class="muted">
        {live.length} running{handoffs.length ? ` · ${handoffs.filter((h) => h.state === 'done').length}/${handoffs.length} done` : ''}
      </span>
      {#if teamSpend}
        <span class="spend mono" title="Total spend across all agents in this team session">{teamSpend}</span>
      {/if}
      {#if live.some((a) => a.state === 'needs_input')}<span class="ask">asks you</span>{/if}
      {#if waiting.length}<span class="ask" class:next={live.some((a) => a.state === 'needs_input')}>{waiting.length} to approve</span>{/if}
      {#if remoteOpen.length}<span class="ask remote-pill" class:next={live.some((a) => a.state === 'needs_input') || waiting.length > 0}>{remoteOpen.length} remote</span>{/if}
    </button>
    <button
      class="edit-btn"
      class:active={boardOpen || notes.length > 0}
      title="Shared team board (notes, contracts, asset paths)"
      onclick={() => {
        open = true
        boardOpen = !boardOpen
      }}
    >
      Board{#if notes.length} ({notes.length}){/if}
    </button>
    <button
      class="edit-btn"
      title="Save this workflow as a reusable blueprint"
      disabled={dev.online === false || savingBlueprint}
      onclick={saveSessionBlueprint}
    >
      <Icon name="workflow" size={12} /> Save blueprint
    </button>
    <button class="edit-btn" title="Edit team roles and org chart" disabled={dev.online === false} onclick={openEditTeam}>
      <Icon name="pencil" size={12} /> Edit team
    </button>
    {#if team.temporary}
      <button class="edit-btn danger-pill" title="Stop temporary workers and return to solo mode" disabled={dev.online === false || disbanding} onclick={disbandTeam}>
        <Icon name="x" size={12} /> {disbanding ? 'Disbanding…' : 'Disband'}
      </button>
    {/if}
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
        <TeamGraph members={chart} height={86} minHeight={216} {activeEdges} {nodeStates} label="Team chart: open a role's agent" onselect={openRole}>
          {#snippet node(m)}{@render nodeBody(m)}{/snippet}
        </TeamGraph>
      </div>
    {/if}

    {#if boardOpen || notes.length > 0}
      <div class="board">
        <div class="board-head">
          <span class="btitle">Shared board</span>
          <span class="muted small">Contracts, asset paths &amp; rules visible to every role via <code>tofu team</code></span>
        </div>
        {#if notes.length}
          <ul class="notes">
            {#each notes as n (n.id)}
              <li>
                <span class="nby mono">{n.by}</span>
                <span class="ntext">{n.text}</span>
                <button class="ndel" title="Remove note" aria-label="Remove note" onclick={() => removeNote(n.id)}>
                  <Icon name="x" size={11} />
                </button>
              </li>
            {/each}
          </ul>
        {/if}
        <form
          class="note-form"
          onsubmit={(e) => {
            e.preventDefault()
            pinNote()
          }}
        >
          <input
            class="field"
            maxlength="500"
            placeholder="Pin a shared note (e.g. sword.obj: scale 0.5, pivot at handle; EquipSword event)…"
            bind:value={noteDraft}
          />
          <button class="btn small" type="submit" disabled={noteBusy || !noteDraft.trim()}>Pin</button>
        </form>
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
            <button class="task" disabled={!h.to} onclick={() => h.to && onselect(h.to)} title={h.files?.length ? `${h.text}\nFiles: ${h.files.join(', ')}` : h.text}>
              <span class="st {h.state}">{handoffStateLabel(h)}</span>
              <span class="who">{roleName(h.by || ORCHESTRATOR)} → {roleName(h.role)}</span>
              {#if h.branch}<span class="muted small mono">{h.branch}</span>{/if}
              {#if h.wt_stat}<span class="muted small mono">{h.wt_stat}</span>{/if}
              {#if h.wt_dirty}<span class="st needs_input">{h.wt_dirty} dirty</span>{/if}
              <span class="what">{h.text}</span>
              {#if h.tokens}<span class="muted small mono">{shortTok(h.tokens)} tok</span>{/if}
              <span class="muted small">{ago(h.done_at ?? h.at)}</span>
            </button>
            {#if h.files?.length && onopenfile}
              <div class="fchips">
                {#each h.files.slice(0, 5) as fp (fp)}
                  <button class="fchip mono" title="Open {fp}" onclick={() => onopenfile(fp)}>
                    <Icon name="file" size={10} /> {fp}
                  </button>
                {/each}
                {#if h.files.length > 5}
                  <span class="muted small">+{h.files.length - 5} more</span>
                {/if}
              </div>
            {/if}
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
      <TeamEditor
        {dev}
        project={s.project}
        {isGit}
        oninitgit={initLocalGit}
        live
        suggestedName={s.title}
        bind:members={draftMembers}
        bind:claudeAuto={draftClaudeAuto}
        bind:planFirst={draftPlanFirst}
        bind:blueprint={draftBlueprint}
        bind:renames={draftRenames}
      />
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
  {@const turnTok = mine.reduce((n, a) => n + sumTok(a.turn_tokens), 0)}
  {@const runningCmd = mine.find((a) => a.waiting_cmd)?.waiting_cmd ?? ''}
  <span class="nname">
    <span class="kind" title={kindLabel[m.kind] ?? m.kind}><AgentIcon kind={m.kind} size={14} /></span>
    <span class="rname">{top ? 'Orchestrator' : roleName(m.role)}</span>
    {#if m.device}<span class="dev-pill" title="Runs on {m.device}"><Icon name="laptop" size={10} /> {m.device}</span>{/if}
    {#if asks}<span class="flag ask-flag" title="An agent of this role asks you something: tap to answer">asks you</span>
    {:else if approve}<span class="flag" title="Tasks for it wait for your approval">{approve} to approve</span>{/if}
  </span>
  <span class="muted small line">
    {#if w.length}
      <span class="waits">{waitingText(w)}</span>
    {:else if turnTok > 0}
      <span class="xray mono">{shortTok(turnTok)} tok{runningCmd ? ` · ${runningCmd}` : ''}</span>
    {:else if runningCmd}
      <span class="waits">{runningCmd}</span>
    {:else}
      {m.owns?.trim() ? m.owns.trim() : m.model || 'default'}{!top ? ` · ${mine.length}/${m.max || 1}` : ''}
    {/if}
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
  .spend {
    padding: 1px 7px;
    border: 1px solid var(--line);
    border-radius: 999px;
    background: var(--bg-raise);
    color: var(--fg-soft);
    font-size: 10.5px;
    font-weight: 650;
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
  .edit-btn:hover,
  .edit-btn.active {
    border-color: var(--ink);
    color: var(--fg);
  }
  .edit-btn.danger-pill:hover {
    border-color: var(--red);
    color: var(--red);
  }
  .temp-pill {
    padding: 1px 6px;
    border: 1px solid var(--line);
    border-radius: 999px;
    background: var(--bg-hover);
    color: var(--fg-soft);
    font-size: 10.5px;
    font-weight: 700;
  }
  .board {
    margin: 0 12px 8px;
    padding: 8px 10px;
    border: var(--stroke) solid var(--line);
    border-radius: 12px;
    background: var(--bg-raise);
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .board-head {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: 4px 8px;
  }
  .btitle {
    font-weight: 800;
    color: var(--fg);
    font-size: 12px;
  }
  .notes {
    margin: 0;
    padding: 0;
    list-style: none;
    display: flex;
    flex-direction: column;
    gap: 3px;
  }
  .notes li {
    display: flex;
    align-items: flex-start;
    gap: 6px;
    padding: 3px 6px;
    border-radius: 8px;
    background: var(--bg);
  }
  .nby {
    flex: none;
    padding: 0 5px;
    border-radius: 6px;
    background: var(--bg-hover);
    color: var(--fg);
    font-size: 10.5px;
    font-weight: 700;
  }
  .ntext {
    flex: 1;
    min-width: 0;
    color: var(--fg);
    font-size: 12px;
    word-break: break-word;
  }
  .ndel {
    flex: none;
    display: grid;
    place-items: center;
    width: 18px;
    height: 18px;
    padding: 0;
    border: 0;
    border-radius: 6px;
    background: none;
    color: var(--muted);
  }
  .ndel:hover {
    background: var(--bg-hover);
    color: var(--red);
  }
  .note-form {
    display: flex;
    gap: 6px;
  }
  .note-form .field {
    flex: 1;
    min-width: 0;
    height: 28px;
    padding: 0 8px;
    font-size: 12px;
  }
  .note-form .btn.small {
    height: 28px;
    padding: 0 12px;
    font-size: 12px;
  }
  .xray {
    color: var(--blue);
    font-weight: 700;
  }
  .fchips {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 4px;
    padding: 0 6px 4px 76px;
  }
  .fchip {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    padding: 1px 7px;
    border: 1px solid var(--line);
    border-radius: 999px;
    background: var(--bg-raise);
    color: var(--fg-soft);
    font-size: 10.5px;
    max-width: 240px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .fchip:hover {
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
    .fchips {
      padding-left: 6px;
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
    display: inline-flex;
    align-items: center;
    color: var(--fg-soft);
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
