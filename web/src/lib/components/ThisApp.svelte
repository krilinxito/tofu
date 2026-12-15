<script lang="ts">
  // Settings of the desktop app itself, on this computer (DESIGN §13.4).
  import { native } from '../native'
  import { app } from '../state.svelte'
  import Switch from './Switch.svelte'

  let autostart = $state<boolean | null>(null)
  let error = $state('')

  native.autostart().then((on) => (autostart = on), () => {})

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
  .error {
    color: var(--red);
    font-size: 13px;
  }
</style>
