<script lang="ts">
  import { dialog } from '../dialog.svelte'
  import { isValidPin, pinBackoffMs } from '../pinVault'
  import { app } from '../state.svelte'
  import Cat from './Cat.svelte'
  import Icon from './Icon.svelte'

  // Lock screen for both the Android native vault (ADR 0017) and the Browser/PWA
  // AES-256-GCM PIN vault (ADR 0034): nothing of the devices is mounted or held
  // in memory until unlocked.
  const l = $derived(app.locked!)

  const THROTTLE_KEY = 'tofu.pin_throttle'

  function loadThrottle(): { failures: number; cooldownUntil: number } {
    try {
      const raw = localStorage.getItem(THROTTLE_KEY)
      if (!raw) return { failures: 0, cooldownUntil: 0 }
      const p = JSON.parse(raw) as { failures?: number; cooldownUntil?: number }
      return {
        failures: typeof p.failures === 'number' && p.failures > 0 ? p.failures : 0,
        cooldownUntil: typeof p.cooldownUntil === 'number' && p.cooldownUntil > 0 ? p.cooldownUntil : 0,
      }
    } catch {
      return { failures: 0, cooldownUntil: 0 }
    }
  }

  function saveThrottle(f: number, until: number) {
    try {
      if (f <= 0 && until <= 0) localStorage.removeItem(THROTTLE_KEY)
      else localStorage.setItem(THROTTLE_KEY, JSON.stringify({ failures: f, cooldownUntil: until }))
    } catch {
      /* ignore */
    }
  }

  const initThrottle = loadThrottle()
  let pin = $state('')
  let pinErr = $state('')
  let failures = $state(initThrottle.failures)
  let cooldownUntil = $state(initThrottle.cooldownUntil)
  let nowMs = $state(Date.now())

  $effect(() => {
    if (cooldownUntil <= Date.now()) return
    const t = window.setInterval(() => {
      nowMs = Date.now()
      if (nowMs >= cooldownUntil) clearInterval(t)
    }, 250)
    return () => clearInterval(t)
  })

  const waitSec = $derived(cooldownUntil > nowMs ? Math.ceil((cooldownUntil - nowMs) / 1000) : 0)

  function pushDigit(d: string) {
    if (app.unlocking || waitSec > 0 || pin.length >= 8) return
    pinErr = ''
    pin += d
  }

  function backspace() {
    if (app.unlocking || !pin.length) return
    pinErr = ''
    pin = pin.slice(0, -1)
  }

  async function submitPin() {
    if (app.unlocking || waitSec > 0) return
    if (!isValidPin(pin)) {
      pinErr = 'Enter 4 to 8 digits.'
      return
    }
    pinErr = ''
    try {
      const ok = await app.unlockPin(pin)
      if (ok) {
        pin = ''
        failures = 0
        cooldownUntil = 0
        saveThrottle(0, 0)
        return
      }
      failures++
      pin = ''
      const ms = pinBackoffMs(failures)
      if (ms > 0) {
        cooldownUntil = Date.now() + ms
        nowMs = Date.now()
        saveThrottle(failures, cooldownUntil)
        pinErr = `Wrong PIN. Try again in ${Math.ceil(ms / 1000)}s.`
      } else {
        saveThrottle(failures, 0)
        pinErr = 'Wrong PIN. Try again.'
      }
    } catch (e) {
      pinErr = e instanceof Error ? e.message : String(e)
    }
  }

  function onKeyDown(e: KeyboardEvent) {
    if (l.reason !== 'pin') return
    if (e.key >= '0' && e.key <= '9') {
      e.preventDefault()
      pushDigit(e.key)
    } else if (e.key === 'Backspace') {
      e.preventDefault()
      backspace()
    } else if (e.key === 'Enter' && pin.length >= 4) {
      e.preventDefault()
      submitPin()
    }
  }

  async function forgetPin() {
    const ok = await dialog.confirm({
      title: 'Forget paired devices & reset PIN?',
      body: 'This only clears this phone’s encrypted keys — your PC and running agents are untouched. Scan the QR code from Settings on your PC to pair again.',
      ok: 'Reset & pair again',
      danger: true,
    })
    if (ok) {
      failures = 0
      cooldownUntil = 0
      saveThrottle(0, 0)
      app.resetPinVault()
    }
  }
