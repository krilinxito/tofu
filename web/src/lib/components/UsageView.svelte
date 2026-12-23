<script lang="ts">
  import Loading from './Loading.svelte'
  import { app, type Dev } from '../state.svelte'
  import { ago, kindLabel } from '../sessions'
  import type { QuotaWindow, UsageReport } from '../types'
  import { fill, level, parsePct, pct, poolName, resetsIn, tokenCount } from '../usage'
  import AgentIcon from './AgentIcon.svelte'
  import Cat from './Cat.svelte'
  import Icon from './Icon.svelte'

  // The account's windows, what each running task used of them, and what
  // past tasks cost: for deciding how much the next ones get (DESIGN §18).
  let reports = $state<Record<string, UsageReport | string>>({})
  const devs = $derived(app.devices.filter((d) => d.online !== false))

  async function load(d: Dev) {
    try {
      reports[d.url] = await d.api.usage()
    } catch (e) {
      reports[d.url] = e instanceof Error ? e.message : String(e)
    }
  }
  $effect(() => {
    const list = devs
    for (const d of list) load(d)
    const t = setInterval(() => {
      if (!app.hidden) list.forEach(load)
    }, 10_000)
    return () => clearInterval(t)
  })

  // One row per pool: its 5-hour window and its week.
  function pools(ws: QuotaWindow[]) {
    const out: { pool: string; five?: QuotaWindow; week?: QuotaWindow }[] = []
    for (const w of ws) {
      let p = out.find((x) => x.pool === w.Pool)
      if (!p) out.push((p = { pool: w.Pool }))
      if (w.Window === '5h') p.five = w
      else if (w.Window === 'week') p.week = w
    }
    return out
  }

  async function setDefault(d: Dev, key: 'warn_pct' | 'stop_pct' | 'sub_warn_pct', e: Event) {
    const el = e.currentTarget as HTMLInputElement
    const v = parsePct(el.value)
    const r = reports[d.url]
    if (v === null || typeof r === 'string') {
      if (typeof r !== 'string') el.value = String(r.budget[key])
      return
    }
    try {
      await d.api.changeSettings({ budget: { [key]: v } })
      app.notify('Default budget saved', 'happy')
      load(d)
    } catch (err) {
      app.notify(err instanceof Error ? err.message : String(err), 'grumpy')
    }
  }
  const minutes = (s: number) => (s >= 3600 ? `${Math.floor(s / 3600)}h ${Math.round((s % 3600) / 60)}m` : `${Math.max(1, Math.round(s / 60))}m`)
</script>

