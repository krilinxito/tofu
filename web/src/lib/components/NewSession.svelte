<script lang="ts">
  import Loading from './Loading.svelte'
  import { untrack } from 'svelte'
  import { app, type Dev } from '../state.svelte'
  import { kindLabel, kindShort } from '../sessions'
  import type { Project } from '../types'
  import Icon from './Icon.svelte'
  import ProjectDialog from './ProjectDialog.svelte'
  import type { IconName } from '../icons'

  // New session: device → project → agents → title (DESIGN §13.3). The
  // session runs on the chosen device; any paired client can open it.

  // Opened from a project's + in the sidebar: that device and project.
  const preset = untrack(() => app.newIn)
  let deviceURL = $state(
    (preset && app.dev(preset.device)?.url) || (app.devices.find((d) => d.online)?.url ?? app.devices[0]?.url ?? ''),
  )
  let projectID = $state('')
  let kinds = $state<string[]>([])
  let title = $state('')
  let projects = $state<Project[] | null>(null)
  let busy = $state(false)
  let error = $state('')
  let newProject = $state(false)

  const dev = $derived(app.dev(deviceURL))
  const available = $derived(dev?.info?.agents ?? [])

  $effect(() => {
    const d = dev
    projects = null
    error = ''
    if (!d || untrack(() => d.online) === false) return
    untrack(() => app.loadProjects(d, true))
      .then((ps) => {
        if (dev !== d) return
        // Archived projects are put away, unless this sheet was opened for one.
        projects = ps.filter((p) => !p.archived || (preset?.device === d.url && preset.project === p.id))
        projectID = defaultProject(d, projects)
      })
      .catch((e) => (error = e.message))
  })
  // Default agent: Claude Code if the device has it.
  $effect(() => {
    const a = available
    untrack(() => {
      const keep = kinds.filter((k) => a.includes(k))
      if (!keep.length && a.length) kinds = [a.includes('claude') ? 'claude' : a[0]]
      else if (keep.length !== kinds.length) kinds = keep
    })
  })

  function defaultProject(d: Dev, ps: Project[]): string {
    if (preset?.device === d.url && ps.some((p) => p.id === preset.project)) return preset.project
    const recent = [...d.sessions].sort((a, b) => b.updated_at - a.updated_at)[0]?.project
    if (recent && ps.some((p) => p.id === recent)) return recent
    return ps.find((p) => p.id !== 'scratch')?.id ?? ps[0]?.id ?? ''
  }

  function toggle(k: string) {
    kinds = kinds.includes(k) ? kinds.filter((x) => x !== k) : [...kinds, k]
  }

  function osIcon(d: Dev): IconName {
    const tags = d.info?.tags ?? []
    if (tags.includes('laptop') || d.info?.os === 'darwin') return 'laptop'
    if (tags.includes('phone')) return 'smartphone'
    return 'monitor'
  }

  async function start() {
    if (!dev || !projectID || !kinds.length) return
    busy = true
    error = ''
    try {
      const [first, ...rest] = kinds
      const { session } = await dev.api.createSession(projectID, title.trim(), first)
      for (const k of rest) await dev.api.addAgent(session.id, { kind: k })
      await app.refreshDev(dev)
      app.route = { name: 'session', device: dev.url, id: session.id }
      app.sheet = null
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      busy = false
    }
  }

  function onkey(e: KeyboardEvent) {
    if (e.key === 'Escape' && !newProject) app.sheet = null
  }

  async function projectMade(p: Project) {
    newProject = false
    if (!dev) return
    projects = (await app.loadProjects(dev, true)).filter((x) => !x.archived || x.id === p.id)
    projectID = p.id
  }
</script>

<svelte:window onkeydown={onkey} />