</script>

<svelte:window onkeydown={onKeyDown} />

<div class="lock">
  {#if l.reason === 'pin'}
    <Cat mood={pinErr ? 'grumpy' : 'secret'} size={96} />
    <h2 class="title">Tofu is locked</h2>
    <p class="muted">Enter your App PIN to decrypt this device’s keys.</p>

    <div class="dots" aria-label="PIN entered: {pin.length} digits">
      {#each Array(Math.max(4, Math.min(8, pin.length + (pin.length >= 4 && pin.length < 8 ? 0 : 0)))) as _, i (i)}
        <span class="dot" class:on={i < pin.length}></span>
      {/each}
    </div>

    {#if waitSec > 0}
      <p class="err">Too many tries — wait {waitSec}s</p>
    {:else if pinErr}
      <p class="err">{pinErr}</p>
    {:else}
      <p class="hint muted small">{app.unlocking ? 'Decrypting vault…' : '4–8 digits'}</p>
    {/if}

    <div class="pad" role="group" aria-label="PIN keypad">
      {#each ['1', '2', '3', '4', '5', '6', '7', '8', '9'] as d (d)}
        <button type="button" class="key mono" disabled={app.unlocking || waitSec > 0} onclick={() => pushDigit(d)}>{d}</button>
      {/each}
      <button type="button" class="key action" title="Delete digit" aria-label="Delete digit" disabled={app.unlocking || !pin.length} onclick={backspace}>
        <Icon name="arrow-left" size={18} />
      </button>
      <button type="button" class="key mono" disabled={app.unlocking || waitSec > 0} onclick={() => pushDigit('0')}>0</button>
      <button
        type="button"
        class="key go"
        title="Unlock"
        aria-label="Unlock"
        disabled={app.unlocking || waitSec > 0 || pin.length < 4}
        onclick={submitPin}
      >
        <Icon name="check" size={18} stroke={2.2} />
      </button>
    </div>

    <button type="button" class="forgot" onclick={forgetPin}>Forgot PIN? Reset &amp; pair again</button>
  {:else if l.reason === 'no_lock'}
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
    gap: 10px;
    padding: 20px;
    text-align: center;
  }
  h2 {
    margin: 4px 0 0;
  }
  p {
    max-width: 34ch;
    margin: 0;
  }
  .dots {
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 12px;
    min-height: 24px;
    margin-top: 6px;
  }
  .dot {
    width: 12px;
    height: 12px;
    border-radius: 3px;
    border: 1.5px solid var(--line-strong, var(--line));
    background: var(--bg-raise);
    transition: background 100ms ease, border-color 100ms ease, transform 100ms ease;
  }
  .dot.on {
    border-color: var(--ink);
    background: var(--ink);
    transform: scale(1.08);
  }
  .hint,
  .err {
    min-height: 20px;
    font-size: 12.5px;
  }
  .err {
    color: var(--red);
    font-weight: 650;
  }
  .pad {
    display: grid;
    grid-template-columns: repeat(3, 68px);
    gap: 10px;
    margin-top: 4px;
  }
  .key {
    height: 54px;
    border-radius: 6px;
    border: 1px solid var(--line);
    border-bottom: 2px solid var(--line-strong, var(--line));
    background: var(--bg-raise);
    color: var(--fg);
    font-size: 20px;
    font-weight: 700;
    display: grid;
    place-items: center;
    cursor: pointer;
    user-select: none;
    -webkit-tap-highlight-color: transparent;
  }
  .key:active:not(:disabled) {
    transform: translateY(1px);
    background: var(--bg-hover);
  }
  .key:disabled {
    opacity: 0.42;
    cursor: default;
  }
  .key.action {
    background: var(--bg-side);
    color: var(--fg-soft);
  }
  .key.go {
    background: var(--ink);
    border-color: var(--ink);
    border-bottom-color: var(--ink);
    color: var(--bg);
  }
  .forgot {
    margin-top: 8px;
    border: 0;
    background: none;
    color: var(--muted);
    font-size: 12.5px;
    text-decoration: underline;
    cursor: pointer;
  }
  .forgot:hover {
    color: var(--fg);
  }
</style>
