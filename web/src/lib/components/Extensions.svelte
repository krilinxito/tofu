<script lang="ts">
  import Loading from './Loading.svelte'
  import { dialog } from '../dialog.svelte'
  import { ANTI_SLOP_SKILL_MD, ANTI_SLOP_SKILL_SLUG, encodeUTF8Base64 } from '../antiSlopSkill'
  import { app, type Dev } from '../state.svelte'
  import { agentLabel, canReceive, placeKey, rows, typeLabel, typeOrder, type Cell, type Place, type Row } from '../extensions'
  import type { ExtItem } from '../types'
  import AgentIcon from './AgentIcon.svelte'
  import Cat from './Cat.svelte'
  import CreateSkillDialog from './CreateSkillDialog.svelte'
  import ExtDialog from './ExtDialog.svelte'
  import Icon from './Icon.svelte'

  // Which skills, MCP servers and plugins each agent has on each device, and
  // copying one where it's missing (DESIGN §19.1, ADR 0013).
  const devs = $derived(app.devices.filter((d) => d.online !== false))
  let lists = $state<Record<string, { agents: string[]; items: ExtItem[] } | string>>({})
  let open = $state<{ row: Row; cell: Cell } | null>(null)
  let creatingSkill = $state(false)
  let installingStarter = $state('')

  async function load(d: Dev) {
    try {
      lists[d.url] = await d.api.extensions()
    } catch (e) {
      lists[d.url] = e instanceof Error ? e.message : String(e)
    }
  }
  const loadAll = () => devs.forEach(load)
  $effect(() => {
    devs.forEach(load)
  })

  const places = $derived(
    devs.flatMap((d) => {
      const l = lists[d.url]
      return typeof l === 'object' ? l.agents.map((agent): Place => ({ dev: d.url, devName: d.name, agent })) : []
    }),
  )
  const table = $derived(
    rows(
      places,
      new Map(places.map((p) => {
        const l = lists[p.dev]
        return [placeKey(p), typeof l === 'object' ? l.items : []]
      })),
    ),
  )
  const failed = $derived(devs.filter((d) => typeof lists[d.url] === 'string'))
  const loading = $derived(devs.some((d) => lists[d.url] === undefined))
  const many = $derived(devs.length > 1)
  const skillPlaces = $derived(places.filter((p) => p.agent === 'claude' || p.agent === 'agy'))
  const antiSlopRow = $derived(table.find((r) => r.type === 'skill' && r.name === ANTI_SLOP_SKILL_SLUG))

  function hasAntiSlop(p: Place): boolean {
    const cell = antiSlopRow?.cells.find((c) => placeKey(c.place) === placeKey(p))
    return !!cell && cell.state !== 'missing' && cell.state !== 'n/a'
  }

  async function installAntiSlop(p: Place) {
    const dev = app.devices.find((d) => d.url === p.dev)
    if (!dev || installingStarter) return
    const key = placeKey(p)
    const exists = hasAntiSlop(p)
    const targetPath =
      p.agent === 'claude' ? '~/.claude/skills/anti-slop/SKILL.md' : '~/.gemini/config/skills/anti-slop/SKILL.md'
    const ok = await dialog.confirm({
      title: `${exists ? 'Update' : 'Install'} /${ANTI_SLOP_SKILL_SLUG} for ${agentLabel[p.agent] ?? p.agent}?`,
      body: `Writes Tofu's opt-in Anti-Slop skill to ${targetPath}${many ? ` on ${p.devName}` : ''}. Existing files are backed up first. Tofu never injects this silently.`,
      ok: exists ? 'Update skill' : 'Install skill',
    })
    if (!ok) return
    installingStarter = key
    try {
      await dev.api.installExtension(p.agent, 'skill', ANTI_SLOP_SKILL_SLUG, {
        type: 'skill',
        files: [{ path: 'SKILL.md', data: encodeUTF8Base64(ANTI_SLOP_SKILL_MD) }],
        replace: true,
      })
      await load(dev)
      app.notify(`${exists ? 'Updated' : 'Installed'} /${ANTI_SLOP_SKILL_SLUG} for ${agentLabel[p.agent] ?? p.agent}`, 'happy')
    } catch (e) {
      app.notify(e instanceof Error ? e.message : String(e), 'grumpy')
    } finally {
      installingStarter = ''
    }
  }

  function title(c: Cell, r: Row): string {
    const where = `${agentLabel[c.place.agent] ?? c.place.agent}${many ? ` on ${c.place.devName}` : ''}`
    if (c.state === 'n/a') return `${where}: ${c.reason ?? 'not supported'}`
    if (c.item?.managed === 'synced') return `${where}: synced by Claude itself`
    if (c.state === 'missing') return canReceive(r, c) ? `Copy to ${where}` : `Not on ${where}`
    if (c.state === 'differs') return `${where} has another version`
    return c.item?.local ? `${where}, kept on this device` : where
  }
