<script lang="ts">
  import { dialog } from '../dialog.svelte'
  import { app, type Theme } from '../state.svelte'
  import { pairError, parseLink } from '../pairing'
  import Alerts from './Alerts.svelte'
  import BrowserPush from './BrowserPush.svelte'
  import CliBanner from './CliBanner.svelte'
  import FallbackSettings from './FallbackSettings.svelte'
  import Icon from './Icon.svelte'
  import PairAnother from './PairAnother.svelte'
  import Peers from './Peers.svelte'
  import PinLockSettings from './PinLockSettings.svelte'
  import RuntimeSettings from './RuntimeSettings.svelte'
  import ThisApp from './ThisApp.svelte'
  import ThisPhone from './ThisPhone.svelte'
  import ScanButton from './ScanButton.svelte'
  import { inApp, onPhone } from '../native'
  import type { IconName } from '../icons'

  let link = $state('')
  let linkField = $state<HTMLInputElement>()
  let linkError = $state('')

  async function add() {
    const p = parseLink(link)
    if (!p) {
      linkError = 'Not a pairing link. Copy it from Settings on that computer, or run `tofu pair` there.'
      return
    }
    linkError = ''
    try {
      await app.pair(p)
      link = ''
    } catch (e) {
      linkError = pairError(e)
    }
  }

  const themes: [Theme, IconName, string][] = [
    ['system', 'monitor', 'System'],
    ['light', 'sun', 'Light'],
    ['dark', 'moon', 'Dark'],
  ]
</script>

<div class="settings scroll">
  <header>
    {#if app.narrow}
      <button class="btn icon" title="Back" onclick={() => (app.route = { name: 'home' })}>
        <Icon name="arrow-left" size={18} />
      </button>
    {/if}
    <h2 class="title">Settings</h2>
  </header>

  <div class="content">
    <section>
      <h3 class="label">Devices</h3>
      {#each app.devices as d (d.url)}
        <div class="row">
          <span class="led" class:off={d.online === false}></span>
          <span class="main">
            <span>{d.name || 'device'}</span>
            <span class="muted small mono">{d.url}</span>
          </span>
          <span class="muted small">{d.online === false ? d.error : d.info ? `v${d.info.version} · ${d.info.mux}` : ''}</span>
          {#if !inApp || !app.isLocal(d.url)}
          <button class="btn icon danger" title="Forget this device" onclick={async () =>
            (await dialog.confirm({ title: `Forget ${d.name}?`, body: 'This device stops showing it; pair again to get it back.', ok: 'Forget', danger: true })) &&
            app.unpair(d.url)}>
            <Icon name="x" size={15} />
          </button>
          {/if}
        </div>
      {/each}
      {#if app.localError}
        <div class="row">
          <span class="main error">{app.localError}</span>
          <button class="btn" onclick={() => app.connectLocal()}>Try again</button>
        </div>
      {/if}
      <Peers onpick={() => linkField?.focus()} />
      <form class="add" onsubmit={(e) => (e.preventDefault(), add())}>
        <input class="field" placeholder="Paste a pairing link" bind:value={link} bind:this={linkField} />
        <button class="btn primary" disabled={!link.trim()}>Add</button>
      </form>
      {#if linkError}<p class="error">{linkError}</p>{/if}
      {#if onPhone}<div class="scan"><ScanButton /></div>{/if}
    </section>

    <PairAnother />

    {#if onPhone}<ThisPhone />{/if}
    {#if !onPhone && !inApp}
      <PinLockSettings />
      <BrowserPush />
    {/if}
    <Alerts />
    <CliBanner dev={app.devices.find((d) => d.online !== false) ?? app.devices[0]} showAll />
    <RuntimeSettings />
    <FallbackSettings />
    {#if inApp}<ThisApp />{/if}

    <section>
      <h3 class="label">Theme</h3>
      <div class="seg">
        {#each themes as [t, icon, label] (t)}
          <button class:sel={app.theme === t} onclick={() => app.setTheme(t)}><Icon name={icon} size={14} />{label}</button>
        {/each}
      </div>
    </section>
  </div>
</div>

<style>
  .settings {
    height: 100%;
  }
  header {
    display: flex;
    align-items: center;
    gap: 4px;
    height: 52px;
    padding: 0 16px;
    border-bottom: 1px solid var(--line);
  }
  h2 {
    margin: 0;
    font-size: 17px;
  }
  .content {
    max-width: 640px;
    padding: 8px 24px 40px;
  }
  section {
    padding: 18px 0;
  }
  .content section:not(:first-child) {
    border-top: 1px solid var(--line);
  }
  h3 {
    margin: 0 0 10px;
    font-weight: 500;
  }
  .row {
    display: flex;
    align-items: center;
    gap: 12px;
    padding: 6px 0;
  }
  .led {
    width: 7px;
    height: 7px;
    border-radius: 1.5px;
    background: var(--green);
    flex: none;
  }
  .led.off {
    background: transparent;
    border: 1.5px solid var(--muted);
    opacity: 0.7;
  }
  .main {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
  }
  .small {
    font-size: 12px;
  }
  .add {
    display: flex;
    gap: 6px;
    margin-top: 10px;
  }
  .add .btn {
    height: 36px;
  }
  .error {
    color: var(--red);
    font-size: 13px;
  }
  .scan {
    display: flex;
    flex-direction: column;
    gap: 6px;
    margin-top: 10px;
  }
</style>
