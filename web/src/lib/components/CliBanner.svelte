<script lang="ts">
  import { untrack } from 'svelte'
  import { app, type Dev } from '../state.svelte'
  import { collectCliIssues } from '../composer'
  import { kindLabel } from '../sessions'
  import type { CLIStatus } from '../types'
  import AgentIcon from './AgentIcon.svelte'
  import Icon from './Icon.svelte'

  // Quiet CLI onboarding & version health banner (v0.32.0, ADR 0040).
  // In Home (default): renders nothing once all installed CLIs are connected
  // and up to date. In Settings (showAll): shows every installed CLI with
  // 1-click Connect / Reconnect and Refresh.
  let {
    dev,
    showAll = false,
  }: {
    dev: Dev | undefined
    showAll?: boolean
  } = $props()

  let statuses = $state<CLIStatus[]>([])
  let loaded = $state(false)
  let busy = $state(false)
  let error = $state('')
  let copied = $state('')

  const installed = $derived(statuses.filter((s) => s.installed))
  const issues = $derived(collectCliIssues(statuses))

  async function load(refresh = false) {
    const d = dev
    if (!d || d.online === false) {
      statuses = []
      loaded = false
      return
    }
    try {
      const list = await d.api.cliStatus(refresh)
      if (dev === d) {
        statuses = list
        loaded = true
        error = ''
      }
    } catch (e) {
      if (dev === d && showAll) {
        error = e instanceof Error ? e.message : String(e)
      }
    }
  }

  $effect(() => {
    const d = dev
    const online = d?.online
    void app.wake
    if (!d || online === false) {
      statuses = []
      loaded = false
      return
    }
    untrack(() => {
      void load(false)
    })
  })

  async function connect(agents?: string[]) {
    const d = dev
    if (!d || busy || d.online === false) return
    busy = true
    error = ''
    try {
      const list = await d.api.connectCLI(agents)
      if (dev === d) {
        statuses = list
        loaded = true
      }
      await app.refreshDev(d)
      const firstErr = list.find((s) => s.error)?.error
      if (firstErr) {
        error = firstErr
      } else {
        app.notify('CLI hooks and MCP connected', 'happy')
      }
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      busy = false
    }
  }

  async function copyHint(hint: string) {
    try {
      await navigator.clipboard.writeText(hint)
      copied = hint
      setTimeout(() => {
        if (copied === hint) copied = ''
      }, 1800)
    } catch {
      /* ignore clipboard denial */
    }
  }

  function statusSummary(st: CLIStatus): string {
    const parts: string[] = []
    if (st.hooks_supported) {
      parts.push(st.hooks_connected ? 'hooks connected' : 'hooks missing')
    }
    parts.push(st.mcp_connected ? 'MCP connected' : 'MCP missing')
    return parts.join(', ')
  }
</script>

