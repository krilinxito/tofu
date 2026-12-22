<script lang="ts">
  import type { Dev } from '../state.svelte'
  import { choiceOf, groupModels, idFor } from '../efforts'
  import { efforts, modelsOf, modesFor } from '../models.svelte'

  // How an agent starts: its model, effort and, for agy, how much it may do
  // without asking (DESIGN §13.1). Empty = the agent's own default; it is
  // left undefined, so an org chart's members carry only what was picked.
  // An agy model listed once per effort is one model here, and its effort
  // picks the id: then `effort` stays empty, as the id says it (§9.3).
  let {
    dev,
    kind,
    model = $bindable(),
    effort = $bindable(),
    mode = $bindable(),
  }: { dev: Dev; kind: string; model?: string; effort?: string; mode?: string } = $props()
  const pick = (e: Event & { currentTarget: HTMLSelectElement }) => e.currentTarget.value || undefined

  const models = $derived(modelsOf(dev.api, dev.url, kind))
  const choices = $derived(groupModels(models))
  const at = $derived(choiceOf(choices, model))
  const known = $derived(!model || !!at.choice)
  // The efforts on offer: the model's own, or the agent's --effort levels.
  const levels = $derived(at.choice?.efforts.length ? at.choice.efforts : (efforts[kind] ?? []))
  const modeList = $derived(modesFor(kind))

  function pickModel(e: Event & { currentTarget: HTMLSelectElement }) {
    const c = choices.find((x) => x.key === e.currentTarget.value)
    model = c ? idFor(c, at.fixed ?? effort) : undefined
    if (c?.efforts.length) effort = undefined
  }
  function pickEffort(e: Event & { currentTarget: HTMLSelectElement }) {
    if (at.fixed && at.choice) model = idFor(at.choice, e.currentTarget.value)
    else effort = pick(e)
  }
  // Effort the agent doesn't take is dropped when the kind changes, and so
  // is one next to a model that fixes its own.
  $effect(() => {
    if (model && kind === 'opencode') model = undefined
    if (effort && (at.fixed || !(efforts[kind] ?? []).includes(effort))) effort = undefined
    if (mode && !modeList.some((m) => m.id === mode)) mode = undefined
  })
</script>

{#if kind === 'opencode'}
  <p class="muted hint">OpenCode runs in terminal view. Switch models inside it with <span class="mono">/models</span>.</p>
{:else if kind === 'codex'}
  <div class="spec">
    <label>
      <span class="label">Model (optional)</span>
      <input
        class="field"
        placeholder="Default (or e.g. gpt-5-codex, o4-mini)"
        value={model ?? ''}
        oninput={(e) => (model = e.currentTarget.value.trim() || undefined)}
      />
    </label>
  </div>
{:else if kind !== 'shell'}
  <div class="spec">
    <label>
      <span class="label">Model</span>
      <select class="field" value={at.choice?.key ?? model ?? ''} onchange={pickModel}>
        <option value="">Default</option>
        {#if !known}<option value={model}>{model}</option>{/if}
        {#each choices as c (c.key)}<option value={c.key}>{c.name}</option>{/each}
      </select>
    </label>
    {#if levels.length}
      <label>
        <span class="label">Effort</span>
        <select class="field" value={at.fixed ?? effort ?? ''} onchange={pickEffort}>
          {#if !at.fixed}<option value="">Default</option>{/if}
          {#each levels as e (e)}<option value={e}>{e}</option>{/each}
        </select>
      </label>
    {/if}
    {#if modeList.length}
      <label>
        <span class="label">Permissions</span>
        <select class="field" value={mode ?? ''} onchange={(e) => (mode = pick(e))}>
          {#each modeList as m (m.id)}<option value={m.id}>{m.name}</option>{/each}
        </select>
      </label>
    {/if}
  </div>
{/if}

<style>
  .spec {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(120px, 1fr));
    gap: 8px;
  }
  label {
    display: flex;
    flex-direction: column;
    gap: 3px;
    min-width: 0;
  }
  .label {
    font-size: 11px;
  }
  select,
  input {
    height: 34px;
    padding: 0 8px;
    min-width: 0;
  }
  .hint {
    margin: 0;
    font-size: 12px;
    line-height: 1.4;
  }
</style>
