<script lang="ts">
  import { dialog } from '../dialog.svelte'
  import { app } from '../state.svelte'
  import Cat from './Cat.svelte'

  // The Android app while locked (ADR 0017): nothing of the devices is shown,
  // and the page holds no token until the fingerprint or PIN opens the vault.
  const l = $derived(app.locked!)
</script>

<div class="lock">
  {#if l.reason === 'no_lock'}
    <Cat mood="surprised" size={110} />
    <h2>Turn on a screen lock</h2>
    <p class="muted">
      Tofu keeps your devices' keys locked with your fingerprint or your phone's PIN, so it needs a screen lock. Set a PIN, pattern or password in
      Android's settings (Security), then come back.
    </p>
    <button class="btn primary" onclick={() => app.unlock()} disabled={app.unlocking}>I've set it</button>
  {:else if l.reason === 'invalidated'}
    <Cat mood="grumpy" size={110} />
    <h2>Pair your devices again</h2>
    <p class="muted">
      Your phone's fingerprints or screen lock changed, so Android threw away the key that protected Tofu's devices. Pair them again in Settings.
    </p>
    <button class="btn primary" onclick={() => app.startOver()}>Go to Settings</button>
  {:else if l.reason === 'failed'}
    <Cat mood="grumpy" size={110} />
    <h2>Couldn't unlock</h2>
    <p class="muted">{l.message || 'Something went wrong.'}</p>
    <button class="btn primary" onclick={() => app.unlock()} disabled={app.unlocking}>Try again</button>
    <button class="btn" onclick={async () =>
        (await dialog.confirm({ title: 'Forget every paired device on this phone?', body: 'You pair them again afterwards.', ok: 'Forget', danger: true })) &&
        app.startOver()}>Forget devices and pair again</button>
  {:else}
    <Cat mood="secret" size={110} />
    <h2>Tofu is locked</h2>
    <p class="muted">Unlock with your fingerprint or your phone's PIN.</p>
    <button class="btn primary" onclick={() => app.unlock()} disabled={app.unlocking}>Unlock</button>
  {/if}
</div>

<style>
  .lock {
    height: var(--vh, 100dvh);
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 12px;
    padding: 24px;
    text-align: center;
  }
  h2 {
    margin: 8px 0 0;
  }
  p {
    max-width: 34ch;
    margin: 0 0 8px;
  }
</style>
