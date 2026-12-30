<script lang="ts">
  import Loading from './Loading.svelte'
  // Notifications (PWA Web Push primary + optional ntfy legacy) and power/teams
  // settings of one device (DESIGN §14, §15.3, ADR 0031).
  import { dialog } from '../dialog.svelte'
  import { app } from '../state.svelte'
  import { subscribeLink } from '../alerts'
  import type { Daemon } from '../api'
  import type { DeviceSettings, MCPAgentStatus, SettingsPatch } from '../types'
  import { kindLabel } from '../sessions'
  import { parsePct } from '../usage'
  import Icon from './Icon.svelte'
  import Switch from './Switch.svelte'
  import { onPhone } from '../native'

  let url = $state(app.devices[0]?.url ?? '')
  const dev = $derived(app.dev(url) ?? app.devices[0])
  const api = $derived(dev?.api)

  let s = $state<DeviceSettings | null>(null)
  let phones = $state<{ id: string; name: string }[] | null>(null)
  let mcpAgents = $state<MCPAgentStatus[] | null>(null)
  let mcpBusy = $state(false)
  let mcpErr = $state('')
  let error = $state('')
  let busy = $state(false)
  let sent = $state(false)
  let copied = $state(false)
  let server = $state('')
  let topic = $state('')
  let from: Daemon | undefined // the device `s` belongs to

  const android = /Android/i.test(navigator.userAgent)
  const host = $derived(s ? safeHost(s.notify.url) : '')
  const edited = $derived(!!s && (server.trim() !== s.notify.url || topic.trim() !== s.notify.topic))
  const canTest = $derived(!!s && ((phones?.length ?? 0) > 0 || (s.notify.on && !!s.notify.topic)))

  async function reconnectMCP() {
    if (!api || mcpBusy) return
    mcpBusy = true
    mcpErr = ''
    try {
      const list = await api.reconnectMCP()
      mcpAgents = list
      const ok = list.filter((m) => m.connected).length
      app.notify(`Tofu MCP verified (${ok}/${list.length} CLI${list.length === 1 ? '' : 's'})`, 'happy')
    } catch (e) {
      mcpErr = e instanceof Error ? e.message : String(e)
    } finally {
      mcpBusy = false
    }
  }

  function safeHost(u: string) {
    try {
      return new URL(u).host
    } catch {
      return u
    }
  }

  function show(x: DeviceSettings) {
    s = x
    server = x.notify.url
    topic = x.notify.topic
    if (dev) app.setAutoRemoteDispatch(dev.url, !!x.teams?.auto_remote_dispatch)
  }

  $effect(() => {
    const a = api
    void app.wake
    if (!a) return
    let live = true
    if (a !== from) {
      s = null
      phones = null
      mcpAgents = null
    }
    from = a
    a.mcpStatus()
      .then((list) => live && (mcpAgents = list))
      .catch(() => live && (mcpAgents = []))
    a.settings()
      // Coming back from copying a topic elsewhere must not lose the edit.
      .then((x) => live && !edited && show(x))
      .catch(() => live && (s = null))
    a.phones()
      .then((list) => {
        if (live) phones = list
      })
      .catch(() => {
        if (live) phones = []
      })
    return () => {
      live = false
    }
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

  type BudgetKey = 'warn_pct' | 'stop_pct' | 'week_warn_pct' | 'week_stop_pct' | 'account_week_stop_pct' | 'sub_warn_pct'
  function budgetField(key: BudgetKey, e: Event) {
    const el = e.currentTarget as HTMLInputElement
    const v = parsePct(el.value)
    const current = s?.budget?.[key] ?? 0
    if (v === null) {
      el.value = String(current)
      return
    }
    if (v !== current) change({ budget: { [key]: v } })
  }

  const test = () =>
    act(async () => {
      await api!.testNotify()
      sent = true
      setTimeout(() => (sent = false), 4000)
    })

  async function removePhone(p: { id: string; name: string }) {
    if (!api) return
    const ok = await dialog.confirm({
      title: `Remove ${p.name || 'this phone'}?`,
      body: `${dev?.name || 'This device'} will stop pushing notifications to it.`,
      ok: 'Remove',
      danger: true,
    })
    if (!ok) return
    await act(async () => {
      await api.removePhone(p.id)
      phones = (phones ?? []).filter((x) => x.id !== p.id)
    })
  }

  async function copy() {
    if (!s) return
    try {
      await navigator.clipboard.writeText(s.notify.topic)
      copied = true
      setTimeout(() => (copied = false), 1500)
    } catch {
      error = 'Could not copy automatically — select the topic text manually.'
    }
  }
</script>

{#if dev}
  <section>
    <h3 class="label">Notifications</h3>
    {#if app.devices.length > 1}
      <div class="seg">
        {#each app.devices as d (d.url)}
          <button class:sel={d.url === dev.url} onclick={() => (url = d.url)}>{d.name || d.url}</button>
        {/each}
      </div>
    {/if}
    {#if s}
      <div class="push-box">
        <div class="push-head">
          <span class="push-title">Phone Push (PWA · encrypted)</span>
          {#if phones?.length}
            <span class="hanko mono">{phones.length} subscribed</span>
          {/if}
        </div>
        {#if phones === null}
          <p class="hint">Checking subscribed phones…</p>
        {:else if phones.length > 0}
          <p class="hint">
            Pushes when an agent needs input, hits an error, or finishes{s.notify.idle_after_minutes > 0 ? ` after ${s.notify.idle_after_minutes}+ min` : ''}. Quiet while you’re active in Tofu.
          </p>
          <div class="phone-list">
            {#each phones as p (p.id)}
              <div class="phone-row">
                <Icon name="smartphone" size={14} />
                <span class="phone-name">{p.name || 'Phone (PWA)'}</span>
                <button class="btn icon danger" title="Remove phone" disabled={busy} onclick={() => removePhone(p)}>
                  <Icon name="x" size={14} />
                </button>
              </div>
            {/each}
          </div>
        {:else}
          <p class="hint">
            {#if onPhone}
              Turn on <strong>This phone</strong> above to receive encrypted push notifications.
            {:else}
              No phone subscribed to {dev.name || 'this device'} yet. Open Tofu on your phone via <strong>Pair another device</strong> above and enable Web Push — no ntfy or APK required.
            {/if}
          </p>
        {/if}
        {#if canTest}
          <div class="test-row">
            <button class="btn outline" disabled={busy} onclick={test}>
              <Icon name="zap" size={13} />{sent ? 'Test sent' : 'Send test notification'}
            </button>
          </div>
        {/if}
      </div>

      <details class="ntfy-details" open={s.notify.on}>
        <summary>External ntfy server (optional / legacy)</summary>
        <div class="ntfy-body">
          <Switch on={s.notify.on} label="Also forward alerts through ntfy" {busy} onchange={(on) => change({ notify: { on } })}>
            Only needed if you prefer a self-hosted or public ntfy server instead of built-in PWA Web Push.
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
            </ol>
            <Switch on={s.notify.details} label="Show session names in ntfy" {busy} onchange={(details) => change({ notify: { details } })}>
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
        </div>
      </details>

      {#if error || s.status.notify_error}<p class="error">{error || s.status.notify_error}</p>{/if}
    {:else}
      {#if dev.online === false}<p class="hint">{dev.name} is unreachable.</p>{:else}<Loading />{/if}
    {/if}
  </section>

  {#if s}
    <section>
      <h3 class="label">Default agent limits</h3>
      <p class="hint">Applies to every agent without custom caps, as a percent of your subscription window. 0 turns a limit off.</p>
      <div class="budget-grid">
        <div class="budget-col">
          <div class="budget-title">5-hour window</div>
          <label class="budget-row">
            <span>Warn at</span>
            <span class="pct-input"><input class="field" inputmode="decimal" disabled={busy} value={s.budget.warn_pct ?? 0} onchange={(e) => budgetField('warn_pct', e)} /> %</span>
          </label>
          <label class="budget-row">
            <span>Stop at</span>
            <span class="pct-input"><input class="field" inputmode="decimal" disabled={busy} value={s.budget.stop_pct ?? 0} onchange={(e) => budgetField('stop_pct', e)} /> %</span>
          </label>
        </div>
        <div class="budget-col">
          <div class="budget-title">Weekly window</div>
          <label class="budget-row">
            <span>Warn at</span>
            <span class="pct-input"><input class="field" inputmode="decimal" disabled={busy} value={s.budget.week_warn_pct ?? 0} onchange={(e) => budgetField('week_warn_pct', e)} /> %</span>
          </label>
          <label class="budget-row">
            <span>Stop at</span>
            <span class="pct-input"><input class="field" inputmode="decimal" disabled={busy} value={s.budget.week_stop_pct ?? 0} onchange={(e) => budgetField('week_stop_pct', e)} /> %</span>
          </label>
          <label class="budget-row">
            <span>Stop all when the account is at</span>
            <span class="pct-input"><input class="field" inputmode="decimal" disabled={busy} value={s.budget.account_week_stop_pct ?? 0} onchange={(e) => budgetField('account_week_stop_pct', e)} /> %</span>
          </label>
        </div>
      </div>
      <label class="budget-row sub-budget">
        <span>Subagent warn at</span>
        <span class="pct-input"><input class="field" inputmode="decimal" disabled={busy} value={s.budget.sub_warn_pct ?? 0} onchange={(e) => budgetField('sub_warn_pct', e)} /> %</span>
      </label>
    </section>

    <section>
      <h3 class="label">Power</h3>
      <Switch on={s.power.keep_awake} label="Keep {dev.name || 'this device'} awake while agents work" {busy} onchange={(keep_awake) => change({ power: { keep_awake } })}>
        {#if s.status.awake}Awake now for your agents. {/if}Closing the lid still follows the system’s own setting.
      </Switch>
      {#if s.status.awake_error}<p class="error">{s.status.awake_error}</p>{/if}
    </section>

    <section>
      <h3 class="label">Workspace &amp; Teams</h3>
      <Switch
        on={s.auto_trust_projects !== false}
        label="Auto-trust registered Tofu projects"
        {busy}
        onchange={(auto_trust_projects) => change({ auto_trust_projects })}
      >
        Automatically confirms the “Do you trust this folder?” startup screen for projects registered in Tofu and their <code>.tofu/worktrees/</code> folders. Never auto-approves tool or command permissions.
      </Switch>
      <div class="sw-gap"></div>
      <Switch
        on={!!s.teams?.auto_start}
        label="Auto-start temporary teams from skills"
        {busy}
        onchange={(auto_start) => change({ teams: { auto_start } })}
      >
        When off, a solo agent calling <code>tofu team start</code> asks for your approval before activating a saved blueprint. Tasks for Claude roles still ask for approval.
      </Switch>
      <div class="sw-gap"></div>
      <Switch
        on={!!s.teams?.auto_remote_dispatch}
        label="Auto-dispatch remote team tasks over Tailscale"
        {busy}
        onchange={(auto_remote_dispatch) => change({ teams: { auto_remote_dispatch } })}
      >
        When on, remote handoffs targeting an online paired device start and sync their replies back automatically while this app is open. Device tokens remain strictly on your client.
      </Switch>

      <div class="retention-block">
        <div class="ret-row">
          <div class="ret-info">
            <div class="ret-title">Session history retention</div>
            <div class="muted small">Ended sessions kept in SQLite for search and efficiency audits.</div>
          </div>
          <select
            class="field ret-sel"
            disabled={busy}
            value={String(s.sessions_retention_days ?? 180)}
            onchange={(e) => change({ sessions_retention_days: Number(e.currentTarget.value) })}
          >
            <option value="30">30 days</option>
            <option value="90">90 days</option>
            <option value="180">180 days (default)</option>
            <option value="365">365 days</option>
            <option value="0">Forever</option>
          </select>
        </div>
        <div class="ret-row">
          <div class="ret-info">
            <div class="ret-title">Attachments retention</div>
            <div class="muted small">Uploads in <code>.tofu/attachments/</code> pruned separately from chat history.</div>
          </div>
          <select
            class="field ret-sel"
            disabled={busy}
            value={String(s.attachments_retention_days ?? 30)}
            onchange={(e) => change({ attachments_retention_days: Number(e.currentTarget.value) })}
          >
            <option value="7">7 days</option>
            <option value="14">14 days</option>
            <option value="30">30 days (default)</option>
            <option value="90">90 days</option>
            <option value="0">Forever</option>
          </select>
        </div>
      </div>

      <div class="mcp-card">
        <div class="mcp-head">
          <div>
            <div class="mcp-title">Tofu MCP Server</div>
            <div class="muted small">Exposes <code>mem_*</code>, <code>spec_read</code>, <code>task_*</code> and <code>team_*</code> natively to installed CLIs.</div>
          </div>
          <button class="btn" disabled={mcpBusy || dev?.online === false} onclick={reconnectMCP}>
            <Icon name="refresh-cw" size={13} />{mcpBusy ? 'Checking…' : 'Reconnect MCP'}
          </button>
        </div>
        {#if mcpAgents && mcpAgents.length > 0}
          <div class="mcp-list">
            {#each mcpAgents as m (m.agent)}
              <span class="mcp-stamp" class:ok={m.connected} title={m.error || (m.connected ? 'Registered' : 'Not registered')}>
                <Icon name={m.connected ? 'check' : 'x'} size={12} />
                {kindLabel[m.agent] ?? m.agent}: {m.connected ? 'Connected' : 'Not registered'}
              </span>
            {/each}
          </div>
        {:else if mcpAgents !== null}
          <p class="muted small">No supported agent CLIs detected in PATH.</p>
        {/if}
        {#if mcpErr}<p class="error">{mcpErr}</p>{/if}
      </div>
    </section>
  {/if}
{/if}

<style>
  section {
    padding: 18px 0;
    border-top: 1px solid var(--line);
  }
  .sw-gap {
    height: 12px;
  }
  .budget-grid {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 16px;
    margin-top: 10px;
  }
  .budget-col {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .budget-title {
    font-size: 12.5px;
    font-weight: 650;
    color: var(--fg);
  }
  .budget-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    font-size: 13px;
    color: var(--fg-soft);
  }
  .sub-budget {
    margin-top: 10px;
    max-width: calc(50% - 8px);
  }
  .pct-input {
    display: inline-flex;
    align-items: center;
    gap: 5px;
  }
  .pct-input input {
    width: 64px;
    height: 30px;
    text-align: right;
    font-variant-numeric: tabular-nums;
  }
  @media (max-width: 520px) {
    .budget-grid {
      grid-template-columns: 1fr;
    }
    .sub-budget {
      max-width: none;
    }
  }
  .retention-block {
    margin-top: 16px;
    padding-top: 12px;
    border-top: 1px solid var(--line);
    display: flex;
    flex-direction: column;
    gap: 10px;
  }
  .ret-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
  }
  .ret-info {
    min-width: 0;
  }
  .ret-title {
    font-size: 13.5px;
    font-weight: 650;
    color: var(--fg);
  }
  .ret-sel {
    width: auto;
    min-width: 152px;
    height: 32px;
    flex: none;
  }
  .mcp-card {
    margin-top: 16px;
    padding: 12px;
    border: 1px solid var(--line);
    border-radius: 6px;
    background: var(--bg-side);
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .mcp-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    flex-wrap: wrap;
  }
  .mcp-title {
    font-size: 13.5px;
    font-weight: 700;
    color: var(--fg);
  }
  .mcp-list {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
  }
  .mcp-stamp {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    padding: 3px 8px;
    border-radius: 4px;
    border: 1px solid color-mix(in srgb, var(--amber) 45%, var(--line));
    border-bottom: 2px solid var(--amber);
    background: color-mix(in srgb, var(--amber) 9%, var(--bg-raise));
    color: var(--amber);
    font-size: 11.5px;
    font-weight: 700;
  }
  .mcp-stamp.ok {
    border-color: color-mix(in srgb, var(--green) 45%, var(--line));
    border-bottom-color: var(--green);
    background: color-mix(in srgb, var(--green) 9%, var(--bg-raise));
    color: var(--green);
  }
  h3 {
    margin: 0 0 10px;
    font-weight: 500;
  }
  .push-box {
    display: flex;
    flex-direction: column;
    gap: 8px;
    margin-bottom: 12px;
  }
  .push-head {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .push-title {
    font-size: 13.5px;
    font-weight: 600;
    color: var(--fg);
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
  .phone-list {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .phone-row {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 5px 8px;
    border-radius: 6px;
    border: 1px solid var(--line);
    background: var(--bg-raise);
    font-size: 13px;
  }
  .phone-name {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .test-row {
    display: flex;
    gap: 8px;
    margin-top: 2px;
  }
  .ntfy-details {
    margin-top: 8px;
    padding-top: 8px;
    border-top: 1px dashed var(--line);
  }
  .ntfy-body {
    padding-top: 8px;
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
    border-radius: 5px;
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
    font-size: 12.5px;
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
