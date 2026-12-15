<script lang="ts">
  // Settings of the desktop app itself, on this computer (DESIGN §13.4).
  import { native } from '../native'
  import { app } from '../state.svelte'
  import Switch from './Switch.svelte'

  let autostart = $state<boolean | null>(null)
  let error = $state('')

  native.autostart().then((on) => (autostart = on), () => {})

  // Updates from the GitHub releases (ADR 0015).
  let checking = $state(false)
  let installing = $state(false)
  if (!app.update) check()

  async function check() {
    error = ''
    checking = true
    try {
      await app.checkUpdate()
    } catch (e) {
      error = `Couldn’t look for updates: ${e}`
    }
    checking = false
  }

  async function install() {
    error = ''
    installing = true
    try {
      await native.installUpdate() // Tofu closes and opens again
    } catch (e) {
      error = `Couldn’t update: ${e}`
      installing = false
    }
  }

  async function setAutostart(on: boolean) {
    error = ''
    try {
      autostart = await native.setAutostart(on)
    } catch (e) {
      error = String(e)
    }
  }
</script>

<section>
  <h3 class="label">This app</h3>
  <Switch label="Notifications on this computer" on={app.notices} onchange={(on) => app.setNotices(on)}>
    When an agent needs you, or finishes something long, and Tofu isn’t in front of you.
  </Switch>
  {#if autostart !== null}
    <Switch label="Open when you sign in" on={autostart} onchange={setAutostart}>
      Starts in the tray, so your phone can reach this computer after a restart.
    </Switch>
  {/if}
  <div class="update">
    <div>
      <div>Updates</div>
      <div class="muted small">
        {#if installing}
          Downloading Tofu {app.update?.version}… it will open again by itself. Agents keep running.
        {:else if app.update?.version}
          Tofu {app.update.version} is ready (you have {app.update.current}).
        {:else if app.update}
          Tofu {app.update.current} is the newest.
        {:else}
          Looking…
        {/if}
      </div>
    </div>
    {#if app.update?.version}
      <button class="btn primary" disabled={installing} onclick={install}>Update and restart</button>
    {:else}
      <button class="btn" disabled={checking} onclick={check}>{checking ? 'Looking…' : 'Check now'}</button>
    {/if}
  </div>
  {#if error}<p class="error">{error}</p>{/if}
</section>

<style>
  section {
    padding: 18px 0;
    border-top: 1px solid var(--line);
  }
  h3 {
    margin: 0 0 10px;
    font-weight: 500;
  }
  .update {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 8px 0;
  }
  .small {
    font-size: 13px;
  }
  .error {
    color: var(--red);
    font-size: 13px;
  }
</style>
