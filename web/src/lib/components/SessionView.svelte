<script lang="ts">
  import Resizer from './Resizer.svelte'
  import { widths } from '../widths.svelte'
  import { app } from '../state.svelte'
  import { ROW } from '../keys'
  import { ago, kindLabel, kindShort, sessionTitle, since, stateLabel } from '../sessions'
  import type { Agent } from '../types'
  import { pct } from '../usage'
  import AddAgent from './AddAgent.svelte'
  import BudgetMeter from './BudgetMeter.svelte'
  import Cat from './Cat.svelte'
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
  // Live agents; in an ended session, the ones with something to read.
  const agents = $derived((s?.agents ?? []).filter((a) => (ended ? a.kind !== 'shell' : a.state !== 'ended')))
  const resumable = $derived(ended ? [] : (s?.agents ?? []).filter((a) => a.resumable))

  let tab = $state('')
  let showFiles = $state(false)
  let addOpen = $state(false)
  let adding = $state('') // the kind in the Add agent dialog
  let editing = $state(false)
  let title = $state('')
  let ctrl = $state(false)
  let error = $state('')
  let panes: Record<string, TerminalPane> = $state({})

  // The subagent being read, per agent.
  let reading = $state<Record<string, string>>({})
  const view = (a: Agent) => (a.state === 'ended' ? 'reader' : app.view(a))
  const current = $derived(agents.find((a) => a.id === tab))

  function toggle(a: Agent) {
    app.views[a.id] = view(a) === 'reader' ? 'terminal' : 'reader'
    delete reading[a.id]
  }

  // Keep the phone tab on a live agent.
  $effect(() => {
    if (!agents.some((a) => a.id === tab)) tab = agents[0]?.id ?? ''
  })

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
  const stopAgent = (a: Agent) => {
    if (confirm(`Stop ${kindLabel[a.kind] ?? a.kind}? Its process is closed.`)) act(() => dev!.api.killAgent(s!.id, a.id))
  }
  const endSession = () => {
    if (confirm('End this session? All its agents are stopped.'))
      act(async () => {
        await dev!.api.endSession(s!.id)
        app.notify('Session ended', 'sleepy')
      })
  }
  const deleteSession = () =>
    act(async () => {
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
        <span class="sub muted">{s.project}{app.devices.length > 1 || app.narrow ? ` · ${dev.name}` : ''}</span>
      </div>
      <span class="grow"></span>
      {#if app.narrow && current && !ended}
        {#if current.kind !== 'shell'}<BudgetMeter api={dev.api} session={s.id} agent={current} />{/if}
        {@render switcher(current)}
      {/if}
      <button class="btn icon" class:on={showFiles} title="Files" onclick={() => (showFiles = !showFiles)}>
        <Icon name="folder" />
      </button>
      {#if !ended}
        <div class="menu-wrap">
          <button class="btn icon" title="Add agent" onclick={() => (addOpen = !addOpen)}>
            <Icon name="plus" />
          </button>
          {#if addOpen}
            <div class="menu surface" role="menu">
              {#each dev.info?.agents ?? [] as k (k)}
                <button role="menuitem" onclick={() => addAgent(k)}>
                  <span class="mono kind">{kindShort[k] ?? k}</span>{kindLabel[k] ?? k}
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
        <button class="btn icon danger" title="End session" onclick={endSession}><Icon name="square" size={15} /></button>
      {:else}
        <button class="btn icon danger" title="Delete from history" onclick={deleteSession}>
          <Icon name="trash-2" />
        </button>
      {/if}
    </header>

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
                <button class="btn" onclick={() => addAgent(k)}><Icon name="plus" size={14} />{kindLabel[k] ?? k}</button>
              {/each}
              {#each resumable as a (a.id)}
                <button class="btn" onclick={() => resume(a)}><Icon name="play" size={13} />Resume {kindLabel[a.kind] ?? a.kind}</button>
              {/each}
            </div>
          </div>
        {:else}
          {#if app.narrow && agents.length > 1}
            <div class="tabs">
              {#each agents as a (a.id)}
                <button class:active={tab === a.id} onclick={() => (tab = a.id)}>
                  <Dot state={a.state} attention={a.attention} />{kindLabel[a.kind] ?? a.kind}
                </button>
              {/each}
            </div>
          {/if}
          <div class="panes">
            {#each agents as a (a.id)}
              {@const visible = !app.narrow || tab === a.id}
              {@const sub = a.subagents?.find((x) => x.id === reading[a.id])}
              <div class="agent" class:hidden={!visible}>
                {#if !app.narrow}
                  <div class="agent-head">
                    <Dot state={a.state} attention={a.attention} />
                    <span>{kindLabel[a.kind] ?? a.kind}</span>
                    <span class="muted small">{stateLabel[a.state]}</span>
                    {#if a.worktree}
                      <span class="tree muted small" title={`Works in its own worktree, on branch ${a.branch}`}>
                        <Icon name="git-branch" size={12} />{a.worktree}
                      </span>
                    {/if}
                    <span class="grow"></span>
                    {#if a.state !== 'ended'}
                      {#if a.kind !== 'shell'}<BudgetMeter api={dev.api} session={s.id} agent={a} />{/if}
                      {@render switcher(a, true)}
                      <button class="btn icon small-btn" title="Stop agent" onclick={() => stopAgent(a)}>
                        <Icon name="x" size={14} />
                      </button>
                    {/if}
                  </div>
                {/if}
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
                    agent={a}
                    visible={visible && !sub}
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
          <Files api={dev.api} project={s.project} layout="stack" onclose={() => (showFiles = false)} />
        </aside>
      {/if}
    </div>
  </section>
{/if}

{#snippet switcher(a: Agent, small = false)}
  {#if a.kind !== 'shell'}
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
  .agent + .agent {
    border-left: 1px solid var(--line);
  }
  .agent.hidden {
    display: none;
  }
  .agent-head {
    display: flex;
    align-items: center;
    gap: 8px;
    height: 34px;
    padding: 0 6px 0 14px;
    font-size: 13px;
    border-bottom: 1px solid var(--line);
    background: var(--term-bg);
  }
  .small {
    font-size: 12px;
  }
  .small-btn {
    width: 24px;
    height: 24px;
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
  .tabs {
    display: flex;
    gap: 2px;
    padding: 6px 8px;
    border-bottom: 1px solid var(--line);
    overflow-x: auto;
  }
  .tabs button {
    display: flex;
    align-items: center;
    gap: 7px;
    padding: 5px 12px;
    border: 0;
    border-radius: 999px;
    background: none;
    color: var(--fg-soft);
    white-space: nowrap;
  }
  .tabs button.active {
    background: var(--bg-active);
    color: var(--fg);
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
