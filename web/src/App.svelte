<script lang="ts">
  import { onMount } from 'svelte'
  import { app } from './lib/state.svelte'
  import Automation from './lib/components/Automation.svelte'
  import Extensions from './lib/components/Extensions.svelte'
  import Guide from './lib/components/Guide.svelte'
  import Home from './lib/components/Home.svelte'
  import Inbox from './lib/components/Inbox.svelte'
  import Lock from './lib/components/Lock.svelte'
  import NewSession from './lib/components/NewSession.svelte'
  import QuickSwitcher from './lib/components/QuickSwitcher.svelte'
  import Projects from './lib/components/Projects.svelte'
  import SessionView from './lib/components/SessionView.svelte'
  import Settings from './lib/components/Settings.svelte'
  import Sidebar from './lib/components/Sidebar.svelte'
  import Resizer from './lib/components/Resizer.svelte'
  import PwaPrompt from './lib/components/PwaPrompt.svelte'
  import Toast from './lib/components/Toast.svelte'
  import Dialog from './lib/components/Dialog.svelte'
  import UsageView from './lib/components/UsageView.svelte'
  import { setAttention } from './lib/favicon'

  onMount(() => {
    app.start()
    // Keep the layout above the on-screen keyboard (DESIGN §13.2).
    const vv = window.visualViewport
    const fit = () => document.documentElement.style.setProperty('--vh', `${vv?.height ?? innerHeight}px`)
    fit()
    vv?.addEventListener('resize', fit)
    return () => {
      vv?.removeEventListener('resize', fit)
      app.stop()
    }
  })

  // Tab title and favicon show how many agents need you.
  $effect(() => {
    setAttention(
      app.sessions.live.reduce(
        (n, s) => n + s.agents.filter((a) => a.state !== 'ended' && (a.attention || a.state === 'needs_input')).length,
        0,
      ),
    )
  })

  // On a phone the list is its own screen; elsewhere it's a sidebar.
  // Tapping Studio on a phone opens Home (Cat Lounge + Quick/Factory composer).
  const showSide = $derived(!app.narrow || app.route.name === 'home')
  const showMain = $derived(!app.narrow || app.route.name !== 'home' || app.devices.length === 0)

  function onGlobalKey(e: KeyboardEvent) {
    if (app.locked) return
    const mod = e.ctrlKey || e.metaKey
    if (mod && !e.altKey && !e.shiftKey && e.key.toLowerCase() === 'k') {
      e.preventDefault()
      app.switcher = !app.switcher
      return
    }
    // Alt+] / Alt+[ : jump to next / previous actionable inbox item across devices (ADR 0039).
    if (e.altKey && !mod && !e.shiftKey && (e.key === ']' || e.key === '[')) {
      e.preventDefault()
      if (!app.jumpInbox(e.key === ']' ? 1 : -1)) {
        app.notify('Inbox is clear', 'happy')
      }
      return
    }
    // Ctrl+Shift+P : pin / unpin currently open session.
    if (mod && e.shiftKey && !e.altKey && e.key.toLowerCase() === 'p' && app.route.name === 'session') {
      e.preventDefault()
      const s = app.session(app.route.device, app.route.id)
      if (s && !s.ended_at) {
        const next = !s.pinned
        app.triageSession(s.device, s.id, { pinned: next }).catch((err) =>
          app.notify(err instanceof Error ? err.message : String(err), 'grumpy'),
        )
      }
      return
    }
    // Ctrl+Shift+E : settle current session and jump to next actionable inbox item.
    if (mod && e.shiftKey && !e.altKey && e.key.toLowerCase() === 'e' && app.route.name === 'session') {
      e.preventDefault()
      const s = app.session(app.route.device, app.route.id)
      if (s && !s.ended_at) {
        const next = !s.settled
        app
          .triageSession(s.device, s.id, { settled: next })
          .then(() => {
            if (next) {
              if (!app.jumpInbox(1, true)) {
                app.route = { name: 'home' }
              }
            }
          })
          .catch((err) => app.notify(err instanceof Error ? err.message : String(err), 'grumpy'))
      }
    }
  }
</script>

<svelte:window onkeydown={onGlobalKey} />

{#if app.locked}
  <!-- Nothing else is mounted, so every terminal's socket closes too. -->
  <Lock />
{:else}
  <div class="app" class:narrow={app.narrow}>
    {#if showSide && app.devices.length > 0}
      <Sidebar />
      {#if !app.narrow && showMain}<Resizer name="side" panel="before" min={200} max={480} />{/if}
    {/if}
    {#if showMain}
      <main>
        {#if app.route.name === 'session'}
          {#key app.route.device + app.route.id}
            <SessionView device={app.route.device} id={app.route.id} />
          {/key}
        {:else if app.route.name === 'projects'}
          <Projects device={app.route.device} project={app.route.project} tab={app.route.tab} />
        {:else if app.route.name === 'inbox'}
          <Inbox />
        {:else if app.route.name === 'automation'}
          <Automation />
        {:else if app.route.name === 'settings'}
          <Settings />
        {:else if app.route.name === 'usage'}
          <UsageView />
        {:else if app.route.name === 'extensions'}
          <Extensions />
        {:else if app.route.name === 'guide'}
          <Guide />
        {:else}
          <Home />
        {/if}
      </main>
    {/if}
  </div>

  {#if app.sheet === 'new'}
    <NewSession />
  {/if}
  {#if app.switcher}
    <QuickSwitcher onclose={() => (app.switcher = false)} />
  {/if}
{/if}
<PwaPrompt />
<Toast />
<Dialog />

<style>
  .app {
    display: flex;
    height: var(--vh, 100dvh);
    overflow: hidden;
  }
  .app > :global(.side) {
    flex: none;
    width: var(--side-w);
  }
  .app.narrow > :global(.side) {
    flex: 1;
    width: auto !important;
  }
  main {
    flex: 1;
    min-width: 0;
    min-height: 0;
    height: 100%;
    overflow: hidden;
  }
</style>
