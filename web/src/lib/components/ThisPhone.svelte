<script lang="ts">
  // Settings of the Android app itself (ADR 0014): notifications by push.
  import { app } from '../state.svelte'
  import Switch from './Switch.svelte'

  const push = app.push!
  const s = $derived(push.state)
  const status = $derived.by(() => {
    if (!push.on || !s) return ''
    if (!s.distributors) return 'Install the ntfy app: it delivers Tofu’s notifications in the background.'
    if (s.failed) return `The ntfy app couldn’t register Tofu (${s.failed.toLowerCase().replace('_', ' ')}). Try again later.`
    if (push.busy) return 'Waiting for the ntfy app…'
    if (!s.endpoint)
      return 'The ntfy app didn’t answer. On Xiaomi phones, allow Autostart and no battery restrictions for ntfy and Tofu, then turn this off and on.'
    if (push.error) return push.error
    return 'On. You should have got a test notification.'
  })

  function set(on: boolean) {
    ;(on ? push.enable() : push.disable()).catch((e) => (push.error = String(e)))
  }
</script>

<section>
  <h3 class="label">This phone</h3>
  <Switch label="Notifications" on={push.on} onchange={set}>
    When an agent needs you or finishes something long, from every paired computer. The ntfy app delivers them, encrypted:
    only this phone can read them.
  </Switch>
  {#if status}<p class="muted small" class:error={!!push.error || !!s?.failed || !s?.distributors || (!push.busy && !s?.endpoint)}>{status}</p>{/if}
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
  p {
    margin: 6px 0 0;
  }
  .error {
    color: var(--red);
  }
</style>
