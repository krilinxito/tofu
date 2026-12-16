<script lang="ts">
  import type { Dev } from '../state.svelte'
  import { efforts, modelsOf, modes } from '../models.svelte'

  // How an agent starts: its model, effort and, for agy, how much it may do
  // without asking (DESIGN §13.1). Empty = the agent's own default; it is
  // left undefined, so an org chart's members carry only what was picked.
  let {
    dev,
    kind,
    model = $bindable(),
    effort = $bindable(),
    mode = $bindable(),
  }: { dev: Dev; kind: string; model?: string; effort?: string; mode?: string } = $props()
  const pick = (e: Event & { currentTarget: HTMLSelectElement }) => e.currentTarget.value || undefined

  const models = $derived(modelsOf(dev.api, dev.url, kind))
  const known = $derived(!model || models.some((m) => m.id === model))
  // Effort the agent doesn't take is dropped when the kind changes.
  $effect(() => {
    if (effort && !(efforts[kind] ?? []).includes(effort)) effort = undefined
    if (mode && kind !== 'agy') mode = undefined
  })
</script>

{#if kind !== 'shell'}
  <div class="spec">
    <label>
      <span class="label">Model</span>
      <select class="field" value={model ?? ''} onchange={(e) => (model = pick(e))}>
        <option value="">Default</option>
        {#if !known}<option value={model}>{model}</option>{/if}
        {#each models as m (m.id)}<option value={m.id}>{m.name}</option>{/each}
      </select>
    </label>
    <label>
      <span class="label">Effort</span>
      <select class="field" value={effort ?? ''} onchange={(e) => (effort = pick(e))}>
        <option value="">Default</option>
        {#each efforts[kind] ?? [] as e (e)}<option value={e}>{e}</option>{/each}
      </select>
    </label>
    {#if kind === 'agy'}
      <label>
        <span class="label">Permissions</span>
        <select class="field" value={mode ?? ''} onchange={(e) => (mode = pick(e))}>
          {#each modes as m (m.id)}<option value={m.id}>{m.name}</option>{/each}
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
  select {
    height: 34px;
    padding: 0 8px;
    min-width: 0;
  }
</style>
