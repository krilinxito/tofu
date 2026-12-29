<script lang="ts">
  import { app, type Dev } from '../state.svelte'
  import { collectInbox, completeRemoteHandoff, dispatchRemoteHandoff, type InboxItem } from '../relay'
  import { ago, kindLabel, sessionTitle } from '../sessions'
  import { remember } from '../tabs'
  import { ORCHESTRATOR } from '../team'
  import type { Agent, Handoff, Session } from '../types'
  import AgentIcon from './AgentIcon.svelte'
  import Cat from './Cat.svelte'
  import Icon from './Icon.svelte'

  type Filter = 'all' | 'approval' | 'remote' | 'needs_input' | 'attention'

  const FILTERS: { id: Filter; label: string }[] = [
    { id: 'all', label: 'All' },
    { id: 'approval', label: 'Approvals' },
    { id: 'remote', label: 'Remote' },
    { id: 'needs_input', label: 'Needs you' },
    { id: 'attention', label: 'Finished' },
  ]

  let filter = $state<Filter>('all')
  let editing = $state<Record<string, string>>({})
  let busyMap = $state<Record<string, boolean>>({})
  let error = $state('')

  const items = $derived(collectInbox(app.devices))
  const counts = $derived.by(() => {
    const c: Record<Filter, number> = { all: items.length, approval: 0, remote: 0, needs_input: 0, attention: 0 }
    for (const it of items) {
      if (it.kind === 'team_start') c.approval++
      else c[it.kind]++
    }
    return c
  })
  const visible = $derived(
    filter === 'all'
      ? items
      : filter === 'approval'
        ? items.filter((it) => it.kind === 'approval' || it.kind === 'team_start')
        : items.filter((it) => it.kind === filter),
  )

  const roleName = (r: string) => (r ? r[0].toUpperCase() + r.slice(1) : '')
  const agentName = (a: Agent) => (a.role ? roleName(a.role) : kindLabel[a.kind] ?? a.kind)

  function itemKey(it: InboxItem): string {
    if (it.kind === 'approval' || it.kind === 'remote') {
      return `${it.kind}:${it.device.url}:${it.session.id}:${it.handoff.id}`
    }
    if (it.kind === 'team_start') {
      return `team_start:${it.device.url}:${it.session.id}:${it.request.id}`
    }
    return `${it.kind}:${it.device.url}:${it.session.id}:${it.agent.id}`
  }

  function openSession(deviceUrl: string, sessionId: string, agentId?: string) {
    if (agentId) remember(deviceUrl, sessionId, agentId)
    app.route = { name: 'session', device: deviceUrl, id: sessionId }
  }

  async function run(key: string, fn: () => Promise<void>) {
    if (busyMap[key]) return
    busyMap[key] = true
    error = ''
    try {
      await fn()
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      delete busyMap[key]
    }
  }

  async function decideTeamStart(key: string, dev: Dev, session: Session, approve: boolean, alwaysAuto = false) {
    await run(key, async () => {
      await dev.api.approveTeamStart(session.id, approve, alwaysAuto)
      await app.refreshDev(dev)
      app.notify(
        approve ? (alwaysAuto ? 'Activated temporary team (auto-start on)' : 'Activated temporary team') : 'Declined temporary team',
        approve ? 'happy' : 'loaf',
      )
    })
  }

  async function decideApproval(key: string, dev: Dev, session: Session, handoff: Handoff, approve: boolean) {
    await run(key, async () => {
      await dev.api.approveHandoff(session.id, handoff.id, approve, approve ? editing[key] : undefined)
      delete editing[key]
      await app.refreshDev(dev)
      app.notify(approve ? `Sent task to ${roleName(handoff.role)}` : `Refused task for ${roleName(handoff.role)}`, approve ? 'happy' : 'loaf')
    })
  }

  async function dispatchRemote(key: string, dev: Dev, session: Session, handoff: Handoff, target: Dev) {
    await run(key, async () => {
      await dispatchRemoteHandoff(dev, session, handoff, target)
      await Promise.all([app.refreshDev(dev), app.refreshDev(target)])
      app.notify(`Dispatched ${roleName(handoff.role)} to ${target.name}`, 'happy')
    })
  }

  async function syncRemote(key: string, dev: Dev, session: Session, handoff: Handoff, target: Dev) {
    await run(key, async () => {
      const done = await completeRemoteHandoff(dev, session, handoff, target)
      await app.refreshDev(dev)
      if (done) {
        app.notify(`Synced reply from ${target.name}`, 'happy')
      } else {
        app.notify(`${roleName(handoff.role)} on ${target.name} is still working`, 'loaf')
      }
    })
  }

  async function markSeen(key: string, dev: Dev, session: Session) {
    await run(key, async () => {
      await app.seen(dev.url, session.id)
      await app.refreshDev(dev)
    })
  }
