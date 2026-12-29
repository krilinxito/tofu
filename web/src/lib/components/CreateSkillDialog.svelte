<script lang="ts">
  import { untrack } from 'svelte'
  import { app, type Dev } from '../state.svelte'
  import { kindLabel } from '../sessions'
  import { roleSlug } from '../team'
  import type { Blueprint } from '../types'
  import AgentIcon from './AgentIcon.svelte'
  import AgentSpec from './AgentSpec.svelte'
  import Icon from './Icon.svelte'

  // Opens a normal interactive chat session with one of the user's agents so
  // they can design and write a native SKILL.md together, optionally wired to
  // activate a saved Blueprint as a temporary orchestra (ADR 0029).
  let { onclose }: { onclose: () => void } = $props()

  const online = $derived(app.devices.filter((d) => d.online !== false))
  let deviceURL = $state(untrack(() => app.devices.find((d) => d.online !== false)?.url ?? app.devices[0]?.url ?? ''))
  const dev = $derived<Dev | undefined>(app.dev(deviceURL) ?? online[0])
  const skillAgents = $derived((dev?.info?.agents ?? []).filter((k): k is 'claude' | 'agy' => k === 'claude' || k === 'agy'))

  let createMode = $state<'quick' | 'chat'>('quick')
  let quickName = $state('')
  let quickDesc = $state('')
  let quickBody = $state('')
  let quickTargets = $state<('claude' | 'agy')[]>([])
  let kind = $state<'claude' | 'agy'>('claude')
  let model = $state('')
  let effort = $state('')
  let mode = $state('')
  let blueprints = $state<Blueprint[]>([])
  let blueprintId = $state('')
  let idea = $state('')
  let showPrompt = $state(false)
  let busy = $state(false)
  let error = $state('')

  $effect(() => {
    const avail = skillAgents
    if (avail.length && !avail.includes(untrack(() => kind))) {
      kind = avail.includes('claude') ? 'claude' : avail[0]
      model = ''
      effort = ''
      mode = ''
    }
    if (avail.length && !untrack(() => quickTargets.length)) {
      quickTargets = [...avail]
    }
  })

  function toggleQuickTarget(k: 'claude' | 'agy') {
    quickTargets = quickTargets.includes(k) ? quickTargets.filter((x) => x !== k) : [...quickTargets, k]
  }

  function encodeUTF8Base64(s: string): string {
    const bytes = new TextEncoder().encode(s)
    let bin = ''
    for (const b of bytes) bin += String.fromCharCode(b)
    return btoa(bin)
  }

  async function saveQuick() {
    if (!dev || busy) return
    const slug = roleSlug(quickName)
    if (!slug) {
      error = 'Give the prompt a short name (letters, digits or -).'
      return
    }
    if (!quickBody.trim()) {
      error = 'Write the prompt instructions first.'
      return
    }
    if (!quickTargets.length) {
      error = 'Pick at least one agent.'
      return
    }
    busy = true
    error = ''
    const desc = (quickDesc.trim() || `Manual /${slug} prompt`).replace(/\r?\n/g, ' ').replace(/"/g, '\\"')
    const md = `---\nname: ${slug}\ndescription: "${desc}"\n---\n\n${quickBody.trim()}\n`
    const data = encodeUTF8Base64(md)
    try {
      for (const target of quickTargets) {
        await dev.api.installExtension(target, 'skill', slug, {
          type: 'skill',
          files: [{ path: 'SKILL.md', data }],
          replace: true,
        })
      }
      app.notify(`Saved /${slug} skill`, 'happy')
      onclose()
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      busy = false
    }
  }

  $effect(() => {
    const d = dev
    blueprints = []
    blueprintId = ''
    if (!d || d.online === false) return
    let alive = true
    d.api
      .blueprints()
      .then((bs) => {
        if (alive) blueprints = bs
      })
      .catch(() => {})
    return () => {
      alive = false
    }
  })

  const pickedBlueprint = $derived(blueprints.find((b) => b.id === blueprintId) ?? null)

  function skillsDirFor(k: string): string {
    return k === 'claude' ? '~/.claude/skills/<skill-slug>/SKILL.md' : '~/.gemini/config/skills/<skill-slug>/SKILL.md'
  }

  const starterPrompt = $derived.by(() => {
    const targetPath = skillsDirFor(kind)
    const bp = pickedBlueprint
    const lines: string[] = [
      'Help me create a reusable skill (`SKILL.md`).',
    ]
    if (idea.trim()) {
      lines.push('', 'What I want this skill to do:', idea.trim())
    }
    lines.push(
      '',
      'Before writing any file:',
      '1. Ask me concise questions (one at a time) to clarify the skill name (lowercase slug), when it should trigger (natural-language `description` frontmatter for automatic activation + manual `/<slug>` use), and its exact steps.',
      '2. Show me the proposed `SKILL.md` (with `---` YAML frontmatter `name` and `description`) and wait for my OK.',
      `3. Once I approve, create \`${targetPath}\` so it is immediately available (and visible in Tofu Extensions to sync across agents/devices).`,
    )
    if (bp) {
      const roles = bp.team.members
        .filter((m) => m.role !== 'orchestrator')
        .map((m) => `${m.role} (${m.kind}${m.note ? `: ${m.note}` : ''})`)
        .join(', ')
      lines.push(
        '',
        `Temporary Orchestra to attach: blueprint "${bp.name}"${roles ? ` — roles: ${roles}` : ''}.`,
        'Include explicit instructions inside the `SKILL.md` so that whenever this skill runs inside Tofu:',
        `- First activate the temporary team with: \`tofu team start "${bp.name}" --reason "<short reason>"\` (this asks the user for confirmation unless auto-start is enabled; if the user declines, continue solo gracefully).`,
        '- Delegate work to the team roles using `tofu team ask <role> "<task>"` and `tofu team wait <id>`.',
        '- When the skill task finishes, tear down the temporary workers with: `tofu team disband` so the session returns cleanly to solo mode.',
      )
    }
    return lines.join('\n')
  })

  async function start() {
    if (!dev || !kind || busy) return
    busy = true
    error = ''
    try {
      const title = pickedBlueprint ? `Create skill · ${pickedBlueprint.name}` : 'Create skill'
      const { session } = await dev.api.createSession({
        project: 'scratch',
        title,
        agent: kind,
        model: model || undefined,
        effort: effort || undefined,
        mode: mode || undefined,
        task: starterPrompt,
      })
      await app.refreshDev(dev)
      app.route = { name: 'session', device: dev.url, id: session.id }
      onclose()
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      busy = false
    }
  }

  function onkey(e: KeyboardEvent) {
    if (e.defaultPrevented) return
    if (e.key === 'Escape') onclose()
  }
</script>

<svelte:window onkeydown={onkey} />

<div class="scrim" role="presentation" onclick={onclose}></div>
<div class="sheet surface" role="dialog" aria-label="Create a skill">
  <header>
    <div>
      <h3 class="title">Create a skill</h3>
      <p class="muted small sub">Save a quick /prompt in seconds, or design a full SKILL.md with an agent</p>
    </div>
    <button class="btn icon" title="Close" onclick={onclose}><Icon name="x" /></button>
  </header>

  <div class="body scroll">
    <div class="field-group">
      <div class="seg">
        <button type="button" class:sel={createMode === 'quick'} onclick={() => (createMode = 'quick')}>
          <Icon name="zap" size={14} />Quick prompt
        </button>
        <button type="button" class:sel={createMode === 'chat'} onclick={() => (createMode = 'chat')}>
          <Icon name="message-circle" size={14} />Design with agent
        </button>
      </div>
    </div>
    {#if online.length > 1}
      <div class="field-group">
        <span class="label">Device</span>
        <div class="seg">
          {#each online as d (d.url)}
            <button type="button" class:sel={d.url === dev?.url} onclick={() => (deviceURL = d.url)}>{d.name || d.url}</button>
          {/each}
        </div>
      </div>
    {/if}

    {#if !skillAgents.length}
      <p class="error">This device needs Claude Code or Antigravity enabled to create skills.</p>
    {:else if dev && createMode === 'quick'}
      <div class="field-group">
        <span class="label">Install for</span>
        <div class="seg">
          {#each skillAgents as k (k)}
            <button type="button" class:sel={quickTargets.includes(k)} onclick={() => toggleQuickTarget(k)}>
              <AgentIcon kind={k} size={14} />{kindLabel[k] ?? k}
            </button>
          {/each}
        </div>
      </div>
      <label class="field-group">
        <span class="label">Slash command name <span class="muted small">(saved as /{roleSlug(quickName) || 'name'})</span></span>
        <input class="field mono" placeholder="e.g. review-diff, fix-tests, game-balance" bind:value={quickName} />
      </label>
      <label class="field-group">
        <span class="label">When to trigger <span class="muted small">(optional)</span></span>
        <input class="field" placeholder="e.g. Review uncommitted changes for bugs and regressions" bind:value={quickDesc} />
      </label>
      <label class="field-group">
        <span class="label">Prompt instructions</span>
        <textarea
          class="field"
          rows="5"
          placeholder="Inspect git diff, list only real bugs or edge cases with file + line, and suggest the minimal fix."
          bind:value={quickBody}
        ></textarea>
      </label>
    {:else if dev}
      <div class="field-group">
        <span class="label">Agent to build it with</span>
        <div class="seg">
          {#each skillAgents as k (k)}
            <button
              type="button"
              class:sel={kind === k}
              onclick={() => {
                kind = k
                model = ''
                effort = ''
                mode = ''
              }}
            ><AgentIcon kind={k} size={14} />{kindLabel[k] ?? k}</button>
          {/each}
        </div>
        <AgentSpec {dev} {kind} bind:model bind:effort bind:mode />
      </div>

      <label class="field-group">
        <span class="label">Temporary Orchestra (Blueprint) <span class="muted small">(optional)</span></span>
        <select class="field" bind:value={blueprintId}>
          <option value="">None — Solo skill</option>
          {#each blueprints as b (b.id)}
            <option value={b.id}>{b.name} ({b.team.members.length - 1} roles)</option>
          {/each}
        </select>
        <span class="muted small">
          {#if pickedBlueprint}
            When this skill triggers, the agent can call <code>tofu team start "{pickedBlueprint.name}"</code> (asks confirmation unless auto-start is on) and <code>tofu team disband</code> when done.
          {:else}
            Pick a saved blueprint if you want this skill to spin up a temporary team when triggered.
          {/if}
        </span>
      </label>

      <label class="field-group">
        <span class="label">What should this skill do? <span class="muted small">(optional — you can also explain in chat)</span></span>
        <textarea
          class="field"
          rows="3"
          placeholder="e.g. When I ask to prepare a PR, review the diff, run tests, and write a concise PR description…"
          bind:value={idea}
        ></textarea>
      </label>

      <button type="button" class="linkish" aria-expanded={showPrompt} onclick={() => (showPrompt = !showPrompt)}>
        <Icon name={showPrompt ? 'chevron-down' : 'chevron-right'} size={12} /> What the agent gets
      </button>
      {#if showPrompt}<pre class="preview">{starterPrompt}</pre>{/if}
    {/if}

    {#if error}<p class="error">{error}</p>{/if}
  </div>

  <footer>
    <button type="button" class="btn" onclick={onclose}>Cancel</button>
    {#if createMode === 'quick'}
      <button type="button" class="btn primary" disabled={busy || !dev || !skillAgents.length || !quickName.trim() || !quickBody.trim()} onclick={saveQuick}>
        <Icon name="zap" size={14} /> {busy ? 'Saving…' : 'Save quick prompt'}
      </button>
    {:else}
      <button type="button" class="btn primary" disabled={busy || !dev || !skillAgents.length} onclick={start}>
        <Icon name="message-circle" size={14} /> {busy ? 'Opening chat…' : 'Start skill chat'}
      </button>
    {/if}
  </footer>
</div>

<style>
  .scrim {
    position: fixed;
    inset: 0;
    z-index: var(--z-sheet, 120);
    background: #2623222e;
    backdrop-filter: blur(1.5px);
  }
  .sheet {
    position: fixed;
    z-index: calc(var(--z-sheet, 120) + 1);
    top: 8vh;
    left: 50%;
    transform: translateX(-50%);
    width: min(560px, calc(100vw - 24px));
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
    align-items: flex-start;
    justify-content: space-between;
    gap: 12px;
    padding: 14px 12px 6px 20px;
  }
  h3 {
    margin: 0;
    font-size: 19px;
  }
  .sub {
    margin: 2px 0 0;
  }
  .body {
    flex: 1;
    min-height: 0;
    padding: 8px 20px 12px;
    display: flex;
    flex-direction: column;
    gap: 14px;
  }
  .field-group {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .seg button {
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }
  textarea.field {
    resize: vertical;
    padding: 8px 10px;
  }
  .small {
    font-size: 12px;
    line-height: 1.4;
  }
  .linkish {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    align-self: flex-start;
    padding: 2px 0;
    border: 0;
    background: none;
    color: var(--fg-soft);
    font-size: 12.5px;
    font-weight: 650;
  }
  .preview {
    margin: 0;
    padding: 10px 12px;
    max-height: 200px;
    overflow: auto;
    border-radius: 12px;
    background: var(--bg-hover);
    font-size: 11.5px;
    white-space: pre-wrap;
  }
  .error {
    margin: 0;
    color: var(--red);
    font-size: 13px;
  }
  footer {
    display: flex;
    align-items: center;
    justify-content: flex-end;
    gap: 8px;
    padding: 10px 20px 14px;
    border-top: 1px solid var(--line);
  }
  code {
    font-family: var(--font-mono);
    font-size: 11px;
    padding: 1px 4px;
    border-radius: 4px;
    background: var(--bg-hover);
  }
</style>
