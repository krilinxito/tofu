<script lang="ts">
  import { app, type Dev } from '../state.svelte'
  import type { DeviceResources as ResourcesData } from '../types'
  import Icon from './Icon.svelte'

  // Live CPU / RAM / GPU resource pills for a paired device, plus a Wake-on-LAN
  // button when the device is offline and another online device can broadcast
  // the LAN magic packet (ADR 0027).
  let { dev, compact = false, showWol = false }: {
    dev: Dev
    compact?: boolean
    showWol?: boolean
  } = $props()

  let res = $state<ResourcesData | null>(null)
  let cachedMac = $state('')
  let waking = $state(false)

  const macKey = (url: string) => `tofu.mac.${url}`

  function readMac(url: string): string {
    try {
      return localStorage.getItem(macKey(url)) ?? ''
    } catch {
      return ''
    }
  }

  function writeMac(url: string, mac: string) {
    cachedMac = mac
    try {
      localStorage.setItem(macKey(url), mac)
    } catch {
      /* storage unavailable */
    }
  }

  $effect(() => {
    const d = dev
    cachedMac = readMac(d.url)
    if (d.online === false) {
      res = null
      return
    }
    let alive = true
    let ctl: AbortController | null = null

    const load = async () => {
      ctl?.abort()
      ctl = new AbortController()
      try {
        const data = await d.api.resources(ctl.signal)
        if (!alive) return
        res = data
        const mac = data.macs?.[0]
        if (mac) writeMac(d.url, mac)
      } catch {
        /* transient or aborted */
      }
    }

    load()
    const timer = window.setInterval(() => {
      if (!app.hidden) load()
    }, 10_000)
    return () => {
      alive = false
      ctl?.abort()
      clearInterval(timer)
    }
  })

  function fmtMem(usedMB: number, totalMB: number): string {
    if (totalMB <= 0) return ''
    if (totalMB < 1024) return `${Math.round(usedMB)}/${Math.round(totalMB)}M`
    const fmt = (gb: number) => (gb >= 10 ? String(Math.round(gb)) : gb.toFixed(1).replace(/\.0$/, ''))
    return `${fmt(usedMB / 1024)}/${fmt(totalMB / 1024)}G`
  }

  const ramGB = $derived(res ? fmtMem(res.ram_used_mb, res.ram_total_mb) : '')
  const awakeDev = $derived(app.devices.find((d) => d.url !== dev.url && d.online === true))
  const canWol = $derived(dev.online === false && showWol && !!cachedMac && !!awakeDev)

  async function wake() {
    if (!awakeDev || !cachedMac || waking) return
    waking = true
    try {
      await awakeDev.api.sendWOL(cachedMac)
      app.notify(`Wake packet sent to ${dev.name || cachedMac} via ${awakeDev.name}`, 'wink')
    } catch (e) {
      app.notify(e instanceof Error ? e.message : String(e), 'grumpy')
    } finally {
      waking = false
    }
  }
</script>

{#if dev.online !== false && res}
  <div class="res" class:compact>
    <span class="pill mono" title="CPU utilisation">CPU {Math.round(res.cpu_pct)}%</span>
    {#if ramGB}
      <span class="pill mono" title="Memory used / total">RAM {ramGB}</span>
    {/if}
    {#each res.gpus ?? [] as g, i (g.name + ':' + i)}
      {@const vram = fmtMem(g.mem_used_mb, g.mem_total_mb)}
      <span class="pill mono" title={g.name}>
        GPU {Math.round(g.util_pct)}%{#if vram} · {vram}{/if}
      </span>
    {/each}
  </div>
{:else if canWol}
  <div class="res" class:compact>
    <button
      class="wol"
      type="button"
      disabled={waking}
      title="Send Wake-on-LAN packet to {cachedMac} via {awakeDev?.name}"
      onclick={wake}
    >
      <Icon name="zap" size={compact ? 12 : 13} />
      <span>{waking ? 'Waking…' : 'Wake (WoL)'}</span>
    </button>
  </div>
{/if}

<style>
  .res {
    display: inline-flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 5px;
  }
  .pill {
    display: inline-flex;
    align-items: center;
    padding: 2px 7px;
    border-radius: 4px;
    border: 1px solid var(--line);
    background: var(--bg-raise);
    color: var(--fg-soft);
    font-size: 11.5px;
    line-height: 1.35;
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  .compact .pill {
    padding: 1px 6px;
    font-size: 10.5px;
  }
  .wol {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    padding: 2px 9px;
    border: 1px solid var(--ink);
    border-bottom: 2px solid var(--ink);
    border-radius: 5px;
    background: var(--bg-raise);
    color: var(--fg);
    font-size: 12px;
    font-weight: 650;
    line-height: 1.4;
    white-space: nowrap;
    transition: background 0.12s, transform 0.12s;
  }
  .compact .wol {
    padding: 1px 8px;
    font-size: 11px;
  }
  .wol:hover:not(:disabled) {
    background: var(--bg-hover);
  }
  .wol:disabled {
    opacity: 0.5;
    cursor: default;
  }
</style>
