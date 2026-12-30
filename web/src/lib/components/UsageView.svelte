<script lang="ts">
  import Loading from './Loading.svelte'
  import { app, type Dev } from '../state.svelte'
  import { ago, kindLabel, since } from '../sessions'
  import type { AuditReport, QuotaWindow, UsageReport } from '../types'
  import { fill, level, parsePct, pct, poolName, refreshHint, resetsIn, splitWindow, tokenCount, windowName } from '../usage'
  import AgentIcon from './AgentIcon.svelte'
  import Cat from './Cat.svelte'
  import Icon from './Icon.svelte'

  // The account's windows, what each running task used of them, what past
  // tasks cost (DESIGN §18), and the 0-token Efficiency & Slop Audit (ADR 0039).
  let reports = $state<Record<string, UsageReport | string>>({})
  let audits = $state<Record<string, AuditReport | string>>({})
  let auditDays = $state<30 | 90 | 180>(30)
  let auditProject = $state('')
  let launching = $state('')
  const devs = $derived(app.devices.filter((d) => d.online !== false))

  async function load(d: Dev) {
    try {
      reports[d.url] = await d.api.usage()
    } catch (e) {
      reports[d.url] = e instanceof Error ? e.message : String(e)
    }
  }

  // Antigravity can be read without an agent; an older daemon can't do it.
  let refreshing = $state<Record<string, boolean>>({})
  async function refresh(d: Dev, asked = false) {
    refreshing[d.url] = true
    try {
      reports[d.url] = await d.api.refreshUsage()
    } catch (e) {
      if (asked) app.notify(e instanceof Error ? e.message : String(e), 'grumpy')
    } finally {
      refreshing[d.url] = false
    }
  }
  const opened = new Set<string>()

  async function loadAudit(d: Dev, days: number, proj: string) {
    try {
      audits[d.url] = await d.api.usageAudit(days, proj)
    } catch (e) {
      audits[d.url] = e instanceof Error ? e.message : String(e)
    }
  }

  $effect(() => {
    const list = devs
    for (const d of list) {
      if (!d.projects) app.loadProjects(d).catch(() => {})
      load(d)
      if (!opened.has(d.url)) {
        opened.add(d.url)
        refresh(d)
      }
    }
    const t = setInterval(() => {
      if (!app.hidden) list.forEach(load)
    }, 10_000)
    return () => clearInterval(t)
  })

  $effect(() => {
    const list = devs
    const days = auditDays
    const proj = auditProject
    for (const d of list) loadAudit(d, days, proj)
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

  async function setDefault(d: Dev, key: 'warn_pct' | 'stop_pct' | 'week_warn_pct' | 'week_stop_pct' | 'account_week_stop_pct' | 'sub_warn_pct', e: Event) {
    const el = e.currentTarget as HTMLInputElement
    const v = parsePct(el.value)
    const r = reports[d.url]
    if (v === null || typeof r === 'string') {
      if (typeof r !== 'string') el.value = String(r.budget[key] ?? 0)
      return
    }
    try {
      await d.api.changeSettings({ budget: { [key]: v } })
      app.notify('Default limit saved', 'happy')
      load(d)
    } catch (err) {
      app.notify(err instanceof Error ? err.message : String(err), 'grumpy')
    }
  }

  function compactNum(n: number): string {
    if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}M`
    if (n >= 1_000) return `${Math.round(n / 1_000)}k`
    return String(n)
  }

  function pickProject(d: Dev): string {
    if (auditProject && (d.projects ?? []).some((p) => p.id === auditProject)) return auditProject
    const nonScratch = (d.projects ?? []).find((p) => !p.archived && p.id !== 'scratch')
    return nonScratch?.id ?? d.projects?.[0]?.id ?? 'scratch'
  }

  function pickAgentKind(d: Dev): string {
    const avail = (d.info?.agents ?? []).filter((k) => k !== 'shell')
    if (avail.includes('claude')) return 'claude'
    if (avail.includes('agy')) return 'agy'
    return avail[0] ?? 'claude'
  }

  // Explicit opt-in 1-click prompt launchers (ADR 0039, AGENTS.md Hard Rule #1).
  async function launchSlopAudit(d: Dev) {
    const key = `${d.url}:slop`
    if (launching) return
    launching = key
    try {
      const proj = pickProject(d)
      const kind = pickAgentKind(d)
      const prompt = [
        'Run a strict Slop Audit on this project:',
        '1. Identify dead code, unused exports/helpers, redundant wrapper abstractions, duplicated logic, and brittle non-regression tests.',
        '2. Remove or simplify only what is genuinely unused or redundant — preserve all observable behavior and contracts.',
        '3. Run `.tofu/checks/` (via `tofu check`) and the project test/build suite before finishing, and report exact files cleaned.',
      ].join('\n')
      const { session } = await d.api.createSession({ project: proj, title: 'Slop Audit', agent: kind, task: prompt })
      await app.refreshDev(d)
      app.route = { name: 'session', device: d.url, id: session.id }
    } catch (e) {
      app.notify(e instanceof Error ? e.message : String(e), 'grumpy')
    } finally {
      launching = ''
    }
  }

  async function launchChecksFromFailures(d: Dev, audit: AuditReport) {
    const key = `${d.url}:checks`
    if (launching) return
    launching = key
    try {
      const proj = pickProject(d)
      const kind = pickAgentKind(d)
      const alertLines = audit.loop_hotspots
        .flatMap((h) => [
          `- Session "${h.title}" (${h.project}): ${h.bounces} bounces on ${h.hot_role || 'role'}, ${h.gate_failures} gate failure(s), ${h.review_caps} review cap(s)`,
          ...(h.sample_alerts ?? []).map((al) => `  alert: ${al}`),
        ])
        .slice(0, 12)
      const contextBlock = alertLines.length
        ? `\n\nObserved audit hotspots (${audit.days}d):\n${alertLines.join('\n')}`
        : ''
      const prompt =
        'Inspect recent check/diff gate failures and repeated review bounces in this project, then draft concrete deterministic verification scripts under `.tofu/checks/` (or concise `.tofu/roles/` rules) so recurring mistakes fail fast at 0 tokens before review.' +
        contextBlock +
        '\n\nVerify any new check script with `tofu check` before finishing.'
      const { session } = await d.api.createSession({
        project: proj,
        title: 'Turn Failures into Checks',
        agent: kind,
        task: prompt,
      })
      await app.refreshDev(d)
      app.route = { name: 'session', device: d.url, id: session.id }
    } catch (e) {
      app.notify(e instanceof Error ? e.message : String(e), 'grumpy')
    } finally {
      launching = ''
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
      {@const a = audits[d.url]}
      {#if devs.length > 1}<h3 class="device">{d.name}</h3>{/if}
      {#if r === undefined}
        <Loading />
      {:else if typeof r === 'string'}
        <p class="error">{r}</p>
      {:else}
        <section>
          <div class="sub-head">
            <h3 class="label">Your subscriptions</h3>
            <button class="btn" title="Reads Antigravity and Codex again without sending any message, at most once a minute" disabled={!!refreshing[d.url]} onclick={() => refresh(d, true)}>
              <Icon name="refresh-cw" size={13} />{refreshing[d.url] ? 'Refreshing…' : 'Refresh'}
            </button>
          </div>
          {#each pools(r.windows) as p (p.pool)}
            {@const ws = [p.five, p.week].filter((w) => !!w)}
            {@const readAt = Math.max(...ws.map((w) => w.read_at ?? w.at))}
            {@const lost = ws.every((w) => w.unknown)}
            <div class="pool">
              <div class="pool-head">
                <span class="pool-name">{poolName[p.pool] ?? p.pool}</span>
                <span class="muted small">{lost ? 'No recent data · ' : ''}{readAt ? `last read ${since(readAt)}` : 'never read'}</span>
              </div>
              {#if !lost}
                {#each [p.five, p.week] as w, i (i)}
                  {@const label = windowName(w)}
                  {#if w?.unknown}
                    <div class="win">
                      <span class="muted small win-name">{label}</span>
                      <span class="muted small gone">Renewed since the last reading</span>
                    </div>
                  {:else if w}
                    <div class="win">
                      <span class="muted small win-name">{label}</span>
                      <div class="bar two" title="≈ {pct(w.tofu ?? 0)} by Tofu's agents, the rest outside Tofu or unknown">
                        <span style:width="{splitWindow(w, 0).others}%" class:hot={w.Used >= 80}></span><span
                          class="rest"
                          style:width="{splitWindow(w, 0).rest}%"
                        ></span>
                      </div>
                      <span class="num">{Math.round(w.Used)} % used</span>
                      <span class="muted small reset">{#if resetsIn(w)}resets {resetsIn(w)}{/if}</span>
                    </div>
                  {/if}
                {/each}
              {/if}
              {#if ws.some((w) => w.unknown)}<p class="muted small hint">{refreshHint(p.pool)}</p>{/if}
            </div>
          {:else}
            <p class="muted small">Nothing yet: agents report it while they work.</p>
          {/each}
        </section>

        <section>
          <h3 class="label">Running now</h3>
          {#each r.running.filter((t) => t.agent.kind !== 'shell') as t (t.agent.id)}
            {@const ag = t.agent}
            <button class="task" onclick={() => (app.route = { name: 'session', device: d.url, id: t.session })}>
              <span class="main">
                <span class="name">{t.title || 'Untitled'}</span>
                <span class="muted small sub-line">
                  <AgentIcon kind={ag.kind} size={13} />
                  <span>{kindLabel[ag.kind] ?? ag.kind}</span>
                  <span>{t.project}</span>
                  {#if ag.worktree}<span>{ag.worktree}</span>{/if}
                </span>
              </span>
              <span class="meter {level(ag)}">
                <span class="bar"><span style:width="{fill(ag.usage.share_5h, ag.budget) * 100}%"></span></span>
                <span class="num">≈ {pct(ag.usage.share_5h)}</span>
              </span>
              <span class="muted small tokens">{tokenCount(ag.usage.tokens)}</span>
            </button>
          {:else}
            <div class="none"><Cat mood="thinking" size={56} /><span class="muted small">No agents working</span></div>
          {/each}
        </section>

        <section class="audit-sec">
          <div class="audit-head">
            <h3 class="label">Efficiency audit</h3>
            <div class="audit-ctrls">
              {#if (d.projects ?? []).length > 1}
                <select class="field audit-sel" aria-label="Filter project" bind:value={auditProject}>
                  <option value="">All projects</option>
                  {#each (d.projects ?? []).filter((p) => !p.archived) as p (p.id)}
                    <option value={p.id}>{p.name || p.id}</option>
                  {/each}
                </select>
              {/if}
              <div class="seg" role="tablist" aria-label="Audit window">
                {#each [30, 90, 180] as const as days (days)}
                  <button type="button" role="tab" aria-selected={auditDays === days} class:sel={auditDays === days} onclick={() => (auditDays = days)}>
                    {days}d
                  </button>
                {/each}
              </div>
            </div>
          </div>

          {#if a === undefined}
            <p class="muted small">Computing local audit…</p>
          {:else if typeof a === 'string'}
            <p class="error small">{a}</p>
          {:else}
            <div class="audit-kpis">
              <div class="kpi">
                <span class="muted small">Sessions</span>
                <strong class="num">{a.total_sessions}</strong>
              </div>
              <div class="kpi">
                <span class="muted small">Tokens</span>
                <strong class="num">{compactNum(a.total_tokens)}</strong>
              </div>
              <div class="kpi">
                <span class="muted small">5h share</span>
                <strong class="num">{a.total_share_5h.toFixed(1)}%</strong>
              </div>
              {#if a.estimated_savings_5h > 0}
                <div class="kpi save">
                  <span class="muted small">Potential savings</span>
                  <strong class="num">~{a.estimated_savings_5h.toFixed(1)}%</strong>
                </div>
              {/if}
            </div>

            {#if a.model_breakdown.length > 0}
              <h4 class="subhead">Model burn</h4>
              <table>
                <thead>
                  <tr>
                    <th>Model</th>
                    <th>Effort</th>
                    <th class="num">Runs</th>
                    <th class="num">Tokens</th>
                    <th class="num">Share</th>
                    <th class="num">5h</th>
                  </tr>
                </thead>
                <tbody>
                  {#each a.model_breakdown as m (m.kind + ':' + m.model + ':' + (m.effort ?? ''))}
                    <tr>
                      <td class="name">
                        <span class="sub-line"><AgentIcon kind={m.kind} size={12} /> {m.model}</span>
                      </td>
                      <td class="muted small">{m.effort || 'default'}</td>
                      <td class="num">{m.agents}</td>
                      <td class="num muted small">{compactNum(m.total_tokens)}</td>
                      <td class="num muted small">{m.token_share_pct.toFixed(1)}%</td>
                      <td class="num">{m.share_5h.toFixed(1)}%</td>
                    </tr>
                  {/each}
                </tbody>
              </table>
            {:else}
              <p class="muted small">No recorded token usage in the last {a.days} days.</p>
            {/if}

            {#if a.over_provisioned.length > 0}
              <h4 class="subhead">Over-provisioned runs</h4>
              <div class="audit-list">
                {#each a.over_provisioned as hit (hit.agent)}
                  <button
                    type="button"
                    class="audit-row"
                    onclick={() => (app.route = { name: 'session', device: d.url, id: hit.session })}
                  >
                    <span class="ar-main">
                      <span class="name">{hit.title}</span>
                      <span class="muted small">{hit.project} {hit.model}{hit.effort ? ` ${hit.effort}` : ''}</span>
                    </span>
                    <span class="muted small num">{compactNum(hit.output_tokens)} out</span>
                    <span class="small ar-suggest">Try {hit.suggested_target}</span>
                  </button>
                {/each}
              </div>
            {/if}

            {#if a.loop_hotspots.length > 0}
              <h4 class="subhead">Loop and retry hotspots</h4>
              <div class="audit-list">
                {#each a.loop_hotspots as hs (hs.session)}
                  <button
                    type="button"
                    class="audit-row"
                    onclick={() => (app.route = { name: 'session', device: d.url, id: hs.session })}
                  >
                    <span class="ar-main">
                      <span class="name">{hs.title}</span>
                      <span class="muted small">{hs.project} {hs.hot_role ? `${hs.hot_role} ×${hs.bounces}` : `${hs.handoffs} handoffs`}</span>
                    </span>
                    {#if hs.gate_failures > 0}
                      <span class="small warn-txt">{hs.gate_failures} gate fail</span>
                    {/if}
                    {#if hs.review_caps > 0}
                      <span class="small warn-txt">{hs.review_caps} review cap</span>
                    {/if}
                  </button>
                {/each}
              </div>
            {/if}

            {#if a.recommendations.length > 0}
              <ul class="recs">
                {#each a.recommendations as rec, i (i)}
                  <li class="muted small">{rec}</li>
                {/each}
              </ul>
            {/if}

            <div class="audit-actions">
              <button
                type="button"
                class="btn"
                disabled={!!launching}
                onclick={() => launchSlopAudit(d)}
              >
                <Icon name="eraser" size={14} />
                {launching === `${d.url}:slop` ? 'Starting…' : `Run Slop Audit (${pickProject(d)})`}
              </button>
              <button
                type="button"
                class="btn"
                disabled={!!launching}
                onclick={() => launchChecksFromFailures(d, a)}
              >
                <Icon name="list-checks" size={14} />
                {launching === `${d.url}:checks` ? 'Starting…' : 'Turn Failures into Checks'}
              </button>
            </div>
          {/if}
        </section>

        {#if r.past.length}
          <section>
            <h3 class="label">Done in the last 30 days</h3>
            <p class="muted small hint">What similar tasks took, to size the budget of the next ones.</p>
            <table>
              <tbody>
                {#each r.past as p (p.agent)}
                  <tr>
                    <td class="name">{p.task || 'Untitled'}<span class="muted small"> {p.project}</span></td>
                    <td class="num">≈ {pct(p.share_5h)}</td>
                    <td class="muted small num">{tokenCount(p.tokens)}</td>
                    <td class="muted small num">{minutes(p.ended_at - p.started_at)}{p.subagents ? ` ${p.subagents} sub` : ''}</td>
                    <td class="muted small">{p.stopped ? 'stopped' : ago(p.ended_at)}</td>
                  </tr>
                {/each}
              </tbody>
            </table>
          </section>
        {/if}

        <section>
          <h3 class="label">Default agent limits</h3>
          <p class="muted small hint">For every agent without its own, in % of the 5-hour or weekly window. 0 turns one off.</p>
          <div class="fields">
            <label>5-hour warn at <input class="field" inputmode="decimal" value={r.budget.warn_pct ?? 0} onchange={(e) => setDefault(d, 'warn_pct', e)} /> %</label>
            <label>5-hour stop at <input class="field" inputmode="decimal" value={r.budget.stop_pct ?? 0} onchange={(e) => setDefault(d, 'stop_pct', e)} /> %</label>
            <label>Weekly warn at <input class="field" inputmode="decimal" value={r.budget.week_warn_pct ?? 0} onchange={(e) => setDefault(d, 'week_warn_pct', e)} /> %</label>
            <label>Weekly stop at <input class="field" inputmode="decimal" value={r.budget.week_stop_pct ?? 0} onchange={(e) => setDefault(d, 'week_stop_pct', e)} /> %</label>
            <label
              >Stop all when the account's week is at <input class="field" inputmode="decimal" value={r.budget.account_week_stop_pct ?? 0} onchange={(e) => setDefault(d, 'account_week_stop_pct', e)} /> %</label
            >
            <label
              >Each subagent warns at <input class="field" inputmode="decimal" value={r.budget.sub_warn_pct ?? 0} onchange={(e) => setDefault(d, 'sub_warn_pct', e)} /> %</label
            >
          </div>
          <p class="muted small hint">
            Shares are estimates: each time a window goes up, the rise is split among the agents working then, by their tokens.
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
  h4.subhead {
    margin: 14px 0 6px;
    font-size: 12.5px;
    font-weight: 650;
    color: var(--fg-soft);
  }
  .small {
    font-size: 12px;
  }
  .hint {
    margin: -4px 0 10px;
    line-height: 1.45;
  }
  .audit-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    flex-wrap: wrap;
    margin-bottom: 10px;
  }
  .audit-head h3.label {
    margin: 0;
  }
  .audit-ctrls {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .audit-sel {
    height: 30px;
    width: auto;
  }
  .audit-kpis {
    display: flex;
    flex-wrap: wrap;
    gap: 12px 24px;
    padding: 8px 0 10px;
    border-bottom: 1px solid var(--line);
  }
  .kpi {
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .kpi strong {
    font-size: 16px;
    text-align: left;
  }
  .kpi.save strong {
    color: var(--green);
  }
  .audit-list {
    display: flex;
    flex-direction: column;
  }
  .audit-row {
    display: flex;
    align-items: center;
    gap: 12px;
    width: 100%;
    padding: 7px 8px;
    margin: 0 -8px;
    border: 0;
    border-bottom: 1px solid var(--line);
    border-radius: 6px;
    background: none;
    text-align: left;
    color: var(--fg);
  }
  .audit-row:hover {
    background: var(--bg-hover);
  }
  .ar-main {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
  }
  .ar-suggest {
    color: var(--fg-soft);
    white-space: nowrap;
  }
  .warn-txt {
    color: var(--amber);
    font-weight: 650;
    white-space: nowrap;
  }
  .recs {
    margin: 12px 0 0;
    padding-left: 18px;
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .audit-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
    margin-top: 14px;
  }
  .pool {
    padding: 6px 0;
  }
  .sub-head,
  .pool-head {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: 12px;
  }
  .gone {
    grid-column: 2 / -1;
  }
  .hint {
    margin: 4px 0 0;
  }
  .pool-name {
    font-weight: 700;
  }
  .win {
    display: grid;
    grid-template-columns: 60px 1fr 78px 120px;
    align-items: center;
    gap: 10px;
    margin-top: 6px;
  }
  .win-name::first-letter {
    text-transform: uppercase;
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
  .bar.two {
    display: flex;
  }
  .bar.two span {
    border-radius: 0;
  }
  .bar.two .rest {
    background: color-mix(in srgb, var(--fg-soft) 55%, transparent);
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
    border-radius: 10px;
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
    gap: 6px;
  }
  .meter {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .meter .bar {
    width: 70px;
  }
  .meter .num {
    min-width: 58px;
    text-align: right;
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
    font-size: 13px;
  }
  th {
    padding: 4px 8px 6px 0;
    border-bottom: 1px solid var(--line);
    color: var(--muted);
    font-size: 11.5px;
    font-weight: 600;
    text-align: left;
  }
  td {
    padding: 6px 8px 6px 0;
    border-bottom: 1px solid var(--line);
    white-space: nowrap;
  }
  td.name {
    max-width: 240px;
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
  @media (max-width: 760px) {
    .content {
      padding: 8px 16px 40px;
    }
    .win {
      grid-template-columns: 52px 1fr 78px;
    }
    /* The name needs the room; the number says what the bar shows. */
    .meter .bar {
      display: none;
    }
    .sub-line span {
      white-space: nowrap;
    }
    .reset {
      display: none;
    }
  }
</style>