<div class="usage scroll">
  <header>
    {#if app.narrow}
      <button class="btn icon" title="Back" onclick={() => (app.route = { name: 'home' })}>
        <Icon name="arrow-left" size={18} />
      </button>
    {/if}
    <h2 class="title">Usage</h2>
  </header>

  <div class="content">
    {#each devs as d (d.url)}
      {@const r = reports[d.url]}
      {#if devs.length > 1}<h3 class="device">{d.name}</h3>{/if}
      {#if r === undefined}
        <Loading />
      {:else if typeof r === 'string'}
        <p class="error">{r}</p>
      {:else}
        <section>
          <h3 class="label">Your subscriptions</h3>
          {#each pools(r.windows) as p (p.pool)}
            <div class="pool">
              <span class="pool-name">{poolName[p.pool] ?? p.pool}</span>
              {#each [['5 hours', p.five], ['Week', p.week]] as const as [label, w] (label)}
                {#if w}
                  <div class="win">
                    <span class="muted small">{label}</span>
                    <div class="bar"><span style:width="{Math.min(100, w.Used)}%" class:hot={w.Used >= 80}></span></div>
                    <span class="num">{Math.round(w.Used)} %</span>
                    <span class="muted small reset">
                      {[resetsIn(w) ? `resets ${resetsIn(w)}` : '', w.at ? `reported ${ago(w.at)}` : ''].filter(Boolean).join(' · ')}
                    </span>
                  </div>
                {/if}
              {/each}
            </div>
          {:else}
            <p class="muted small">Nothing yet: agents report it while they work.</p>
          {/each}
        </section>

        <section>
          <h3 class="label">Running now</h3>
          {#each r.running.filter((t) => t.agent.kind !== 'shell') as t (t.agent.id)}
            {@const a = t.agent}
            <button class="task" onclick={() => (app.route = { name: 'session', device: d.url, id: t.session })}>
              <span class="main">
                <span class="name">{t.title || 'Untitled'}</span>
                <span class="muted small sub-line"><AgentIcon kind={a.kind} size={13} /> {kindLabel[a.kind] ?? a.kind} · {t.project}{a.worktree ? ` · ${a.worktree}` : ''}</span>
              </span>
              <span class="meter {level(a)}">
                <span class="bar"><span style:width="{fill(a.usage.share_5h, a.budget) * 100}%"></span></span>
                <span class="num">≈ {pct(a.usage.share_5h)}</span>
              </span>
              <span class="muted small tokens">{tokenCount(a.usage.tokens)}</span>
            </button>
          {:else}
            <div class="none"><Cat mood="thinking" size={56} /><span class="muted small">No agents working</span></div>
          {/each}
        </section>

        {#if r.past.length}
          <section>
            <h3 class="label">Done in the last 30 days</h3>
            <p class="muted small hint">What similar tasks took, to size the budget of the next ones.</p>
            <table>
              <tbody>
                {#each r.past as p (p.agent)}
                  <tr>
                    <td class="name">{p.task || 'Untitled'}<span class="muted small"> · {p.project}</span></td>
                    <td class="num">≈ {pct(p.share_5h)}</td>
                    <td class="muted small">{tokenCount(p.tokens)}</td>
                    <td class="muted small">{minutes(p.ended_at - p.started_at)}{p.subagents ? ` · ${p.subagents} sub` : ''}</td>
                    <td class="muted small">{p.stopped ? 'stopped' : ago(p.ended_at)}</td>
                  </tr>
                {/each}
              </tbody>
            </table>
          </section>
        {/if}

        <section>
          <h3 class="label">Default budget</h3>
          <p class="muted small hint">For every agent without its own, in % of the 5-hour window. 0 turns one off.</p>
          <div class="fields">
            <label>Warn me at <input class="field" inputmode="decimal" value={r.budget.warn_pct} onchange={(e) => setDefault(d, 'warn_pct', e)} /> %</label>
            <label>Stop it at <input class="field" inputmode="decimal" value={r.budget.stop_pct} onchange={(e) => setDefault(d, 'stop_pct', e)} /> %</label>
            <label
              >Each subagent warns at <input class="field" inputmode="decimal" value={r.budget.sub_warn_pct} onchange={(e) => setDefault(d, 'sub_warn_pct', e)} /> %</label
            >
          </div>
          <p class="muted small hint">
            Shares are estimates: each time a window goes up, the rise is split among the agents working then, by their tokens.
            Agents can see theirs with <code>tofu usage</code>.
          </p>
        </section>
      {/if}
    {:else}
      <div class="none">
        <Cat mood="sleepy" size={64} />
        <span class="muted small">{app.devices.length ? 'All paired devices are offline right now.' : 'No paired devices yet.'}</span>
      </div>
    {/each}
  </div>
</div>

<style>
  .usage {
    height: 100%;
  }
  header {
    display: flex;
    align-items: center;
    gap: 4px;
    height: 52px;
    padding: 0 16px;
    border-bottom: 1px solid var(--line);
  }
  h2 {
    margin: 0;
    font-size: 17px;
  }
  .content {
    max-width: 680px;
    padding: 8px 24px 40px;
  }
  .device {
    margin: 22px 0 0;
    font-size: 15px;
  }
  section {
    padding: 16px 0;
  }
  section + section {
    border-top: 1px solid var(--line);
  }
  h3.label {
    margin: 0 0 10px;
    font-weight: 500;
  }
  .small {
    font-size: 12px;
  }
  .hint {
    margin: -4px 0 10px;
    line-height: 1.45;
  }
  .pool {
    padding: 6px 0;
  }
  .pool-name {
    font-weight: 700;
  }
  .win {
    display: grid;
    grid-template-columns: 60px 1fr 44px 120px;
    align-items: center;
    gap: 10px;
    margin-top: 6px;
  }
  .bar {
    height: 8px;
    border-radius: 4px;
    background: var(--bg-hover);
    overflow: hidden;
  }
  .bar span {
    display: block;
    height: 100%;
    border-radius: 4px;
    background: var(--ink);
  }
  .bar span.hot {
    background: var(--amber);
  }
  .num {
    font-weight: 700;
    font-variant-numeric: tabular-nums;
    text-align: right;
    white-space: nowrap;
  }
  .reset {
    white-space: nowrap;
  }
  .task {
    display: flex;
    align-items: center;
    gap: 14px;
    width: 100%;
    padding: 8px 10px;
    margin: 0 -10px;
    border: 0;
    border-radius: 12px;
    background: none;
    text-align: left;
    color: var(--fg);
  }
  .task:hover {
    background: var(--bg-hover);
  }
  .main {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
  }
  .name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-weight: 650;
  }
  .sub-line {
    display: inline-flex;
    align-items: center;
    gap: 5px;
  }
  .meter {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .meter .bar {
    width: 70px;
  }
  .meter.warn .bar span {
    background: var(--amber);
  }
  .meter.over .bar span {
    background: var(--red);
  }
  .meter.over .num {
    color: var(--red);
  }
  .tokens {
    width: 48px;
    text-align: right;
  }
  .none {
    display: flex;
    align-items: center;
    gap: 10px;
  }
  table {
    width: 100%;
    border-collapse: collapse;
    font-size: 13.5px;
  }
  td {
    padding: 6px 8px 6px 0;
    border-bottom: 1px solid var(--line);
    white-space: nowrap;
  }
  td.name {
    max-width: 260px;
    white-space: nowrap;
    font-weight: 600;
  }
  .fields {
    display: flex;
    flex-direction: column;
    gap: 6px;
    max-width: 320px;
  }
  .fields label {
    display: flex;
    align-items: center;
    gap: 6px;
    color: var(--fg-soft);
    font-weight: 650;
  }
  .fields .field {
    width: 64px;
    height: 32px;
    margin-left: auto;
    text-align: right;
  }
  .error {
    color: var(--red);
  }
  code {
    font-family: var(--font-mono);
    font-size: 12px;
    padding: 1px 5px;
    border-radius: 4px;
    background: var(--bg-side);
  }
  @media (max-width: 760px) {
    .content {
      padding: 8px 16px 40px;
    }
    .win {
      grid-template-columns: 52px 1fr 40px;
    }
    .reset {
      display: none;
    }
  }
</style>
