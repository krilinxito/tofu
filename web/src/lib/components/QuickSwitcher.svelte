<script lang="ts">
  import { onMount } from 'svelte'
  import { app } from '../state.svelte'
  import { ago, sessionTitle } from '../sessions'
  import { filterSwitchItems, type SwitchItem } from '../switcher'
  import AgentIcon from './AgentIcon.svelte'
  import Icon from './Icon.svelte'

  // Global Quick Switcher (Ctrl+K): jump to any live or history session,
  // project, view, or quick action across all paired devices.
  let { onclose }: { onclose: () => void } = $props()

  let query = $state('')
  let index = $state(0)
  let inputEl = $state<HTMLInputElement>()

  onMount(() => {
    inputEl?.focus()
    for (const d of app.devices) if (d.online && !d.projects) app.loadProjects(d).catch(() => {})
  })

  const multi = $derived(app.devices.length > 1)
  const devName = (url: string) => app.dev(url)?.name ?? ''

  const allItems = $derived.by((): SwitchItem[] => {
    const out: SwitchItem[] = [
      {
        id: 'act:new',
        kind: 'action',
        title: 'New session',
        subtitle: 'Start a Solo agent or Orchestra team',
        keywords: 'create start orchestra solo',
        icon: 'plus',
        run: () => app.newSession(),
      },
      {
        id: 'act:inbox',
        kind: 'action',
        title: 'Inbox',
        subtitle: 'Approvals, remote handoffs, and agents needing you',
        keywords: 'approvals notifications',
        icon: 'inbox',
        run: () => (app.route = { name: 'inbox' }),
      },
      {
        id: 'act:crons',
        kind: 'action',
        title: 'Crons',
        subtitle: 'Scheduled agent runs',
        keywords: 'automation schedule timer',
        icon: 'clock',
        run: () => (app.route = { name: 'automation' }),
      },
      {
        id: 'act:extensions',
        kind: 'action',
        title: 'Extensions & Skills',
        subtitle: 'Create skills and sync MCPs / plugins',
        keywords: 'skills mcp plugins create skill',
        icon: 'puzzle',
        run: () => (app.route = { name: 'extensions' }),
      },
      {
        id: 'act:projects',
        kind: 'action',
        title: 'Projects',
        subtitle: 'Browse folders, files, diffs, and boards',
        keywords: 'folders repos git diff',
        icon: 'folder',
        run: () => (app.route = { name: 'projects' }),
      },
      {
        id: 'act:usage',
        kind: 'action',
        title: 'Usage & Budgets',
        subtitle: '5-hour and weekly subscription windows',
        keywords: 'quota tokens cost',
        icon: 'gauge',
        run: () => (app.route = { name: 'usage' }),
      },
      {
        id: 'act:settings',
        kind: 'action',
        title: 'Settings',
        subtitle: 'Devices, pairing, notifications, teams, theme',
        keywords: 'pair theme power auto start',
        icon: 'settings',
        run: () => (app.route = { name: 'settings' }),
      },
      ...(app.pinEnabled
        ? [
            {
              id: 'act:lock',
              kind: 'action' as const,
              title: 'Lock Tofu',
              subtitle: 'Clear decrypted keys from memory and require App PIN',
              keywords: 'pin vault security logout',
              icon: 'lock' as const,
              run: () => app.lock(),
            },
          ]
        : []),
    ]

    for (const s of app.sessions.live) {
      const lead = !s.team ? (s.agents.find((a) => a.state !== 'ended' && a.kind !== 'shell') ?? s.agents[0]) : undefined
      out.push({
        id: `live:${s.device}:${s.id}`,
        kind: 'live',
        title: sessionTitle(s),
        subtitle: [s.project, multi ? devName(s.device) : '', ago(s.updated_at)].filter(Boolean).join(' · '),
        keywords: [s.project, s.team?.blueprint ?? '', ...s.agents.map((a) => a.kind)].join(' '),
        icon: s.team ? 'network' : 'message-circle',
        agentKind: lead?.kind,
        badge: 'live',
        run: () => (app.route = { name: 'session', device: s.device, id: s.id }),
      })
    }

    for (const d of app.devices) {
      for (const p of d.projects ?? []) {
        out.push({
          id: `proj:${d.url}:${p.id}`,
          kind: 'project',
          title: p.name,
          subtitle: [p.root, multi ? d.name : '', p.archived ? 'archived' : ''].filter(Boolean).join(' · '),
          keywords: `${p.id} project folder`,
          icon: p.vcs ? 'git-branch' : 'folder',
          badge: p.archived ? 'archived' : 'project',
          run: () => (app.route = { name: 'projects', device: d.url, project: p.id }),
        })
      }
    }

    for (const s of app.sessions.history) {
      const lead = !s.team ? (s.agents.find((a) => a.kind !== 'shell') ?? s.agents[0]) : undefined
      out.push({
        id: `hist:${s.device}:${s.id}`,
        kind: 'history',
        title: sessionTitle(s),
        subtitle: [s.project, multi ? devName(s.device) : '', ago(s.ended_at ?? s.updated_at)].filter(Boolean).join(' · '),
        keywords: [s.project, s.team?.blueprint ?? '', 'history'].join(' '),
        icon: s.team ? 'network' : 'message-circle',
        agentKind: lead?.kind,
        badge: 'history',
        run: () => (app.route = { name: 'session', device: s.device, id: s.id }),
      })
    }

    return out
  })

  const results = $derived(filterSwitchItems(allItems, query, 50))

  $effect(() => {
    void query
    index = 0
  })

  function choose(it: SwitchItem | undefined) {
    if (!it) return
    onclose()
    // Dismiss any open sheet (like NewSession) before running the chosen jump.
    app.sheet = null
    it.run()
  }

  function onkeydown(e: KeyboardEvent) {
    if (e.key === 'Escape') {
      e.preventDefault()
      onclose()
      return
    }
    if (!results.length) return
    if (e.key === 'ArrowDown') {
      e.preventDefault()
      index = (index + 1) % results.length
    } else if (e.key === 'ArrowUp') {
      e.preventDefault()
      index = (index - 1 + results.length) % results.length
    } else if (e.key === 'Enter') {
      e.preventDefault()
      choose(results[index] ?? results[0])
    }
  }
