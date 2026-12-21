<script lang="ts">
  import { dialog } from '../dialog.svelte'
  import Resizer from './Resizer.svelte'
  import { widths } from '../widths.svelte'
  import { app } from '../state.svelte'
  import { ROW } from '../keys'
  import { agentStateText, ago, hasReader, kindLabel, sessionTitle, since, waitingLabel } from '../sessions'
  import type { Agent } from '../types'
  import { modelText } from '../usage'
  import { pct } from '../usage'
  import { pick, recall, remember, target } from '../tabs'
  import { canClear, clearAsk, clearCommand } from '../clear'
  import { downloadMarkdown, exportFilename, transcriptToMarkdown } from '../exportChat'
  import AddAgent from './AddAgent.svelte'
  import AgentIcon from './AgentIcon.svelte'
  import BudgetMeter from './BudgetMeter.svelte'
  import Cat from './Cat.svelte'
  import ContextMeter from './ContextMeter.svelte'
  import TeamBar from './TeamBar.svelte'
  import Dot from './Dot.svelte'
  import Files from './Files.svelte'
  import Icon from './Icon.svelte'
  import Reader from './Reader.svelte'
  import Subagents from './Subagents.svelte'
  import TerminalPane from './TerminalPane.svelte'

  let { device, id }: { device: string; id: string } = $props()

  const dev = $derived(app.dev(device))
  const s = $derived(app.session(device, id))
  const ended = $derived(!!s?.ended_at)
  // Its computer doesn't answer: what is shown is the last thing it said.
  const away = $derived(!ended && dev?.online === false)
  const willEnd = $derived(!!s && app.willEnd(device, s.id))
  let retrying = $state(false)
  async function retry() {
    retrying = true
    try {
      await app.retry(device)
    } finally {
      retrying = false
    }
  }
  async function endWhenBack() {
    const ok = await dialog.confirm({
      title: `End it when ${dev?.name ?? 'it'} is back?`,
      body: 'Its agents can’t be stopped while their computer is off or off the network. This app ends the session as soon as it reaches the computer again, if it is open then.',
      ok: 'End when back',
      mood: 'sleepy',
    })
    if (ok) app.endWhenBack(device, id)
  }
  function hideHere() {
    app.hideHere(device, id)
    app.route = { name: 'home' }
  }
  // Live agents; in an ended session, the ones with something to read.
  const agents = $derived((s?.agents ?? []).filter((a) => (ended ? a.kind !== 'shell' : a.state !== 'ended')))
  const resumable = $derived(ended ? [] : (s?.agents ?? []).filter((a) => a.resumable))

  let tab = $state('')
  let showFiles = $state(false)
  let openFileTarget = $state<{ path: string; nonce: number } | null>(null)
  let addOpen = $state(false)
  let adding = $state('') // the kind in the Add agent dialog
  let editing = $state(false)
  let title = $state('')
  let ctrl = $state(false)
  let error = $state('')
  let approvingTeam = $state(false)
  let exporting = $state(false)
  let panes: Record<string, TerminalPane> = $state({})

  // The subagent being read, per agent.
  let reading = $state<Record<string, string>>({})
  const view = (a: Agent) => (a.state === 'ended' ? 'reader' : app.view(a))
  const current = $derived(agents.find((a) => a.id === tab))

  function toggle(a: Agent) {
    app.views[a.id] = view(a) === 'reader' ? 'terminal' : 'reader'
    delete reading[a.id]
  }

  // One tab per agent (DESIGN §13.1); the one shown is remembered per session.
  const ids = $derived(agents.map((a) => a.id))
  $effect(() => {
    const t = pick(ids, tab, recall(device, id))
    if (t !== tab) tab = t
  })
  $effect(() => {
    if (tab) remember(device, id, tab)
  })
  // Two agents of a kind are told apart by a number.
  const names = $derived.by(() => {
    const n: Record<string, number> = {}
    const out: Record<string, string> = {}
    // In an orchestra an agent goes by its role.
    const key = (a: Agent) => a.role || a.kind
    for (const a of agents) {
      n[key(a)] = (n[key(a)] ?? 0) + 1
      const label = a.role ? a.role[0].toUpperCase() + a.role.slice(1) : (kindLabel[a.kind] ?? a.kind)
      out[a.id] = agents.filter((b) => key(b) === key(a)).length > 1 ? `${label} ${n[key(a)]}` : label
    }
    return out
  })

  function select(to: string, focus = false) {
    tab = to
    const a = agents.find((x) => x.id === to)
    if (focus && a && view(a) === 'terminal') requestAnimationFrame(() => panes[to]?.focus())
  }
  // Alt+1…9 and Ctrl+Tab switch tabs, also from inside a terminal.
  $effect(() => {
    const onkey = (e: KeyboardEvent) => {
      if (ids.length < 2 || adding) return
      const to = target(ids, tab, e)
      if (!to) return
      e.preventDefault()
      e.stopPropagation()
      select(to, true)
    }
    window.addEventListener('keydown', onkey, true)
    return () => window.removeEventListener('keydown', onkey, true)
  })
  // Arrow keys move along the tab strip.
  function arrows(e: KeyboardEvent) {
    const i = ids.indexOf(tab)
    const to =
      e.key === 'ArrowRight' ? ids[(i + 1) % ids.length]
      : e.key === 'ArrowLeft' ? ids[(i - 1 + ids.length) % ids.length]
      : e.key === 'Home' ? ids[0]
      : e.key === 'End' ? ids[ids.length - 1]
      : ''
    if (!to) return
    e.preventDefault()
    select(to)
    requestAnimationFrame(() => document.getElementById(`tab-${to}`)?.focus())
  }

  // Having the session on screen is what "seen" means.
  const unseen = $derived(agents.some((a) => a.attention))
  $effect(() => {
    void app.wake
    if (unseen && !document.hidden && s) app.seen(device, s.id)
  })

  async function act(f: () => Promise<unknown>) {
    error = ''
    try {
      await f()
      if (dev) await app.refreshDev(dev)
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    }
  }

  const addAgent = (kind: string) => {
    addOpen = false
    // Coding agents get a task, a worktree and a budget; a shell starts as is.
    if (kind !== 'shell') {
      adding = kind
      return
    }
    act(async () => {
      const a = await dev!.api.addAgent(s!.id, { kind })
      tab = a.id
    })
  }
  const added = (a: Agent) => {
    adding = ''
    tab = a.id
    if (dev) app.refreshDev(dev)
  }
  // Past its budget: give it some more of the window.
  const raise = (a: Agent) =>
    act(() => dev!.api.changeAgent(s!.id, a.id, { stop_pct: Math.ceil((a.usage?.share_5h ?? 0) + 10) }))
  const resume = (a: Agent) => {
    addOpen = false
    act(async () => {
      await dev!.api.resumeAgent(s!.id, a.id)
      tab = a.id
    })
  }
  // Types the agent's own /clear, once the user says so (clear.ts).
  async function clearContext(a: Agent) {
    const cmd = clearCommand(a.kind)
    if (!cmd || !(await dialog.confirm(clearAsk(names[a.id] ?? kindLabel[a.kind] ?? a.kind, a)))) return
    act(() => dev!.api.send(s!.id, a.id, cmd))
  }
  async function stopAgent(a: Agent) {
    const ok = await dialog.confirm({
      title: `Stop ${names[a.id] ?? kindLabel[a.kind] ?? a.kind}?`,
      body: 'Its process is closed. Its conversation can be resumed later.',
      ok: 'Stop',
      danger: true,
    })
    if (ok) act(() => dev!.api.killAgent(s!.id, a.id))
  }
  async function endSession() {
    if (away) return endWhenBack()
    const ok = await dialog.confirm({ title: 'End this session?', body: 'All its agents are stopped.', ok: 'End session', danger: true, mood: 'sleepy' })
    if (!ok) return
    act(async () => {
      await dev!.api.endSession(s!.id)
      await app.refreshDev(dev!)
      // One where nothing happened isn't kept (DESIGN §10.0): the effect below leaves it.
      if (app.session(device, id)) app.notify('Session ended', 'sleepy')
    })
  }
  // The session went away while on screen: deleted, or ended with nothing in it.
  let shown = ''
  $effect(() => {
    if (s) shown = id
    else if (shown === id && dev?.online) {
      shown = ''
      app.route = { name: 'home' }
      app.notify('Nothing happened in that session, so it wasn’t kept', 'sleepy')
    }
  })
  const deleteSession = () =>
    act(async () => {
      shown = '' // not a surprise: no notice
      await dev!.api.deleteSession(s!.id)
      app.route = { name: 'home' }
    })
  function startEdit() {
    title = s?.title ?? ''
    editing = true
  }
  function saveTitle() {
    editing = false
    if (s && title.trim() !== s.title) act(() => dev!.api.renameSession(s!.id, title.trim()))
  }
  async function decideTeamStart(approve: boolean, alwaysAuto = false) {
    if (!dev || !s || approvingTeam) return
    approvingTeam = true
    error = ''
    try {
      await dev.api.approveTeamStart(s.id, approve, alwaysAuto)
      await app.refreshDev(dev)
      app.notify(
        approve
          ? alwaysAuto
            ? `Activated “${s.team_request?.blueprint}” and enabled auto-start`
            : `Activated temporary team “${s.team_request?.blueprint}”`
          : 'Declined temporary team',
        approve ? 'happy' : 'loaf',
      )
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      approvingTeam = false
    }
  }

  async function exportChat() {
    if (!dev || !s || !current || !hasReader(current.kind) || exporting) return
    exporting = true
    error = ''
    try {
      // Page backwards to capture the full transcript (up to 10 pages / ~2000 items).
      let page = await dev.api.transcript(s.id, current.id, { limit: 200 })
      let all = [...page.items]
      for (let guard = 0; guard < 10 && page.start > 0; guard++) {
        const older = await dev.api.transcript(s.id, current.id, { before: page.start, limit: 200 })
        if (!older.items.length) break
        all = [...older.items, ...all]
        page = older
      }
      if (!all.length) {
        app.notify('Nothing to export yet', 'loaf')
        return
      }
      const title = sessionTitle(s)
      const md = transcriptToMarkdown(all, {
        title,
        project: s.project,
        agentName: names[current.id] ?? kindLabel[current.kind] ?? current.kind,
        model: modelText(current) || undefined,
      })
      downloadMarkdown(exportFilename(title, s.project), md)
      app.notify('Exported chat to Markdown', 'happy')
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      exporting = false
    }
  }

  function press(seq: string | undefined) {
    if (seq === undefined) {
      ctrl = !ctrl
      return
    }
    panes[tab]?.send(seq)
    panes[tab]?.focus()
  }