{#if showAll && dev}
  <section class="cli-section">
    <div class="sec-head">
      <h3 class="label">Installed CLIs</h3>
      <div class="sec-actions">
        <button
          type="button"
          class="btn icon"
          title="Re-check installed CLIs"
          disabled={busy || dev.online === false}
          onclick={() => load(true)}
        >
          <Icon name="refresh-cw" size={14} />
        </button>
        {#if installed.length > 0}
          <button
            type="button"
            class="btn"
            disabled={busy || dev.online === false}
            onclick={() => connect()}
          >
            {busy ? 'Connecting…' : issues.some((i) => i.kind === 'connect') ? 'Connect all' : 'Reconnect'}
          </button>
        {/if}
      </div>
    </div>

    {#if !loaded && dev.online !== false}
      <p class="muted small">Checking installed CLIs…</p>
    {:else if installed.length === 0}
      <p class="muted small">No supported agent CLIs detected on this device yet.</p>
    {:else}
      <div class="cli-rows">
        {#each installed as st (st.agent)}
          {@const needsConnect = !st.mcp_connected || (st.hooks_supported && !st.hooks_connected)}
          <div class="cli-row">
            <AgentIcon kind={st.agent} size={16} />
            <div class="cli-main">
              <div class="cli-title">
                <span>{kindLabel[st.agent] ?? st.agent}</span>
                {#if st.version}<span class="muted small mono">{st.version}</span>{/if}
              </div>
              <span class="small" class:warn={needsConnect} class:muted={!needsConnect}>
                {statusSummary(st)}
              </span>
              {#if st.outdated_warning}
                <div class="outdated-row">
                  <span class="warn small">{st.outdated_warning}</span>
                  {#if st.update_hint}
                    <code class="hint mono">{st.update_hint}</code>
                    <button type="button" class="copy-btn" onclick={() => copyHint(st.update_hint!)}>
                      <Icon name={copied === st.update_hint ? 'check' : 'copy'} size={12} />
                      <span>{copied === st.update_hint ? 'Copied' : 'Copy'}</span>
                    </button>
                  {/if}
                </div>
              {/if}
              {#if st.error}<span class="error small">{st.error}</span>{/if}
            </div>
            {#if needsConnect}
              <button
                type="button"
                class="btn"
                disabled={busy || dev.online === false}
                onclick={() => connect([st.agent])}
              >
                {busy ? 'Connecting…' : `Connect ${kindLabel[st.agent] ?? st.agent}`}
              </button>
            {/if}
          </div>
        {/each}
      </div>
    {/if}
    {#if error}<p class="error small">{error}</p>{/if}
  </section>
{:else if issues.length > 0}
  <div class="cli-banner" role="status">
    {#each issues as issue, idx (`${issue.kind}-${idx}`)}
      <div class="banner-row">
        <span class="banner-icon" class:warn={issue.kind === 'outdated'}>
          <Icon name={issue.kind === 'outdated' ? 'triangle-alert' : 'wrench'} size={14} />
        </span>
        <span class="banner-text">{issue.message}</span>
        {#if issue.kind === 'connect' && issue.actionLabel}
          <button
            type="button"
            class="btn banner-btn"
            disabled={busy || !dev || dev.online === false}
            onclick={() => connect(issue.agents.map((a) => a.agent))}
          >
            {busy ? 'Connecting…' : issue.actionLabel}
          </button>
        {:else if issue.updateHint}
          <code class="hint mono">{issue.updateHint}</code>
          <button type="button" class="copy-btn" onclick={() => copyHint(issue.updateHint!)}>
            <Icon name={copied === issue.updateHint ? 'check' : 'copy'} size={12} />
            <span>{copied === issue.updateHint ? 'Copied' : 'Copy'}</span>
          </button>
        {/if}
      </div>
    {/each}
    {#if error}<p class="error small">{error}</p>{/if}
  </div>
{/if}

<style>
  .cli-banner {
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 9px 12px;
    border: 1px solid var(--line);
    border-radius: 6px;
    background: var(--bg-raise);
  }
  .banner-row {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 8px;
    font-size: 13px;
    color: var(--fg);
  }
  .banner-icon {
    display: inline-flex;
    color: var(--fg-soft);
    flex: none;
  }
  .banner-icon.warn {
    color: var(--amber);
  }
  .banner-text {
    flex: 1;
    min-width: 180px;
  }
  .banner-btn {
    height: 30px;
    padding: 0 12px;
    font-size: 12.5px;
    flex: none;
  }
  .cli-section {
    padding: 18px 0;
    border-top: 1px solid var(--line);
  }
  .sec-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    margin-bottom: 10px;
  }
  h3 {
    margin: 0;
    font-weight: 500;
  }
  .sec-actions {
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }
  .cli-rows {
    display: flex;
    flex-direction: column;
  }
  .cli-row {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 8px 0;
    border-top: 1px solid var(--line);
  }
  .cli-row:first-child {
    border-top: 0;
    padding-top: 2px;
  }
  .cli-main {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .cli-title {
    display: flex;
    align-items: baseline;
    flex-wrap: wrap;
    gap: 8px;
    font-size: 13.5px;
    font-weight: 600;
  }
  .outdated-row {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px;
    margin-top: 2px;
  }
  .hint {
    padding: 1px 6px;
    border-radius: 4px;
    background: var(--bg-hover);
    font-size: 12px;
    color: var(--fg);
  }
  .copy-btn {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    height: 26px;
    padding: 0 8px;
    border: 1px solid var(--line);
    border-radius: 4px;
    background: var(--bg);
    color: var(--fg-soft);
    font-size: 12px;
  }
  .copy-btn:hover {
    background: var(--bg-hover);
    color: var(--fg);
  }
  .warn {
    color: var(--amber);
  }
  .small {
    font-size: 12px;
  }
  .error {
    margin: 4px 0 0;
    color: var(--red);
  }
</style>