</script>

<svelte:window
  onkeydowncapture={(e) => {
    if (e.key === 'Escape' && !e.defaultPrevented) {
      e.preventDefault()
      e.stopPropagation()
      onclose()
    }
  }}
/>

<div class="scrim" role="presentation" onclick={onclose}></div>
<div class="box surface" role="dialog" aria-label="Quick switcher" tabindex="-1" {onkeydown}>
  <div class="search-row">
    <Icon name="search" size={16} />
    <input
      bind:this={inputEl}
      bind:value={query}
      placeholder="Jump to a session, project, or action…"
      aria-label="Search sessions, projects, and actions"
    />
    <kbd class="esc mono">Esc</kbd>
  </div>
  <div class="list scroll" role="listbox">
    {#each results as it, i (it.id)}
      <button
        type="button"
        class="row"
        class:sel={i === index}
        role="option"
        aria-selected={i === index}
        onmouseenter={() => (index = i)}
        onclick={() => choose(it)}
      >
        <span class="ico">
          {#if it.agentKind}<AgentIcon kind={it.agentKind} size={15} />{:else}<Icon name={it.icon} size={15} />{/if}
        </span>
        <span class="main">
          <span class="t">{it.title}</span>
          <span class="sub muted">{it.subtitle}</span>
        </span>
        {#if it.badge}<span class="badge" class:live={it.badge === 'live'}>{it.badge}</span>{/if}
      </button>
    {:else}
      <p class="empty muted">No matches for “{query}”</p>
    {/each}
  </div>
</div>

<style>
  .scrim {
    position: fixed;
    inset: 0;
    z-index: var(--z-switcher, 160);
    background: #2623222e;
    backdrop-filter: blur(1.5px);
  }
  .box {
    position: fixed;
    z-index: calc(var(--z-switcher, 160) + 1);
    top: 12vh;
    left: 50%;
    transform: translateX(-50%);
    width: min(560px, calc(100vw - 24px));
    max-height: 70vh;
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }
  .search-row {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 12px 14px;
    border-bottom: 1px solid var(--line);
    color: var(--muted);
  }
  input {
    flex: 1;
    min-width: 0;
    border: 0;
    outline: 0;
    background: none;
    color: var(--fg);
    font: inherit;
    font-size: 15px;
  }
  .esc {
    padding: 2px 6px;
    border: 1px solid var(--line);
    border-radius: 6px;
    font-size: 11px;
    color: var(--muted);
  }
  .list {
    flex: 1;
    min-height: 0;
    padding: 6px;
  }
  .row {
    display: flex;
    align-items: center;
    gap: 10px;
    width: 100%;
    padding: 8px 10px;
    border: 0;
    border-radius: 10px;
    background: none;
    text-align: left;
    color: var(--fg);
  }
  .row.sel {
    background: var(--bg-hover);
  }
  .ico {
    flex: none;
    display: grid;
    place-items: center;
    color: var(--fg-soft);
  }
  .main {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
  }
  .t {
    font-weight: 650;
    font-size: 13.5px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .sub {
    font-size: 12px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .badge {
    flex: none;
    padding: 1px 6px;
    border: 1px solid var(--line);
    border-radius: 3px;
    font-size: 10.5px;
    font-weight: 700;
    color: var(--muted);
  }
  .badge.live {
    border-color: var(--blue);
    color: var(--blue);
  }
  .empty {
    margin: 0;
    padding: 20px 12px;
    text-align: center;
    font-size: 13px;
  }
</style>
