<script lang="ts">
  import { app } from '../state.svelte'
  import AgentIcon from './AgentIcon.svelte'
  import type { AgentRuntime, RuntimeSettings } from '../types'

  let url = $state(app.devices[0]?.url ?? '')
  const dev = $derived(app.dev(url) ?? app.devices[0])
  const api = $derived(dev?.api)

  let runtime = $state<RuntimeSettings | null>(null)
  let busy = $state<string>('')
  let error = $state('')

  const AGENTS: { key: keyof RuntimeSettings; label: string }[] = [
    { key: 'agy', label: 'Antigravity' },
    { key: 'opencode', label: 'OpenCode' },
    { key: 'codex', label: 'Codex' },
  ]

  $effect(() => {
    const a = api
    void app.wake
    if (!a) return
    let live = true
    error = ''
    a.settings()
      .then((res) => {
        if (!live) return
        runtime = res.runtime ?? { agy: 'acp', opencode: 'acp', codex: 'acp' }
      })
      .catch((e) => {
        if (live) error = e instanceof Error ? e.message : String(e)
      })
    return () => {
      live = false
    }
  })

  async function pick(key: keyof RuntimeSettings, value: AgentRuntime) {
    if (!api || !runtime || runtime[key] === value || busy) return
    const prev = runtime[key]
    runtime = { ...runtime, [key]: value }
    busy = key
    error = ''
    try {
      const res = await api.changeSettings({ runtime: { [key]: value } })
      runtime = res.runtime ?? runtime
    } catch (e) {
      runtime = { ...runtime, [key]: prev }
      error = e instanceof Error ? e.message : String(e)
    } finally {
      busy = ''
    }
  }
</script>

{#if dev && runtime}
  <section>
    <div class="head">
      <h3 class="label">Agent runtime</h3>
      {#if app.devices.length > 1}
        <select class="dev-pick" aria-label="Device" bind:value={url}>
          {#each app.devices as d (d.url)}
            <option value={d.url}>{d.name || d.url}</option>
          {/each}
        </select>
      {/if}
    </div>
    <p class="muted note">ACP runs sessions over structured JSON-RPC with instant swarms and falls back to terminal if unsupported. Claude Code always uses terminal.</p>

    <div class="rows">
      {#each AGENTS as ag (ag.key)}
        <div class="row">
          <span class="agent-name">
            <AgentIcon kind={ag.key} size={15} />
            <span>{ag.label}</span>
          </span>
          <div class="seg">
            <button
              type="button"
              class:sel={runtime[ag.key] === 'acp'}
              disabled={busy === ag.key}
              onclick={() => pick(ag.key, 'acp')}
            >
              ACP
            </button>
            <button
              type="button"
              class:sel={runtime[ag.key] === 'pty'}
              disabled={busy === ag.key}
              onclick={() => pick(ag.key, 'pty')}
            >
              Terminal
            </button>
          </div>
        </div>
      {/each}
    </div>

    {#if error}<p class="error">{error}</p>{/if}
  </section>
{/if}

<style>
  section {
    padding: 18px 0;
    border-top: 1px solid var(--line);
  }
  .head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    margin-bottom: 6px;
  }
  h3 {
    margin: 0;
    font-weight: 500;
  }
  .dev-pick {
    font-size: 12.5px;
    padding: 3px 8px;
    border: 1px solid var(--line);
    border-radius: var(--radius);
    background: var(--bg);
    color: var(--fg);
  }
  .note {
    margin: 0 0 12px;
    font-size: 12.5px;
    line-height: 1.45;
  }
  .rows {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: 10px 12px;
    padding: 4px 0;
  }
  .agent-name {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    font-size: 13.5px;
  }
  .error {
    color: var(--red);
    font-size: 12.5px;
    margin: 8px 0 0;
  }
</style>
