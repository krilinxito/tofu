<script lang="ts">
  import { isPinVaultSupported, isValidPin } from '../pinVault'
  import { app } from '../state.svelte'
  import Icon from './Icon.svelte'

  // Browser / Mobile PWA AES-256-GCM App PIN lock settings (ADR 0034).
  const supported = isPinVaultSupported()

  let mode = $state<'idle' | 'setup' | 'change' | 'remove'>('idle')
  let curPin = $state('')
  let newPin = $state('')
  let confirmPin = $state('')
  let busy = $state(false)
  let error = $state('')

  function resetForm(next: 'idle' | 'setup' | 'change' | 'remove' = 'idle') {
    mode = next
    curPin = ''
    newPin = ''
    confirmPin = ''
    error = ''
  }

  async function submitSetup() {
    if (busy) return
    if (!isValidPin(newPin)) {
      error = 'Use 4 to 8 digits.'
      return
    }
    if (newPin.trim() !== confirmPin.trim()) {
      error = 'PINs do not match.'
      return
    }
    busy = true
    error = ''
    try {
      await app.enablePin(newPin)
      resetForm()
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      busy = false
    }
  }

  async function submitChange() {
    if (busy) return
    if (!isValidPin(curPin)) {
      error = 'Enter your current PIN.'
      return
    }
    if (!isValidPin(newPin)) {
      error = 'New PIN must be 4 to 8 digits.'
      return
    }
    if (newPin.trim() !== confirmPin.trim()) {
      error = 'New PINs do not match.'
      return
    }
    busy = true
    error = ''
    try {
      await app.changePin(curPin, newPin)
      resetForm()
    } catch (e) {
      error = e instanceof Error && e.message === 'wrong_pin' ? 'Current PIN is wrong.' : e instanceof Error ? e.message : String(e)
    } finally {
      busy = false
    }
  }

  async function submitRemove() {
    if (busy) return
    if (!isValidPin(curPin)) {
      error = 'Enter your current PIN to turn off lock.'
      return
    }
    busy = true
    error = ''
    try {
      await app.removePin(curPin)
      resetForm()
    } catch (e) {
      error = e instanceof Error && e.message === 'wrong_pin' ? 'Current PIN is wrong.' : e instanceof Error ? e.message : String(e)
    } finally {
      busy = false
    }
  }
</script>

<section class="pin-sec">
  <div class="pin-head">
    <h3 class="label">App PIN lock (Phone / PWA)</h3>
    {#if app.pinEnabled}
      <span class="hanko mono">AES-256 Active</span>
    {/if}
  </div>

  {#if !supported}
    <p class="muted small">App PIN encryption requires HTTPS (Tailscale Serve) or localhost.</p>
  {:else if app.pinEnabled}
    <p class="muted small">
      Paired device tokens are encrypted with AES-256-GCM in this browser and wiped from memory automatically after 2 minutes in the background.
    </p>
    <div class="row">
      <button type="button" class="btn primary" onclick={() => app.lock()}>
        <Icon name="lock" size={14} />Lock now
      </button>
      <button type="button" class="btn" onclick={() => resetForm(mode === 'change' ? 'idle' : 'change')}>Change PIN</button>
      <button type="button" class="btn danger" onclick={() => resetForm(mode === 'remove' ? 'idle' : 'remove')}>Remove PIN</button>
    </div>

    {#if mode === 'change'}
      <form class="pin-form" onsubmit={(e) => (e.preventDefault(), submitChange())}>
        <input class="field mono" type="password" inputmode="numeric" pattern="[0-9]*" maxlength="8" autocomplete="off" placeholder="Current PIN" bind:value={curPin} />
        <input class="field mono" type="password" inputmode="numeric" pattern="[0-9]*" maxlength="8" autocomplete="off" placeholder="New PIN (4–8 digits)" bind:value={newPin} />
        <input class="field mono" type="password" inputmode="numeric" pattern="[0-9]*" maxlength="8" autocomplete="off" placeholder="Confirm new PIN" bind:value={confirmPin} />
        <div class="row">
          <button type="submit" class="btn primary" disabled={busy}>{busy ? 'Saving…' : 'Update PIN'}</button>
          <button type="button" class="btn" onclick={() => resetForm()}>Cancel</button>
        </div>
      </form>
    {:else if mode === 'remove'}
      <form class="pin-form" onsubmit={(e) => (e.preventDefault(), submitRemove())}>
        <input class="field mono" type="password" inputmode="numeric" pattern="[0-9]*" maxlength="8" autocomplete="off" placeholder="Enter current PIN to disable" bind:value={curPin} />
        <div class="row">
          <button type="submit" class="btn danger" disabled={busy}>{busy ? 'Removing…' : 'Confirm remove'}</button>
          <button type="button" class="btn" onclick={() => resetForm()}>Cancel</button>
        </div>
      </form>
    {/if}
  {:else}
    <p class="muted small">
      Protect this phone or browser with a 4–8 digit PIN: encrypts your paired tokens with AES-256-GCM and auto-locks after 2 minutes away.
    </p>
    {#if mode === 'setup'}
      <form class="pin-form" onsubmit={(e) => (e.preventDefault(), submitSetup())}>
        <input class="field mono" type="password" inputmode="numeric" pattern="[0-9]*" maxlength="8" autocomplete="off" placeholder="Choose PIN (4–8 digits)" bind:value={newPin} />
        <input class="field mono" type="password" inputmode="numeric" pattern="[0-9]*" maxlength="8" autocomplete="off" placeholder="Confirm PIN" bind:value={confirmPin} />
        <div class="row">
          <button type="submit" class="btn primary" disabled={busy}>{busy ? 'Encrypting…' : 'Enable PIN lock'}</button>
          <button type="button" class="btn" onclick={() => resetForm()}>Cancel</button>
        </div>
      </form>
    {:else}
      <div class="row">
        <button type="button" class="btn primary" disabled={!app.devices.length} onclick={() => resetForm('setup')}>
          <Icon name="lock" size={14} />Set up PIN
        </button>
      </div>
    {/if}
  {/if}

  {#if error}<p class="error small">{error}</p>{/if}
</section>

<style>
  .pin-sec {
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding: 18px 0;
    border-top: 1px solid var(--line);
  }
  .pin-head {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  h3 {
    margin: 0;
    font-weight: 500;
  }
  .hanko {
    font-size: 10px;
    font-weight: 800;
    letter-spacing: 0.05em;
    text-transform: uppercase;
    padding: 1px 6px;
    border-radius: 3px;
    border: 1px solid color-mix(in srgb, var(--green) 48%, var(--line));
    border-bottom: 2px solid var(--green);
    background: color-mix(in srgb, var(--green) 9%, var(--bg-raise));
    color: var(--green);
  }
  p {
    margin: 0;
    line-height: 1.45;
  }
  .row {
    display: flex;
    gap: 8px;
    flex-wrap: wrap;
  }
  .pin-form {
    display: flex;
    flex-direction: column;
    gap: 8px;
    max-width: 280px;
    margin-top: 4px;
  }
  .error {
    color: var(--red);
  }
</style>