</script>

<div class="inbox scroll">
  <header>
    {#if app.narrow}
      <button class="btn icon" title="Back" aria-label="Back" onclick={() => (app.route = { name: 'home' })}>
        <Icon name="arrow-left" size={18} />
      </button>
    {/if}
    <h2 class="title">Inbox</h2>
    {#if items.length > 0}
      <span class="total-badge mono">{items.length}</span>
    {/if}
    <span class="grow"></span>
    <button class="btn icon" title="Refresh" aria-label="Refresh" onclick={() => app.refresh()}>
      <Icon name="refresh-cw" size={16} />
    </button>
  </header>

  <div class="content">
    <div class="filters" role="tablist" aria-label="Filter inbox items">
      {#each FILTERS as f (f.id)}
        <button
          class="pill"
          class:sel={filter === f.id}
          role="tab"
          aria-selected={filter === f.id}
          onclick={() => (filter = f.id)}
        >
          <span>{f.label}</span>
          {#if counts[f.id] > 0}
            <span class="pcount mono">{counts[f.id]}</span>
          {/if}
        </button>
      {/each}
    </div>

    {#if error}
      <p class="error">{error}</p>
    {/if}

    {#if visible.length === 0}
      <div class="empty">
        <Cat mood="happy" size={72} />
        <p class="empty-title">All caught up</p>
        {#if filter !== 'all' && items.length > 0}
          <p class="muted small">Nothing in this filter. {items.length} waiting in All.</p>
          <button class="btn outline" onclick={() => (filter = 'all')}>Show all</button>
        {:else}
          <p class="muted small">Approvals, remote handoffs, and agents waiting on you appear here.</p>
        {/if}
      </div>
    {:else}
      <ul class="cards" aria-label="Actionable items">
        {#each visible as item (itemKey(item))}
          {@const key = itemKey(item)}
          {@const isBusy = !!busyMap[key]}

          {#if item.kind === 'team_start'}
            {@const req = item.request}
            <li class="card approval">
              <div class="chead">
                <span class="tag tag-approval"><Icon name="network" size={12} /> Temporary team</span>
                <span class="who"><b>{req.blueprint}</b></span>
                <span class="dev-chip"><Icon name="laptop" size={11} /> {item.device.name}</span>
                <span class="muted small time">{ago(req.at)}</span>
              </div>
              <div class="meta muted small">
                <span>{sessionTitle(item.session)}</span>
                {#each req.team.members.filter((m) => m.role !== 'orchestrator') as m (m.role)}
                  <span class="agent-pill"><AgentIcon kind={m.kind} size={13} /> {m.role}</span>
                {/each}
              </div>
              {#if req.reason}<p class="preview">{req.reason}</p>{/if}
              <div class="actions">
                <button class="btn primary" disabled={isBusy} onclick={() => decideTeamStart(key, item.device, item.session, true)}>
                  <Icon name="check" size={14} /> Approve
                </button>
                <button class="btn" disabled={isBusy} onclick={() => decideTeamStart(key, item.device, item.session, true, true)}>
                  Always allow
                </button>
                <button class="btn danger" disabled={isBusy} onclick={() => decideTeamStart(key, item.device, item.session, false)}>
                  Decline
                </button>
                <span class="grow"></span>
                <button class="btn subtle" onclick={() => openSession(item.device.url, item.session.id)}>
                  Open session <Icon name="chevron-right" size={13} />
                </button>
              </div>
            </li>
          {:else if item.kind === 'approval'}
            {@const h = item.handoff}
            <li class="card approval">
              <div class="chead">
                <span class="tag tag-approval">
                  <Icon name={h.reason === 'review_cap' ? 'triangle-alert' : 'send'} size={12} />
                  {h.reason === 'review_cap' ? 'Review cap' : 'Approval'}
                </span>
                <span class="who">
                  <b>{roleName(h.by || ORCHESTRATOR)}</b> → <b>{roleName(h.role)}</b>
                </span>
                <span class="dev-chip"><Icon name="laptop" size={11} /> {item.device.name}</span>
                <span class="muted small time">{ago(h.at)}</span>
              </div>
              {#if h.reason === 'review_cap'}
                <div class="warn">
                  <Icon name="triangle-alert" size={14} />
                  <span>Review loop cap reached. Approve another round or refuse to stop and merge.</span>
                </div>
              {/if}
              <div class="meta muted small">
                <span>{sessionTitle(item.session)}</span>
                <span class="agent-pill"><AgentIcon kind={h.kind} size={13} /> {kindLabel[h.kind] ?? h.kind}</span>
              </div>
              {#if editing[key] !== undefined}
                <textarea class="field task-edit" rows="4" aria-label="Edit task" bind:value={editing[key]}></textarea>
              {:else}
                <p class="preview">{h.text}</p>
              {/if}
              <div class="actions">
                <button class="btn primary" disabled={isBusy} onclick={() => decideApproval(key, item.device, item.session, h, true)}>
                  <Icon name="check" size={14} /> Approve
                </button>
                {#if editing[key] === undefined}
                  <button class="btn" disabled={isBusy} onclick={() => (editing[key] = h.text)}>
                    <Icon name="pencil" size={13} /> Edit
                  </button>
                {:else}
                  <button class="btn" disabled={isBusy} onclick={() => delete editing[key]}>Cancel edit</button>
                {/if}
                <button class="btn danger" disabled={isBusy} onclick={() => decideApproval(key, item.device, item.session, h, false)}>
                  Refuse
                </button>
                <span class="grow"></span>
                <button class="btn subtle" onclick={() => openSession(item.device.url, item.session.id)}>
                  Open session <Icon name="chevron-right" size={13} />
                </button>
              </div>
            </li>
          {:else if item.kind === 'remote'}
            {@const h = item.handoff}
            {@const dispatched = !!h.remote_session && h.state !== 'remote'}
            <li class="card remote">
              <div class="chead">
                <span class="tag tag-remote"><Icon name="laptop" size={12} /> {dispatched ? 'Remote · working' : 'Remote'}</span>
                <span class="who">
                  <b>{roleName(h.by || ORCHESTRATOR)}</b> → <b>{roleName(h.role)}</b>
                </span>
                <span class="route-badge" class:offline={!item.target}>
                  <span>{item.device.name}</span>
                  <span class="arrow">→</span>
                  <span>{item.target ? item.target.name : h.device || 'remote'}</span>
                </span>
                <span class="muted small time">{ago(h.at)}</span>
              </div>
              <div class="meta muted small">
                <span>{sessionTitle(item.session)}</span>
                <span class="agent-pill"><AgentIcon kind={h.kind} size={13} /> {kindLabel[h.kind] ?? h.kind}</span>
              </div>
              {#if !item.target}
                <div class="warn">
                  <Icon name="triangle-alert" size={14} />
                  <span>Target device “{h.device || 'unknown'}” is offline or not paired.</span>
                </div>
              {/if}
              <p class="preview">{h.text}</p>
              <div class="actions">
                {#if !dispatched}
                  <button
                    class="btn primary"
                    disabled={isBusy || !item.target}
                    onclick={() => item.target && dispatchRemote(key, item.device, item.session, h, item.target)}
                  >
                    <Icon name="play" size={13} /> Dispatch to {item.target ? item.target.name : h.device || 'target'}
                  </button>
                {:else}
                  <button
                    class="btn primary"
                    disabled={isBusy || !item.target}
                    onclick={() => item.target && syncRemote(key, item.device, item.session, h, item.target)}
                  >
                    <Icon name="refresh-cw" size={13} /> Sync reply
                  </button>
                  {#if item.target && h.remote_session}
                    <button
                      class="btn outline"
                      onclick={() => openSession(item.target!.url, h.remote_session!)}
                    >
                      Open remote session
                    </button>
                  {/if}
                {/if}
                <span class="grow"></span>
                <button class="btn subtle" onclick={() => openSession(item.device.url, item.session.id)}>
                  Source session <Icon name="chevron-right" size={13} />
                </button>
              </div>
            </li>
          {:else if item.kind === 'needs_input'}
            {@const a = item.agent}
            <li class="card needs-input">
              <div class="chead">
                <span class="tag tag-ask"><Icon name="message-circle-question" size={12} /> Needs you</span>
                <span class="who"><b>{agentName(a)}</b></span>
                <span class="dev-chip"><Icon name="laptop" size={11} /> {item.device.name}</span>
                <span class="muted small time">{ago(a.updated_at)}</span>
              </div>
              <div class="meta muted small">
                <span>{sessionTitle(item.session)}</span>
                <span class="agent-pill"><AgentIcon kind={a.kind} size={13} /> {kindLabel[a.kind] ?? a.kind}</span>
                {#if a.task}<span>· {a.task}</span>{/if}
              </div>
              <div class="actions">
                <button class="btn primary" onclick={() => openSession(item.device.url, item.session.id, a.id)}>
                  Open session
                </button>
              </div>
            </li>
          {:else}
            {@const a = item.agent}
            <li class="card attention">
              <div class="chead">
                <span class="tag tag-done"><Icon name="check" size={12} /> Finished</span>
                <span class="who"><b>{agentName(a)}</b></span>
                <span class="dev-chip"><Icon name="laptop" size={11} /> {item.device.name}</span>
                <span class="muted small time">{ago(a.updated_at)}</span>
              </div>
              <div class="meta muted small">
                <span>{sessionTitle(item.session)}</span>
                <span class="agent-pill"><AgentIcon kind={a.kind} size={13} /> {kindLabel[a.kind] ?? a.kind}</span>
                {#if a.task}<span>· {a.task}</span>{/if}
              </div>
              <div class="actions">
                <button class="btn primary" onclick={() => openSession(item.device.url, item.session.id, a.id)}>
                  Open
                </button>
                <button class="btn" disabled={isBusy} onclick={() => markSeen(key, item.device, item.session)}>
                  <Icon name="eye" size={13} /> Mark seen
                </button>
              </div>
            </li>
          {/if}
        {/each}
      </ul>
    {/if}
  </div>
</div>

<style>
  .inbox {
    height: 100%;
    display: flex;
    flex-direction: column;
  }
  header {
    flex: none;
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 12px 16px;
    border-bottom: 1px solid var(--line);
  }
  header h2 {
    margin: 0;
    font-size: 19px;
  }
  .total-badge {
    padding: 1px 7px;
    border-radius: 3px;
    border: 1px solid var(--line);
    border-bottom: 2px solid var(--ink);
    background: var(--bg-raise);
    color: var(--fg);
    font-size: 12px;
    font-weight: 700;
  }
  .grow {
    flex: 1;
  }
  .content {
    width: 100%;
    max-width: 780px;
    margin: 0 auto;
    padding: 16px 20px 40px;
    display: flex;
    flex-direction: column;
    gap: 14px;
  }
  .filters {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
  }
  .pill {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    height: 29px;
    padding: 0 11px;
    border: 1px solid var(--line);
    border-radius: 6px;
    background: var(--bg-raise);
    color: var(--fg-soft);
    font-size: 13px;
    font-weight: 650;
    transition: border-color 0.12s, background 0.12s, color 0.12s;
  }
  .pill:hover {
    background: var(--bg-hover);
    color: var(--fg);
  }
  .pill.sel {
    border-color: var(--ink);
    background: var(--ink);
    color: var(--bg);
  }
  .pcount {
    font-size: 11px;
    opacity: 0.85;
  }
  .error {
    margin: 0;
    padding: 8px 12px;
    border: 1px solid var(--red);
    border-radius: 10px;
    color: var(--red);
    font-size: 13px;
  }
  .empty {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 8px;
    padding: 56px 16px;
    text-align: center;
  }
  .empty-title {
    margin: 4px 0 0;
    font-size: 17px;
    font-weight: 750;
    color: var(--fg);
  }
  .empty p {
    margin: 0;
  }
  .small {
    font-size: 12px;
  }
  .cards {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    border-top: 1px solid var(--line);
  }
  .card {
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding: 14px 12px;
    border: 0;
    border-bottom: 1px solid var(--line);
    border-radius: 0;
    background: transparent;
    transition: background 0.12s ease;
  }
  .card:hover {
    background: var(--bg-side);
  }
  .chead {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px;
  }
  .tag {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    padding: 2px 8px;
    border-radius: 3px;
    border: 1px solid var(--line);
    border-bottom: 2px solid var(--muted);
    background: var(--bg-raise);
    color: var(--fg);
    font-size: 11px;
    font-weight: 800;
    letter-spacing: 0.03em;
    text-transform: uppercase;
  }
  .tag-approval,
  .tag-ask {
    border-color: color-mix(in srgb, var(--amber) 48%, var(--line));
    border-bottom-color: var(--amber);
    background: color-mix(in srgb, var(--amber) 10%, var(--bg-raise));
    color: var(--amber);
  }
  .tag-remote {
    border-color: color-mix(in srgb, var(--blue) 48%, var(--line));
    border-bottom-color: var(--blue);
    background: color-mix(in srgb, var(--blue) 10%, var(--bg-raise));
    color: var(--blue);
  }
  .tag-done {
    border-color: color-mix(in srgb, var(--green) 48%, var(--line));
    border-bottom-color: var(--green);
    background: color-mix(in srgb, var(--green) 10%, var(--bg-raise));
    color: var(--green);
  }
  .who {
    color: var(--fg);
    font-size: 14px;
  }
  .dev-chip,
  .route-badge {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    padding: 1px 7px;
    border: 1px solid var(--line);
    border-radius: 4px;
    background: var(--bg-side);
    color: var(--fg-soft);
    font-size: 11.5px;
    font-weight: 650;
  }
  .route-badge .arrow {
    color: var(--muted);
  }
  .route-badge.offline {
    border-color: color-mix(in srgb, var(--red) 50%, var(--line));
    color: var(--red);
  }
  .time {
    margin-left: auto;
  }
  .meta {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
  }
  .agent-pill {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    padding: 1px 6px;
    border-radius: 4px;
    border: 1px solid var(--line);
    background: var(--bg-raise);
    color: var(--fg);
  }
  .warn {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 6px 10px;
    border-radius: 10px;
    background: color-mix(in srgb, var(--red) 10%, transparent);
    color: var(--red);
    font-size: 12.5px;
    font-weight: 600;
  }
  .preview {
    margin: 0;
    padding: 8px 10px;
    max-height: 150px;
    overflow: auto;
    white-space: pre-wrap;
    word-break: break-word;
    border: 1px solid var(--line);
    border-bottom: 2px solid var(--line-strong, var(--line));
    border-radius: 4px;
    background: var(--bg-raise);
    color: var(--fg);
    font-size: 13.5px;
    line-height: 1.5;
  }
  .task-edit {
    height: auto;
    padding: 8px 10px;
    resize: vertical;
    font-size: 13px;
  }
  .actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
  }
  .actions .btn {
    height: 30px;
    padding: 0 12px;
    font-size: 13px;
  }
  .actions .btn.primary {
    padding: 0 14px;
  }
  .btn.subtle {
    color: var(--muted);
    font-size: 12.5px;
  }
  .btn.subtle:hover {
    color: var(--fg);
  }
  @media (max-width: 760px) {
    header {
      padding: 10px 10px;
    }
    .content {
      padding: 12px 12px max(40px, env(safe-area-inset-bottom));
    }
    .card {
      padding: 10px 12px;
    }
  }
</style>
