<script lang="ts">
  import Loading from './Loading.svelte'
  // Notifications and keep-awake of one device (DESIGN §14, §15.3).
  import { app } from '../state.svelte'
  import { subscribeLink } from '../alerts'
  import type { Daemon } from '../api'
  import type { DeviceSettings, SettingsPatch } from '../types'
  import Icon from './Icon.svelte'
  import Switch from './Switch.svelte'
  import { onPhone } from '../native'

  let url = $state(app.devices[0]?.url ?? '')
  const dev = $derived(app.dev(url) ?? app.devices[0])
  const api = $derived(dev?.api)

  let s = $state<DeviceSettings | null>(null)
  let error = $state('')
  let busy = $state(false)
  let sent = $state(false)
  let copied = $state(false)
  let server = $state('')
  let topic = $state('')
  let from: Daemon | undefined // the device `s` belongs to

  const android = /Android/i.test(navigator.userAgent)
  const host = $derived(s ? new URL(s.notify.url).host : '')
  const edited = $derived(!!s && (server.trim() !== s.notify.url || topic.trim() !== s.notify.topic))

  function show(x: DeviceSettings) {
    s = x
    server = x.notify.url
    topic = x.notify.topic
  }

  $effect(() => {
    const a = api
    void app.wake
    if (!a) return
    let live = true
    if (a !== from) s = null
    from = a
    a.settings()
      // Coming back from copying a topic elsewhere must not lose the edit.
      .then((x) => live && !edited && show(x))
      .catch(() => live && (s = null))
    return () => (live = false)
  })

  async function act(f: () => Promise<unknown>) {
    error = ''
    busy = true
    try {
      await f()
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      busy = false
    }
  }
  const change = (p: SettingsPatch) => act(async () => show(await api!.changeSettings(p)))

  const test = () =>
    act(async () => {
      await api!.testNotify()
      sent = true
      setTimeout(() => (sent = false), 4000)
    })

  async function copy() {
    await navigator.clipboard.writeText(s!.notify.topic)
    copied = true
    setTimeout(() => (copied = false), 1500)
  }
</script>

{#if dev}
  <section>
    <h3 class="label">{onPhone ? 'Notifications in the ntfy app' : 'Notifications'}</h3>
    {#if onPhone}<p class="hint">Not needed in this app: turn on This phone above instead.</p>{/if}
    {#if app.devices.length > 1}
      <div class="seg">
        {#each app.devices as d (d.url)}
          <button class:sel={d.url === dev.url} onclick={() => (url = d.url)}>{d.name || d.url}</button>
        {/each}
      </div>
    {/if}
    {#if s}
      <Switch on={s.notify.on} label="Tell my phone when an agent needs me" {busy} onchange={(on) => change({ notify: { on } })}>
        Also when one fails, or finishes{s.notify.idle_after_minutes > 0 ? ` after ${s.notify.idle_after_minutes} minutes or more` : ''}. Quiet while you’re using Tofu.
      </Switch>
      {#if s.notify.on}
        <ol>
          <li>
            Install the ntfy app on your phone:
            <a href="https://play.google.com/store/apps/details?id=io.heckel.ntfy" target="_blank" rel="noreferrer">Android</a> ·
            <a href="https://apps.apple.com/us/app/ntfy/id1625396347" target="_blank" rel="noreferrer">iPhone</a>
          </li>
          <li>
            {#if android}
              <a class="btn outline" href={subscribeLink(s.notify)}><Icon name="smartphone" size={14} />Subscribe on this phone</a>
            {:else}
              In the app, subscribe to this topic:
              <button class="topic mono" title="Copy the topic" onclick={copy}>
                <span>{s.notify.topic}</span><Icon name={copied ? 'check' : 'copy'} size={13} />
              </button>
              {#if host !== 'ntfy.sh'}<span class="muted">on the server {s.notify.url}</span>{/if}
            {/if}
          </li>
          <li>
            <button class="btn outline" disabled={busy} onclick={test}>{sent ? 'Sent' : 'Send a test'}</button>
          </li>
        </ol>
        <Switch on={s.notify.details} label="Show session names" {busy} onchange={(details) => change({ notify: { details } })}>
          Adds the session, project and device, and a link that opens it. {host} can read what it delivers. What you and your agents write is never
          included.
        </Switch>
        <details>
          <summary>Server and topic</summary>
          <form onsubmit={(e) => (e.preventDefault(), change({ notify: { url: server.trim(), topic: topic.trim() } }))}>
            <label>Server<input class="field" bind:value={server} spellcheck="false" autocapitalize="off" /></label>
            <label>Topic<input class="field mono" bind:value={topic} spellcheck="false" autocapitalize="off" placeholder="Empty makes a new one" /></label>
            <p class="hint">
              The topic works like a password: anyone who knows it can read your notifications. Use the same one on your other devices to subscribe only
              once.
            </p>
            <button class="btn primary" disabled={busy || !edited}>Save</button>
          </form>
        </details>
      {/if}
      {#if error || (s.notify.on && s.status.notify_error)}<p class="error">{error || s.status.notify_error}</p>{/if}
    {:else}
      {#if dev.online === false}<p class="hint">{dev.name} is unreachable.</p>{:else}<Loading />{/if}
    {/if}
  </section>

  {#if s}
    <section>
      <h3 class="label">Power</h3>
      <Switch on={s.power.keep_awake} label="Keep {dev.name || 'this device'} awake while agents work" {busy} onchange={(keep_awake) => change({ power: { keep_awake } })}>
        {#if s.status.awake}Awake now for your agents. {/if}Closing the lid still follows the system’s own setting.
      </Switch>
      {#if s.status.awake_error}<p class="error">{s.status.awake_error}</p>{/if}
    </section>

    <section>
      <h3 class="label">Teams</h3>
      <Switch
        on={!!s.teams?.auto_start}
        label="Auto-start temporary teams from skills"
        {busy}
        onchange={(auto_start) => change({ teams: { auto_start } })}
      >
        When off, a solo agent calling <code>tofu team start</code> asks for your approval before activating a saved blueprint. Tasks for Claude roles still ask for approval.
      </Switch>
    </section>
  {/if}
{/if}

<style>
  section {
    padding: 18px 0;
    border-top: 1px solid var(--line);
  }
  h3 {
    margin: 0 0 10px;
    font-weight: 500;
  }
  ol {
    margin: 6px 0 10px;
    padding-left: 20px;
  }
  li {
    padding: 5px 0;
  }
  li a:not(.btn) {
    color: inherit;
  }
  .btn {
    text-decoration: none;
  }
  .topic {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    max-width: 100%;
    padding: 3px 8px;
    border: 0;
    border-radius: 7px;
    background: var(--bg-side);
    color: var(--fg-soft);
    font-size: 12px;
    cursor: pointer;
  }
  .topic span {
    overflow-wrap: anywhere;
    text-align: left;
  }
  details {
    margin-top: 6px;
  }
  summary {
    color: var(--fg-soft);
    cursor: pointer;
  }
  form {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 10px;
    padding: 10px 0 0;
  }
  form label {
    display: flex;
    flex-direction: column;
    gap: 4px;
    width: 100%;
    font-size: 12.5px;
    color: var(--fg-soft);
  }
  .hint {
    margin: 0;
    font-size: 12.5px;
    line-height: 1.5;
    color: var(--muted);
  }
  .error {
    margin: 8px 0 0;
    color: var(--red);
    font-size: 13px;
  }
</style>