<div class="scrim" role="presentation" onclick={() => (app.sheet = null)}></div>
<div class="sheet surface" role="dialog" aria-label="New session">
  <header>
    <h2 class="title">New session</h2>
    <button class="btn icon" title="Close" onclick={() => (app.sheet = null)}><Icon name="x" /></button>
  </header>

  <div class="body scroll">
    <section>
      <span class="label">Runs on</span>
      <div class="options">
        {#each app.devices as d (d.url)}
          <button
            class="opt"
            class:sel={d.url === deviceURL}
            disabled={d.online === false}
            onclick={() => (deviceURL = d.url)}
          >
            <Icon name={osIcon(d)} size={17} />
            <span class="opt-main">
              <span>{d.name || d.url}</span>
              <span class="muted small">
                {d.online === false ? d.error : [app.isLocal(d.url) ? 'this device' : '', ...(d.info?.tags ?? [])].filter(Boolean).join(' · ') || d.info?.os || ''}
              </span>
            </span>
            {#if d.url === deviceURL}<Icon name="check" size={16} />{/if}
          </button>
        {/each}
      </div>
    </section>

    <section>
      <span class="label">Project</span>
      {#if !projects}
        {#if dev?.online === false}<p class="muted small">Device offline</p>{:else}<Loading size={32} />{/if}
      {:else}
        <div class="options">
          {#each projects as p (p.id)}
            <button class="opt" class:sel={p.id === projectID} onclick={() => (projectID = p.id)}>
              <Icon name={p.vcs ? 'git-branch' : 'folder'} size={16} />
              <span class="opt-main">
                <span>{p.name}</span>
                <span class="muted small mono path">{p.root}</span>
              </span>
              {#if p.id === projectID}<Icon name="check" size={16} />{/if}
            </button>
          {/each}
          <button class="opt add" onclick={() => (newProject = true)}>
            <Icon name="plus" size={16} />
            <span class="opt-main">New project…</span>
          </button>
        </div>
      {/if}
    </section>

    <section>
      <span class="label">Agents</span>
      <div class="chips">
        {#each available as k (k)}
          <button class="chip" class:sel={kinds.includes(k)} onclick={() => toggle(k)}>
            <span class="mono">{kindShort[k] ?? k}</span>{kindLabel[k] ?? k}
          </button>
        {/each}
      </div>
    </section>

    <section>
      <input class="field" placeholder="Title (optional)" bind:value={title} onkeydown={(e) => e.key === 'Enter' && start()} />
    </section>

    {#if error}<p class="error">{error}</p>{/if}
  </div>

  <footer>
    <button class="btn primary" disabled={busy || !projectID || !kinds.length || !dev} onclick={start}>
      {busy ? 'Starting…' : 'Start'}
    </button>
  </footer>
</div>

{#if newProject && dev}
  <ProjectDialog {dev} onclose={() => (newProject = false)} ondone={projectMade} />
{/if}

<style>
  .scrim {
    position: fixed;
    inset: 0;
    background: #2623222e;
    backdrop-filter: blur(1.5px);
    z-index: 20;
  }
  .sheet {
    position: fixed;
    z-index: 21;
    top: 8vh;
    left: 50%;
    transform: translateX(-50%);
    width: min(520px, calc(100vw - 24px));
    max-height: 84vh;
    display: flex;
    flex-direction: column;
  }
  @media (max-width: 760px) {
    .sheet {
      top: auto;
      bottom: 0;
      width: 100vw;
      max-height: 92dvh;
      border-radius: var(--r-lg) var(--r-lg) 0 0;
      border-bottom: 0;
      padding-bottom: env(safe-area-inset-bottom);
    }
  }
  header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 14px 12px 4px 20px;
  }
  h2 {
    margin: 0;
    font-size: 22px;
    font-weight: 800;
  }
  .body {
    padding: 4px 20px 8px;
  }
  section {
    display: flex;
    flex-direction: column;
    gap: 6px;
    margin-top: 16px;
  }
  .options {
    display: flex;
    flex-direction: column;
  }
  .opt {
    display: flex;
    align-items: center;
    gap: 12px;
    padding: 9px 12px;
    border: 0;
    border-radius: 14px;
    background: none;
    text-align: left;
    color: var(--fg-soft);
    font-weight: 650;
  }
  .opt:hover:not(:disabled) {
    background: var(--bg-hover);
  }
  .opt.sel {
    color: var(--fg);
    background: var(--bg-hover);
  }
  .opt.add {
    color: var(--muted);
  }
  .opt:disabled {
    opacity: 0.45;
    cursor: default;
  }
  .opt-main {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
  }
  .small {
    font-size: 12px;
  }
  .path {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .chips {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
  }
  .chip {
    display: flex;
    align-items: center;
    gap: 8px;
    height: 36px;
    padding: 0 16px;
    border: var(--stroke) solid var(--line);
    border-radius: 999px;
    background: var(--bg-raise);
    color: var(--fg-soft);
    font-weight: 650;
  }
  .chip .mono {
    font-size: 11px;
    color: var(--muted);
  }
  .chip.sel {
    border-color: var(--ink);
    color: var(--fg);
  }
  .chip.sel .mono {
    color: var(--fg);
  }
  .error {
    color: var(--red);
    font-size: 13px;
  }
  footer {
    display: flex;
    justify-content: flex-end;
    padding: 12px 20px 18px;
  }
  footer .btn {
    height: 34px;
    padding: 0 20px;
  }
</style>