</script>

{#if !dev || !s}
  <div class="gone">
    {#if dev?.online === false}
      <Cat mood="grumpy" size={120} />
      <p class="muted">Can’t reach {dev.name}</p>
      <button class="btn" disabled={retrying} onclick={retry}><Icon name="refresh-cw" size={14} />{retrying ? 'Trying…' : 'Try again'}</button>
    {:else}
      <Cat mood="running" size={120} />
      <p class="muted">Loading…</p>
    {/if}
  </div>
{:else}
  <section class="session">
    <header>
      {#if app.narrow}
        <button class="btn icon" title="Back" onclick={() => (app.route = { name: 'home' })}>
          <Icon name="arrow-left" size={18} />
        </button>
      {/if}
      <div class="head">
        {#if editing}
          <!-- svelte-ignore a11y_autofocus -->
          <input
            class="title-input title"
            bind:value={title}
            autofocus
            placeholder="Untitled"
            onblur={saveTitle}
            onkeydown={(e) => {
              if (e.key === 'Enter') saveTitle()
              if (e.key === 'Escape') editing = false
            }}
          />
        {:else}
          <button class="name title" onclick={startEdit} title="Rename">{sessionTitle(s)}</button>
        {/if}
        <span class="sub muted"
          >{s.project}{app.devices.length > 1 || app.narrow ? ` · ${dev.name}` : ''}{app.narrow && current && modelText(current)
            ? ` · ${modelText(current)}`
            : ''}</span
        >
      </div>
      <span class="grow"></span>
      {#if app.narrow && current && !ended}
        {#if hasReader(current.kind)}
          <ContextMeter c={current.context} compact onclear={() => clearContext(current)} clearable={canClear(current)} />
          <BudgetMeter api={dev.api} session={s.id} agent={current} />
        {/if}
        {@render switcher(current)}
      {/if}
      {#if current && hasReader(current.kind)}
        <button class="btn icon" title="Export chat to Markdown" disabled={exporting || dev.online === false} onclick={exportChat}>
          <Icon name="download" size={16} />
        </button>
      {/if}
      <button class="btn icon" title="Start fresh session with same setup" disabled={dev.online === false} onclick={() => app.cloneSession(device, s)}>
        <Icon name="refresh-cw" size={15} />
      </button>
      <button class="btn icon" class:on={showFiles} title="Files" onclick={() => (showFiles = !showFiles)}>
        <Icon name="folder" />
      </button>
      {#if !ended}
        <button class="btn icon danger" title="End session" onclick={endSession}><Icon name="square" size={15} /></button>
      {:else}
        <button class="btn icon danger" title="Delete from history" onclick={deleteSession}>
          <Icon name="trash-2" />
        </button>
      {/if}
    </header>

    {#if away}
      <div class="away" role="status">
        <Cat mood="grumpy" size={40} />
        <div class="away-text">
          <strong>Can’t reach {dev.name}</strong>
          <span class="muted small">
            {dev.seenAt ? `Last heard from ${since(Math.floor(dev.seenAt / 1000))}. ` : ''}What you see is the last thing it said. If
            it is only off the network, its agents keep working; nobody can stop them until it answers.
            {#if willEnd}This app ends the session once it’s back.{/if}
          </span>
        </div>
        <div class="away-actions">
          <button class="btn" disabled={retrying} onclick={retry}><Icon name="refresh-cw" size={14} />{retrying ? 'Trying…' : 'Try again'}</button>
          {#if willEnd}
            <button class="btn" onclick={() => app.endWhenBack(device, id, false)}>Don’t end it</button>
          {:else}
            <button class="btn" onclick={endWhenBack}>End when back</button>
          {/if}
          <button class="btn" title="Leave it out of this app’s lists until its computer reports it again" onclick={hideHere}>Hide here</button>
        </div>
      </div>
    {/if}

    {#if error}<p class="error">{error}</p>{/if}

    <div class="body">
      <div class="agents">
        {#if ended && !agents.length}
          <div class="gone">
            <Cat mood="sleepy" size={120} />
            <p class="muted">Ended {since(s.ended_at ?? 0)}</p>
            <p class="muted small">
              {s.agents.map((a) => kindLabel[a.kind] ?? a.kind).join(', ') || 'No agents'}
            </p>
          </div>
        {:else if agents.length === 0}
          <div class="gone">
            <Cat mood="sleepy" size={120} />
            <p class="muted">No agents running</p>
            <div class="starts">
              {#each dev.info?.agents ?? [] as k (k)}
                <button class="btn" onclick={() => addAgent(k)}><AgentIcon kind={k} size={14} />{kindLabel[k] ?? k}</button>
              {/each}
              {#each resumable as a (a.id)}
                <button class="btn" onclick={() => resume(a)}><Icon name="play" size={13} /><AgentIcon kind={a.kind} size={14} />Resume {kindLabel[a.kind] ?? a.kind}</button>
              {/each}
            </div>
          </div>
        {:else}
          {#if s.team_request && s.team_request.state === 'pending'}
            {@const req = s.team_request}
            <div class="team-req" role="status">
              <div class="req-head">
                <Icon name="network" size={15} />
                <strong>Activate temporary team “{req.blueprint}”?</strong>
                <span class="muted small">{ago(req.at)}</span>
              </div>
              {#if req.reason}<p class="req-reason">{req.reason}</p>{/if}
              <div class="muted small req-roles">
                <span>Roles:</span>
                {#each req.team.members.filter((m) => m.role !== 'orchestrator') as m (m.role)}
                  <span class="req-role-chip"><AgentIcon kind={m.kind} size={13} /> {m.role}</span>
                {/each}
              </div>
              <div class="req-actions">
                <button class="btn primary" disabled={approvingTeam} onclick={() => decideTeamStart(true)}>Approve</button>
                <button class="btn" disabled={approvingTeam} onclick={() => decideTeamStart(true, true)}>Always allow</button>
                <button class="btn" disabled={approvingTeam} onclick={() => decideTeamStart(false)}>Decline</button>
              </div>
            </div>
          {/if}
          {#if s.team}<TeamBar
              {dev}
              {s}
              onselect={(id, sub) => {
                select(id, !sub)
                if (sub) reading[id] = sub
              }}
              onclear={clearContext}
              onopenfile={(path) => {
                showFiles = true
                openFileTarget = { path, nonce: (openFileTarget?.nonce ?? 0) + 1 }
              }}
            />{/if}
          <div class="strip">
            <!-- svelte-ignore a11y_interactive_supports_focus -->
            <div class="tabs" role="tablist" aria-label="Agents" tabindex="-1" onkeydown={arrows}>
              {#each agents as a, i (a.id)}
                {@const on = tab === a.id}
                <div class="tab" class:active={on} class:role={!!a.role} class:needs={a.state === 'needs_input'}>
                  <button
                    id={`tab-${a.id}`}
                    role="tab"
                    aria-selected={on}
                    aria-controls={`agent-${a.id}`}
                    tabindex={on ? 0 : -1}
                    title={`${names[a.id]} · ${agentStateText(a)}${modelText(a) ? ` · ${modelText(a)}` : ''}${a.task ? `\n${a.task}` : ''}${i < 9 && agents.length > 1 ? `\nAlt+${i + 1}` : ''}`}
                    onclick={() => select(a.id, true)}
                  >
                    <Dot state={a.state} attention={a.attention} waiting={waitingLabel(a)} {away} />
                    <span class="kind"><AgentIcon kind={a.kind} size={14} /></span>
                    <span class="label">{names[a.id]}</span>
                    {#if a.state === 'needs_input'}<span class="needs-tag">Needs you</span>{/if}
                  </button>
                  {#if a.state !== 'ended' && (on || !app.narrow)}
                    <button class="close" title="Stop agent" onclick={() => stopAgent(a)}><Icon name="x" size={13} /></button>
                  {/if}
                </div>
              {/each}
            </div>
            {#if !ended}
              <div class="menu-wrap">
                <button class="btn icon add" title="Add agent" aria-expanded={addOpen} onclick={() => (addOpen = !addOpen)}>
                  <Icon name="plus" size={16} />
                </button>
                {#if addOpen}
                  <div class="menu surface" role="menu">
                    {#each dev.info?.agents ?? [] as k (k)}
                      <button role="menuitem" onclick={() => addAgent(k)}>
                        <span class="kind"><AgentIcon kind={k} size={15} /></span>{kindLabel[k] ?? k}
                      </button>
                    {/each}
                    {#each resumable as a (a.id)}
                      <button role="menuitem" onclick={() => resume(a)}>
                        <span class="kind"><Icon name="play" size={13} /></span>Resume {kindLabel[a.kind] ?? a.kind}
                        <span class="grow"></span><span class="muted small">{ago(a.ended_at ?? 0)}</span>
                      </button>
                    {/each}
                  </div>
                {/if}
              </div>
            {/if}
            <span class="grow"></span>
            {#if !app.narrow && current && current.state !== 'ended'}
              <div class="tools">
                {#if current.worktree}
                  <span class="tree muted small" title={`Works in its own worktree, on branch ${current.branch}`}>
                    <Icon name="git-branch" size={12} />{current.worktree}
                  </span>
                {/if}
                {#if current.kind !== 'shell'}
                  {#if modelText(current)}<span class="model small" title="Model and effort">{modelText(current)}</span>{/if}
                  {#if hasReader(current.kind)}
                    <ContextMeter c={current.context} onclear={() => clearContext(current)} clearable={canClear(current)} />
                    <BudgetMeter api={dev.api} session={s.id} agent={current} />
                  {/if}
                {/if}
                {@render switcher(current, true)}
              </div>
            {/if}
          </div>
          <div class="panes">
            {#each agents as a (a.id)}
              {@const visible = tab === a.id}
              {@const sub = a.subagents?.find((x) => x.id === reading[a.id])}
              <div class="agent" class:hidden={!visible} id={`agent-${a.id}`} role="tabpanel" aria-labelledby={`tab-${a.id}`}>
                {#if a.stopped && a.state !== 'ended'}
                  <div class="stopped">
                    <span
                      >Stopped at its budget: it used ≈ {pct(a.usage?.share_5h ?? 0)} of your 5-hour window. Tofu sends it
                      nothing until you raise it.</span
                    >
                    <button class="btn outline" onclick={() => raise(a)}>Raise to {Math.ceil((a.usage?.share_5h ?? 0) + 10)} %</button>
                  </div>
                {/if}
                <Subagents
                  budget={a.budget}
                  subs={a.subagents ?? []}
                  open={sub?.id}
                  onopen={(x) => (sub?.id === x ? delete reading[a.id] : (reading[a.id] = x))}
                />
                {#if sub}
                  {#key sub.id}
                    <Reader api={dev.api} session={s.id} agent={a} {sub} {visible} onclose={() => delete reading[a.id]} />
                  {/key}
                {/if}
                {#if view(a) === 'reader'}
                  <Reader
                    api={dev.api}
                    session={s.id}
                    project={s.project}
                    agent={a}
                    visible={visible && !sub}
                    away={away ? dev.name : ''}
                    onterminal={() => (app.views[a.id] = 'terminal')}
                    onresume={() => resume(a)}
                  />
                {:else}
                  <TerminalPane
                    bind:this={panes[a.id]}
                    bind:ctrl
                    api={dev.api}
                    session={s.id}
                    agent={a.id}
                    kind={a.kind}
                    visible={visible && !sub}
                  />
                {/if}
              </div>
            {/each}
          </div>
          {#if app.narrow && current && view(current) === 'terminal' && !reading[current.id]}
            <div class="keyrow">
              {#each ROW as k (k.label)}
                <button
                  title={k.title}
                  class:on={k.seq === undefined && ctrl}
                  onpointerdown={(e) => e.preventDefault()}
                  onclick={() => press(k.seq)}>{k.label}</button
                >
              {/each}
            </div>
          {/if}
        {/if}
      </div>

      {#if adding}
        <AddAgent {dev} session={s.id} project={s.project} bind:kind={adding} onclose={() => (adding = '')} ondone={added} />
      {/if}
      {#if showFiles}
        {#if !app.narrow}<Resizer name="files" panel="after" min={260} max={900} />{/if}
        <aside class="files" class:full={app.narrow} style:width={app.narrow ? undefined : widths.css('files')}>
          <Files api={dev.api} project={s.project} layout="stack" openTarget={openFileTarget} onclose={() => (showFiles = false)} />
        </aside>
      {/if}
    </div>
  </section>
{/if}

{#snippet switcher(a: Agent, small = false)}
  {#if hasReader(a.kind)}
    {@const other = view(a) === 'reader' ? 'terminal' : 'reader'}
    <button class="btn icon" class:small-btn={small} title={other === 'terminal' ? 'Show terminal' : 'Show as chat'} onclick={() => toggle(a)}>
      <Icon name={other === 'terminal' ? 'terminal' : 'message-circle'} size={small ? 14 : 16} />
    </button>
  {/if}
{/snippet}

<style>
  .session {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-width: 0;
  }
  header {
    display: flex;
    align-items: center;
    gap: 4px;
    height: 52px;
    padding: 0 10px 0 16px;
    border-bottom: 1px solid var(--line);
    flex: none;
  }
  .head {
    display: flex;
    align-items: baseline;
    gap: 10px;
    min-width: 0;
    overflow: hidden;
  }
  .name,
  .title-input {
    font-size: 18px;
    border: 0;
    background: none;
    padding: 2px 0;
    color: var(--fg);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    max-width: 50vw;
    text-align: left;
  }
  .title-input {
    outline: none;
    border-bottom: var(--stroke) solid var(--ink);
  }
  .sub {
    font-size: 12.5px;
    white-space: nowrap;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .grow {
    flex: 1;
  }
  .on {
    color: var(--fg);
    background: var(--bg-hover);
  }
  .menu-wrap {
    position: relative;
  }
  .menu {
    position: absolute;
    right: 0;
    top: 36px;
    z-index: 10;
    min-width: 200px;
    padding: 6px;
    border-radius: 16px;
  }
  .menu button {
    display: flex;
    align-items: center;
    gap: 10px;
    width: 100%;
    padding: 8px 12px;
    border: 0;
    border-radius: 10px;
    font-weight: 600;
    background: none;
    text-align: left;
  }
  .menu button:hover {
    background: var(--bg-hover);
  }
  .kind {
    width: 26px;
    font-size: 11px;
    color: var(--muted);
  }
  .error {
    margin: 0;
    padding: 6px 16px;
    font-size: 13px;
    color: var(--red);
    border-bottom: 1px solid var(--line);
  }
  .team-req {
    flex: none;
    margin: 8px 14px 4px;
    padding: 10px 14px;
    border: var(--stroke) solid var(--amber);
    border-radius: 14px;
    background: var(--bg-raise);
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .req-head {
    display: flex;
    align-items: center;
    gap: 8px;
    font-size: 13.5px;
  }
  .req-reason {
    margin: 0;
    font-size: 13px;
    color: var(--fg);
  }
  .req-roles {
    margin: 0;
  }
  .req-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
    margin-top: 2px;
  }
  .body {
    flex: 1;
    display: flex;
    min-height: 0;
    position: relative;
  }
  .agents {
    flex: 1;
    display: flex;
    flex-direction: column;
    min-width: 0;
  }
  .panes {
    flex: 1;
    display: flex;
    min-height: 0;
  }
  .agent {
    flex: 1;
    display: flex;
    flex-direction: column;
    min-width: 0;
  }
  .agent.hidden {
    display: none;
  }
  .small {
    font-size: 12px;
  }
  .small-btn {
    width: 24px;
    height: 24px;
  }
  .model {
    padding: 2px 8px;
    border-radius: 999px;
    background: var(--bg-hover);
    color: var(--fg-soft);
    font-weight: 650;
    white-space: nowrap;
  }
  .tree {
    display: inline-flex;
    align-items: center;
    gap: 4px;
  }
  .stopped {
    display: flex;
    align-items: center;
    gap: 12px;
    padding: 8px 14px;
    font-size: 13px;
    color: var(--fg);
    background: color-mix(in srgb, var(--red) 12%, var(--bg));
    border-bottom: 1px solid var(--line);
  }
  .stopped span {
    flex: 1;
  }
  .stopped .btn {
    flex: none;
    height: 30px;
  }
  .strip {
    display: flex;
    align-items: center;
    gap: 2px;
    height: 40px;
    padding: 0 6px;
    border-bottom: 1px solid var(--line);
    background: var(--term-bg);
    flex: none;
  }
  .tabs {
    display: flex;
    align-items: center;
    gap: 2px;
    min-width: 0;
    overflow-x: auto;
    scrollbar-width: none;
    outline: none;
  }
  .tab {
    display: flex;
    align-items: center;
    flex: none;
    max-width: 240px;
    height: 30px;
    border-radius: 10px;
    color: var(--fg-soft);
  }
  .tab:hover {
    background: var(--bg-hover);
  }
  .tab.active {
    background: var(--bg);
    color: var(--fg);
    box-shadow: inset 0 0 0 var(--stroke) var(--ink);
  }
  /* An agent waiting for you stands out even when it isn't shown. */
  .tab.needs {
    background: color-mix(in srgb, var(--amber) 16%, transparent);
    color: var(--fg);
  }
  .tab.needs.active {
    box-shadow: inset 0 0 0 var(--stroke) var(--amber);
  }
  .tab > button[role='tab'] {
    display: flex;
    align-items: center;
    gap: 7px;
    min-width: 0;
    height: 100%;
    padding: 0 10px;
    border: 0;
    border-radius: 10px;
    background: none;
    color: inherit;
    font-size: 13px;
    font-weight: 650;
    white-space: nowrap;
  }
  .tab:has(.close) > button[role='tab'] {
    padding-right: 4px;
  }
  .label {
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .tab .kind {
    display: inline-flex;
    align-items: center;
    width: auto;
  }
  .req-roles {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px;
  }
  .req-role-chip {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    padding: 1px 7px;
    border-radius: 999px;
    background: var(--bg-hover);
    color: var(--fg);
  }
  .needs-tag {
    font-size: 11px;
    font-weight: 750;
    color: var(--amber);
  }
  .close {
    display: grid;
    place-items: center;
    width: 22px;
    height: 22px;
    margin-right: 4px;
    border: 0;
    border-radius: 7px;
    background: none;
    color: var(--muted);
    opacity: 0;
  }
  .tab:hover .close,
  .tab.active .close,
  .close:focus-visible {
    opacity: 1;
  }
  .close:hover {
    background: var(--bg-active);
    color: var(--fg);
  }
  .add {
    width: 30px;
    height: 30px;
  }
  .strip .menu {
    left: 0;
    right: auto;
  }
  .tools {
    display: flex;
    align-items: center;
    gap: 6px;
    flex: none;
  }
  @media (max-width: 760px) {
    /* A team's agents keep their role; the others show only their kind. */
    .tab:not(.active):not(.role) .label,
    .tab.role:not(.active) .kind {
      display: none;
    }
    .close {
      opacity: 1;
    }
  }
  .keyrow {
    display: flex;
    gap: 4px;
    padding: 6px 6px calc(6px + env(safe-area-inset-bottom));
    border-top: 1px solid var(--line);
    background: var(--bg-side);
    overflow-x: auto;
    scrollbar-width: none;
    flex: none;
  }
  .keyrow button {
    flex: 1 0 auto;
    min-width: 38px;
    height: 36px;
    padding: 0 8px;
    border: 0;
    border-radius: 7px;
    background: var(--bg-raise);
    color: var(--fg);
    font-family: var(--font-mono);
    font-size: 13px;
    box-shadow: 0 1px 0 var(--line);
  }
  .keyrow button.on {
    background: var(--ink);
    color: var(--bg);
  }
  .files {
    width: 360px;
    flex: none;
    border-left: 1px solid var(--line);
    background: var(--bg);
    min-height: 0;
  }
  .files.full {
    position: absolute;
    inset: 0;
    width: auto;
    z-index: 5;
    border: 0;
  }
  .away {
    display: flex;
    align-items: center;
    gap: 12px;
    flex-wrap: wrap;
    padding: 8px 14px;
    border-bottom: 1px solid var(--line);
    background: var(--bg-raise);
  }
  .away-text {
    flex: 1 1 260px;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .away-actions {
    display: flex;
    gap: 6px;
    flex-wrap: wrap;
  }
  .gone {
    flex: 1;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 4px;
    height: 100%;
  }
  .gone p {
    margin: 0;
  }
  .starts {
    display: flex;
    flex-wrap: wrap;
    justify-content: center;
    gap: 6px;
    margin-top: 10px;
  }
</style>