</script>

<div class="ext scroll">
  <header>
    {#if app.narrow}
      <button class="btn icon" title="Back" onclick={() => (app.route = { name: 'home' })}>
        <Icon name="arrow-left" size={18} />
      </button>
    {/if}
    <h2 class="title">Extensions</h2>
    <span class="grow"></span>
    <button class="btn primary small-btn" disabled={!devs.length} onclick={() => (creatingSkill = true)}>
      <Icon name="plus" size={14} /> Create skill
    </button>
    <button class="btn icon" title="Refresh" onclick={loadAll}><Icon name="refresh-cw" size={16} /></button>
  </header>

  <div class="content">
    <p class="muted intro">
      Skills, MCP servers and plugins your agents have{many ? ' on each device' : ''}. Pick an empty spot to copy one there.
    </p>

    {#each failed as d (d.url)}
      <p class="error">{d.name}: {lists[d.url]}</p>
    {/each}

    {#if skillPlaces.length}
      <div class="starter-note">
        <div class="starter-head">
          <span class="hanko">opt-in skill</span>
          <strong class="mono">/{ANTI_SLOP_SKILL_SLUG}</strong>
          <span class="muted small">Code over Prose · minimal diffs · spec-first · zero leftovers</span>
        </div>
        <p class="muted starter-copy">
          Optional engineering skill inspired by spec-driven &amp; anti-slop workflows. Installs as a normal native <code>SKILL.md</code> only when you confirm — Tofu never injects prompts behind your back.
        </p>
        <div class="starter-actions">
          {#each skillPlaces as p (placeKey(p))}
            {@const installed = hasAntiSlop(p)}
            {@const key = placeKey(p)}
            <button
              class="btn small-btn"
              class:outline={installed}
              disabled={installingStarter === key}
              onclick={() => installAntiSlop(p)}
            >
              <AgentIcon kind={p.agent} size={13} />
              {#if installingStarter === key}
                Installing…
              {:else if installed}
                <Icon name="check" size={12} /> {agentLabel[p.agent] ?? p.agent}{many ? ` (${p.devName})` : ''} · Update
              {:else}
                Install for {agentLabel[p.agent] ?? p.agent}{many ? ` (${p.devName})` : ''}
              {/if}
            </button>
          {/each}
        </div>
      </div>
    {/if}

    {#if loading && !table.length}
      <Loading />
    {:else if !table.length}
      <div class="none"><Cat mood="conductor" size={64} /><span class="muted">No extensions yet</span></div>
    {:else}
      {#each typeOrder as t (t)}
        {@const rs = table.filter((r) => r.type === t)}
        {#if rs.length}
          <section>
            <h3 class="label">{typeLabel[t]}</h3>
            <div class="wrap">
              <table>
                <thead>
                  <tr>
                    <th></th>
                    {#each places as p (placeKey(p))}
                      <th>
                        <span class="agent"><AgentIcon kind={p.agent} size={15} /> {agentLabel[p.agent] ?? p.agent}</span>
                        {#if many}<span class="dev muted">{p.devName}</span>{/if}
                      </th>
                    {/each}
                  </tr>
                </thead>
                <tbody>
                  {#each rs as r (r.type + r.name)}
                    <tr>
                      <td class="name">
                        <span class="name-line">
                          <span class="mono">{r.name}</span>
                          {#if r.type === 'mcp' && r.transport}
                            <span class="badge mono">{r.transport}</span>
                          {/if}
                        </span>
                        {#if r.description}<span class="desc muted">{r.description}</span>{/if}
                      </td>
                      {#each r.cells as c (placeKey(c.place))}
                        <td class="cell">
                          {#if c.state === 'n/a' && r.type === 'mcp'}
                            <button
                              class="spot incompat"
                              title={title(c, r)}
                              aria-label={title(c, r)}
                              onclick={() => (open = { row: r, cell: c })}
                            >
                              <span class="tag">n/a</span>
                            </button>
                          {:else if c.state === 'n/a'}
                            <span class="na" title={title(c, r)}></span>
                          {:else if c.state === 'missing' && !canReceive(r, c)}
                            <span class="dash muted" title={title(c, r)}>–</span>
                          {:else}
                            <button
                              class="spot {c.state}"
                              class:managed={!!c.item?.managed}
                              title={title(c, r)}
                              aria-label={title(c, r)}
                              onclick={() => (open = { row: r, cell: c })}
                            >
                              {#if c.state === 'missing'}
                                <Icon name="plus" size={15} />
                              {:else if c.item?.local}
                                <Icon name="lock" size={14} />
                              {:else if c.state === 'differs'}
                                <Icon name="refresh-cw" size={14} />
                              {:else if c.item?.managed}
                                <span class="tag">synced</span>
                              {:else}
                                <Icon name="check" size={15} stroke={2.4} />
                              {/if}
                            </button>
                          {/if}
                        </td>
                      {/each}
                    </tr>
                  {/each}
                </tbody>
              </table>
            </div>
          </section>
        {/if}
      {/each}
      <p class="muted small legend">
        <span><Icon name="check" size={13} /> has it</span>
        <span><Icon name="refresh-cw" size={12} /> another version</span>
        <span><Icon name="lock" size={12} /> kept on its device</span>
        <span><Icon name="plus" size={13} /> copy here</span>
        <span><span class="tag">n/a</span> incompatible</span>
      </p>
    {/if}
  </div>
</div>

{#if open}
  {@const dev = app.devices.find((d) => d.url === open!.cell.place.dev)}
  {#if dev}
    <ExtDialog
      row={open.row}
      cell={open.cell}
      {dev}
      onclose={() => (open = null)}
      ondone={(urls) => {
        open = null
        for (const u of urls) {
          const d = app.devices.find((x) => x.url === u)
          if (d) load(d)
        }
      }}
    />
  {/if}
{/if}

{#if creatingSkill}
  <CreateSkillDialog
    onclose={() => {
      creatingSkill = false
      loadAll()
    }}
  />
{/if}

<style>
  .ext {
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
  .grow {
    flex: 1;
  }
  .small-btn {
    height: 30px;
    padding: 0 12px;
    font-size: 12.5px;
    gap: 5px;
  }
  .content {
    max-width: 860px;
    padding: 8px 24px 40px;
  }
  .intro {
    margin: 12px 0 4px;
    line-height: 1.45;
  }
  section {
    padding: 14px 0;
  }
  h3.label {
    margin: 0 0 8px;
    font-weight: 500;
  }
  .wrap {
    overflow-x: auto;
  }
  table {
    border-collapse: collapse;
    width: 100%;
  }
  th {
    padding: 4px 6px 8px;
    font-weight: 700;
    font-size: 13px;
    text-align: center;
    white-space: nowrap;
    vertical-align: bottom;
  }
  th .agent {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 5px;
  }
  th .dev {
    display: block;
    font-weight: 500;
    font-size: 11.5px;
  }
  td {
    padding: 6px;
    border-top: 1px solid var(--line);
  }
  td.name {
    width: 100%;
    max-width: 0;
    position: sticky;
    left: 0;
    z-index: 1;
    background: var(--bg);
  }
  .name-line {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    flex-wrap: wrap;
  }
  .name .mono {
    font-weight: 650;
    word-break: break-all;
  }
  .badge {
    font-size: 10.5px;
    font-weight: 650;
    padding: 1px 6px;
    border-radius: 3px;
    border: 1px solid var(--line);
    color: var(--fg-soft);
    background: var(--bg-raise);
    text-transform: uppercase;
  }
  .desc {
    display: block;
    font-size: 12.5px;
    line-height: 1.35;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .cell {
    text-align: center;
    min-width: 64px;
  }
  .spot {
    display: inline-grid;
    place-items: center;
    min-width: 34px;
    height: 30px;
    padding: 0 6px;
    border: var(--stroke) solid transparent;
    border-radius: 10px;
    background: none;
    color: var(--fg);
    cursor: pointer;
  }
  .spot:hover {
    background: var(--bg-hover);
  }
  .spot.missing {
    border: 1.5px dashed var(--line-strong, var(--line));
    color: var(--fg-soft);
  }
  .spot.differs {
    color: var(--fg-soft);
  }
  .spot.managed {
    color: var(--fg-soft);
  }
  .spot.incompat {
    color: var(--muted);
    border: 1px dashed var(--line);
    opacity: 0.85;
  }
  .tag {
    font-size: 11px;
    font-weight: 650;
  }
  .dash {
    font-size: 15px;
  }
  .none {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 8px;
    padding: 48px 0;
  }
  .small {
    font-size: 12px;
  }
  .legend {
    display: flex;
    flex-wrap: wrap;
    gap: 6px 16px;
    margin: 6px 0 0;
  }
  .legend span {
    display: inline-flex;
    align-items: center;
    gap: 5px;
  }
  .error {
    color: var(--red);
    font-size: 13px;
  }
  .starter-note {
    position: relative;
    margin: 14px 0 8px;
    padding: 13px 16px 12px;
    border: 1px solid var(--line);
    border-bottom: 2px solid var(--blue);
    border-radius: 6px;
    background: var(--bg-raise);
    clip-path: polygon(0 0, calc(100% - 14px) 0, 100% 14px, 100% 100%, 0 100%);
  }
  .starter-note::after {
    content: '';
    position: absolute;
    top: 0;
    right: 0;
    width: 14px;
    height: 14px;
    background: linear-gradient(225deg, transparent 50%, color-mix(in srgb, var(--line-strong, var(--line)) 80%, var(--bg)) 50%);
    pointer-events: none;
  }
  .starter-head {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 8px;
    margin-bottom: 5px;
  }
  .hanko {
    font-size: 10px;
    font-weight: 800;
    letter-spacing: 0.06em;
    text-transform: uppercase;
    padding: 1px 6px;
    border-radius: 3px;
    border: 1px solid color-mix(in srgb, var(--blue) 45%, var(--line));
    border-bottom: 2px solid var(--blue);
    background: color-mix(in srgb, var(--blue) 9%, var(--bg));
    color: var(--blue);
  }
  .starter-copy {
    margin: 0 0 10px;
    font-size: 12.5px;
    line-height: 1.45;
  }
  .starter-copy code {
    font-family: var(--font-mono);
    font-size: 11.5px;
    padding: 1px 4px;
    border-radius: 4px;
    background: var(--bg-hover);
  }
  .starter-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 7px;
  }
  @media (max-width: 760px) {
    .content {
      padding: 8px 14px 40px;
    }
    td.name {
      min-width: 140px;
    }
  }
</style>
