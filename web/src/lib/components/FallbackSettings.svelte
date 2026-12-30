<script lang="ts">
  import Loading from './Loading.svelte'
  import AgentIcon from './AgentIcon.svelte'
  import AgentSpec from './AgentSpec.svelte'
  import Icon from './Icon.svelte'
  import { app } from '../state.svelte'
  import { kindLabel } from '../sessions'
  import { modelsOf } from '../models.svelte'
  import {
    FALLBACK_KINDS,
    cloneFallback,
    formatTargetLabel,
    modelFilterPresets,
    normalizeFallback,
    starterPresets,
  } from '../fallback'
  import type { Daemon } from '../api'
  import type { FallbackMode, FallbackRule, FallbackSettings, Model } from '../types'

  let url = $state(app.devices[0]?.url ?? '')
  const dev = $derived(app.dev(url) ?? app.devices[0])
  const api = $derived(dev?.api)

  let saved = $state<FallbackSettings | null>(null)
  let draft = $state<FallbackSettings | null>(null)
  let from: Daemon | undefined
  let busy = $state(false)
  let savedFlash = $state(false)
  let error = $state('')

  const installedKinds = $derived((dev?.info?.agents ?? []).filter((k) => k !== 'shell'))
  const allKinds = $derived(
    installedKinds.length ? installedKinds : [...FALLBACK_KINDS],
  )

  // Warm model catalogs for installed kinds so presets & pickers show real model IDs.
  const modelsByKind = $derived.by(() => {
    const out: Record<string, Model[]> = {}
    if (!dev) return out
    for (const k of allKinds) {
      if (k === 'claude' || k === 'agy' || k === 'opencode') out[k] = modelsOf(dev.api, dev.url, k)
    }
    return out
  })

  const presets = $derived(starterPresets(installedKinds, modelsByKind))
  const dirty = $derived(!!saved && !!draft && JSON.stringify(saved) !== JSON.stringify(draft))

  const modeLabels: [FallbackMode, string][] = [
    ['off', 'Manual only'],
    ['factory', 'Factory only'],
    ['both', 'Co-Pilot & Factory'],
  ]

  function loadInto(raw: FallbackSettings | undefined) {
    const norm = normalizeFallback(raw)
    saved = cloneFallback(norm)
    draft = cloneFallback(norm)
  }

  $effect(() => {
    const a = api
    void app.wake
    if (!a) return
    let live = true
    if (a !== from) {
      saved = null
      draft = null
      error = ''
    }
    from = a
    a.settings()
      .then((x) => {
        if (!live) return
        if (!dirty || !draft) loadInto(x.fallback)
      })
      .catch(() => {
        if (live) {
          saved = null
          draft = null
        }
      })
    return () => {
      live = false
    }
  })

  function pickOtherKind(fromKind: string): string {
    return allKinds.find((k) => k !== fromKind) ?? allKinds[0] ?? 'agy'
  }

  function addRule(rule?: FallbackRule) {
    if (!draft || draft.rules.length >= 20) return
    const fk = rule?.from_kind ?? allKinds[0] ?? 'claude'
    const next: FallbackRule = rule
      ? {
          from_kind: rule.from_kind,
          from_model: rule.from_model || undefined,
          chain: rule.chain.map((t) => ({ ...t })),
        }
      : {
          from_kind: fk,
          from_model: fk === 'claude' ? 'opus' : undefined,
          chain: [{ kind: pickOtherKind(fk) }],
        }
    draft = { ...draft, rules: [...draft.rules, next] }
  }

  function removeRule(idx: number) {
    if (!draft) return
    draft = { ...draft, rules: draft.rules.filter((_, i) => i !== idx) }
  }

  function changeFromKind(idx: number, kind: string) {
    if (!draft) return
    draft.rules[idx].from_kind = kind
    draft.rules[idx].from_model = undefined
  }

  function addStep(rIdx: number) {
    if (!draft) return
    const r = draft.rules[rIdx]
    if (r.chain.length >= 6) return
    const used = new Set([r.from_kind, ...r.chain.map((t) => t.kind)])
    const nextKind = allKinds.find((k) => !used.has(k)) ?? pickOtherKind(r.from_kind)
    r.chain = [...r.chain, { kind: nextKind }]
  }

  function removeStep(rIdx: number, sIdx: number) {
    if (!draft) return
    const r = draft.rules[rIdx]
    if (r.chain.length <= 1) return
    r.chain = r.chain.filter((_, i) => i !== sIdx)
  }

  function moveStep(rIdx: number, sIdx: number, dir: -1 | 1) {
    if (!draft) return
    const r = draft.rules[rIdx]
    const to = sIdx + dir
    if (to < 0 || to >= r.chain.length) return
    const copy = [...r.chain]
    ;[copy[sIdx], copy[to]] = [copy[to], copy[sIdx]]
    r.chain = copy
  }

  function changeStepKind(rIdx: number, sIdx: number, kind: string) {
    if (!draft) return
    draft.rules[rIdx].chain[sIdx] = { kind }
  }

  function hasMatchingRule(r: FallbackRule): boolean {
    if (!draft) return false
    return draft.rules.some(
      (x) =>
        x.from_kind.toLowerCase() === r.from_kind.toLowerCase() &&
        (x.from_model ?? '').toLowerCase() === (r.from_model ?? '').toLowerCase(),
    )
  }

  async function save() {
    if (!api || !draft) return
    error = ''
    busy = true
    try {
      const cleaned = normalizeFallback(draft)
      const res = await api.changeSettings({ fallback: cleaned })
      loadInto(res.fallback)
      savedFlash = true
      setTimeout(() => (savedFlash = false), 2200)
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      busy = false
    }
  }

  function reset() {
    if (!saved) return
    draft = cloneFallback(saved)
    error = ''
  }

  const statusTag = $derived.by(() => {
    if (!draft) return ''
    if (draft.mode === 'off') return 'Manual only'
    if (!draft.rules.length) return 'No rules yet'
    return draft.mode === 'both' ? 'Co-Pilot & Factory' : 'Factory only'
  })
</script>

{#if dev}
  <section class="fb-section">
    <div class="head-row">
      <h3 class="label">Agent Relay &amp; Fallback Chains</h3>
      {#if draft}
        <span class="hanko mono" class:active={draft.mode !== 'off' && draft.rules.length > 0}>{statusTag}</span>
      {/if}
    </div>
    <p class="hint">
      When an agent hits its 5h quota cap or crashes mid-task, Tofu launches the first backup model whose provider still has free 5h quota — keeping the same worktree, team role, and a compact handoff brief.
    </p>

    {#if app.devices.length > 1}
      <div class="seg dev-seg">
        {#each app.devices as d (d.url)}
          <button class:sel={d.url === dev.url} onclick={() => (url = d.url)}>{d.name || d.url}</button>
        {/each}
      </div>
    {/if}

    {#if draft}
      <div class="controls">
        <div class="ctrl-block">
          <span class="sub-lbl">Auto-relay mode</span>
          <div class="seg" role="radiogroup" aria-label="Auto-relay mode">
            {#each modeLabels as [m, lbl] (m)}
              <button
                type="button"
                role="radio"
                aria-checked={draft.mode === m}
                class:sel={draft.mode === m}
                onclick={() => (draft!.mode = m)}
              >
                {lbl}
              </button>
            {/each}
          </div>
        </div>

        <div class="triggers">
          <label class="check">
            <input type="checkbox" bind:checked={draft.on_quota} disabled={draft.mode === 'off'} />
            <span>On 5h quota / Sleep Safe cap</span>
          </label>
          <label class="check">
            <input type="checkbox" bind:checked={draft.on_error} disabled={draft.mode === 'off'} />
            <span>On error or crash</span>
          </label>
          <label class="hops">
            <span class="muted small">Max hops</span>
            <select class="field hops-sel" bind:value={draft.max_hops} disabled={draft.mode === 'off'}>
              <option value={1}>1</option>
              <option value={2}>2</option>
              <option value={3}>3</option>
              <option value={4}>4</option>
            </select>
          </label>
        </div>
      </div>

      <div class="rules">
        {#each draft.rules as rule, rIdx (rIdx)}
          {@const filterPresets = modelFilterPresets(rule.from_kind)}
          {@const presetValues = filterPresets.map((p) => p.value)}
          {@const isCustomFilter = !!rule.from_model && !presetValues.includes(rule.from_model)}
          <div class="rule-card">
            <div class="rule-when">
              <span class="when-tag mono">WHEN</span>
              <span class="kind-ico"><AgentIcon kind={rule.from_kind} size={15} /></span>
              <select
                class="field kind-sel"
                aria-label="Source provider"
                value={rule.from_kind}
                onchange={(e) => changeFromKind(rIdx, e.currentTarget.value)}
              >
                {#each FALLBACK_KINDS as k (k)}
                  <option value={k}>{kindLabel[k] ?? k}</option>
                {/each}
              </select>
              <select
                class="field filter-sel"
                aria-label="Source model filter"
                value={isCustomFilter ? '__custom__' : (rule.from_model ?? '')}
                onchange={(e) => {
                  const v = e.currentTarget.value
                  if (v === '__custom__') rule.from_model = rule.from_model || 'opus'
                  else rule.from_model = v || undefined
                }}
              >
                {#each filterPresets as p (p.value)}
                  <option value={p.value}>{p.label}</option>
                {/each}
                <option value="__custom__">Custom match…</option>
              </select>
              {#if isCustomFilter}
                <input
                  class="field custom-in mono"
                  placeholder="substring, e.g. opus"
                  value={rule.from_model ?? ''}
                  oninput={(e) => (rule.from_model = e.currentTarget.value.trim() || undefined)}
                />
              {/if}
              <span class="grow"></span>
              <button
                type="button"
                class="btn icon danger"
                title="Remove rule"
                onclick={() => removeRule(rIdx)}
              >
                <Icon name="trash-2" size={14} />
              </button>
            </div>

            <div class="rule-chain">
              <span class="chain-lbl">Replace with (first with free 5h quota):</span>
              {#each rule.chain as step, sIdx (sIdx)}
                <div class="step-row">
                  <div class="step-head">
                    <span class="step-num mono">{sIdx + 1}</span>
                    <AgentIcon kind={step.kind} size={14} />
                    <select
                      class="field step-kind"
                      aria-label="Backup provider"
                      value={step.kind}
                      onchange={(e) => changeStepKind(rIdx, sIdx, e.currentTarget.value)}
                    >
                      {#each FALLBACK_KINDS as k (k)}
                        <option value={k}>{kindLabel[k] ?? k}{installedKinds.length && !installedKinds.includes(k) ? ' (not installed)' : ''}</option>
                      {/each}
                    </select>
                    <span class="step-summary muted small">
                      {formatTargetLabel(step, modelsByKind[step.kind])}
                    </span>
                    <span class="grow"></span>
                    <button
                      type="button"
                      class="btn icon tiny-btn"
                      title="Move up"
                      disabled={sIdx === 0}
                      onclick={() => moveStep(rIdx, sIdx, -1)}
                    >
                      <Icon name="arrow-up" size={12} />
                    </button>
                    <button
                      type="button"
                      class="btn icon tiny-btn"
                      title="Move down"
                      disabled={sIdx === rule.chain.length - 1}
                      onclick={() => moveStep(rIdx, sIdx, 1)}
                    >
                      <Icon name="arrow-down" size={12} />
                    </button>
                    <button
                      type="button"
                      class="btn icon tiny-btn danger"
                      title="Remove backup step"
                      disabled={rule.chain.length <= 1}
                      onclick={() => removeStep(rIdx, sIdx)}
                    >
                      <Icon name="x" size={12} />
                    </button>
                  </div>
                  <div class="step-spec">
                    <AgentSpec
                      {dev}
                      kind={step.kind}
                      bind:model={step.model}
                      bind:effort={step.effort}
                      bind:mode={step.mode}
                    />
                  </div>
                </div>
              {/each}
              {#if rule.chain.length < 6}
                <button type="button" class="linkish" onclick={() => addStep(rIdx)}>
                  <Icon name="plus" size={12} />Add next fallback step
                </button>
              {/if}
            </div>
          </div>
        {/each}
      </div>

      <div class="add-row">
        <button type="button" class="btn outline" disabled={draft.rules.length >= 20} onclick={() => addRule()}>
          <Icon name="plus" size={14} />Add rule
        </button>
        {#each presets as p (p.id)}
          {#if !hasMatchingRule(p.rule)}
            <button type="button" class="preset-btn" title={p.detail} onclick={() => addRule(p.rule)}>
              <Icon name="zap" size={12} />{p.label}
            </button>
          {/if}
        {/each}
      </div>

      <div class="save-bar">
        <button type="button" class="btn primary" disabled={busy || !dirty} onclick={save}>
          {busy ? 'Saving…' : 'Save fallback rules'}
        </button>
        {#if dirty}
          <button type="button" class="btn" disabled={busy} onclick={reset}>Reset</button>
        {/if}
        {#if savedFlash}
          <span class="saved-tag mono"><Icon name="check" size={12} />Saved</span>
        {/if}
      </div>

      {#if error}<p class="error">{error}</p>{/if}
    {:else if dev.online === false}
      <p class="hint">{dev.name} is unreachable.</p>
    {:else}
      <Loading />
    {/if}
  </section>
{/if}

<style>
  .fb-section {
    padding: 18px 0;
    border-top: 1px solid var(--line);
  }
  .head-row {
    display: flex;
    align-items: center;
    gap: 8px;
    margin-bottom: 6px;
  }
  h3 {
    margin: 0;
    font-weight: 500;
  }
  .hanko {
    font-size: 10px;
    font-weight: 800;
    letter-spacing: 0.05em;
    text-transform: uppercase;
    padding: 1px 6px;
    border-radius: 3px;
    border: 1px solid var(--line-strong);
    border-bottom: 2px solid var(--muted);
    background: var(--bg-raise);
    color: var(--muted);
  }
  .hanko.active {
    border-color: color-mix(in srgb, var(--green) 48%, var(--line));
    border-bottom-color: var(--green);
    background: color-mix(in srgb, var(--green) 9%, var(--bg-raise));
    color: var(--green);
  }
  .hint {
    margin: 0 0 12px;
    font-size: 12.5px;
    line-height: 1.45;
    color: var(--muted);
  }
  .dev-seg {
    margin-bottom: 12px;
  }
  .controls {
    display: flex;
    flex-direction: column;
    gap: 10px;
    margin-bottom: 14px;
  }
  .ctrl-block {
    display: flex;
    flex-direction: column;
    gap: 5px;
  }
  .sub-lbl {
    font-size: 11.5px;
    font-weight: 600;
    color: var(--muted);
    text-transform: uppercase;
    letter-spacing: 0.04em;
  }
  .triggers {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 10px 16px;
  }
  .check {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font-size: 13px;
    cursor: pointer;
  }
  .hops {
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }
  .hops-sel {
    height: 30px;
    width: 58px;
    padding: 0 6px;
  }
  .rules {
    display: flex;
    flex-direction: column;
    gap: 12px;
    margin-bottom: 12px;
  }
  .rule-card {
    border: 1px solid var(--line);
    border-bottom: 2px solid var(--line-strong);
    border-radius: 6px;
    background: var(--bg-raise);
    padding: 10px 12px;
    display: flex;
    flex-direction: column;
    gap: 10px;
  }
  .rule-when {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
    padding-bottom: 8px;
    border-bottom: 1px solid var(--line);
  }
  .when-tag {
    font-size: 10px;
    font-weight: 800;
    letter-spacing: 0.05em;
    padding: 2px 5px;
    border-radius: 3px;
    border: 1px solid color-mix(in srgb, var(--amber) 45%, var(--line));
    border-bottom: 2px solid var(--amber);
    color: var(--amber);
    background: color-mix(in srgb, var(--amber) 8%, var(--bg));
  }
  .kind-ico {
    display: inline-flex;
    align-items: center;
  }
  .kind-sel {
    height: 32px;
    padding: 0 8px;
    width: auto;
  }
  .filter-sel {
    height: 32px;
    padding: 0 8px;
    width: auto;
    max-width: 210px;
  }
  .custom-in {
    height: 32px;
    padding: 0 8px;
    width: 130px;
    font-size: 12.5px;
  }
  .grow {
    flex: 1;
  }
  .rule-chain {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .chain-lbl {
    font-size: 11.5px;
    color: var(--muted);
    font-weight: 600;
  }
  .step-row {
    border: 1px solid var(--line);
    border-radius: 5px;
    background: var(--bg);
    padding: 8px 10px;
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .step-head {
    display: flex;
    align-items: center;
    gap: 6px;
  }
  .step-num {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 19px;
    height: 19px;
    border-radius: 3px;
    border: 1px solid var(--line-strong);
    background: var(--bg-side);
    font-size: 11px;
    font-weight: 700;
    color: var(--fg-soft);
    flex: none;
  }
  .step-kind {
    height: 30px;
    padding: 0 7px;
    width: auto;
  }
  .step-summary {
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .step-spec {
    padding-left: 25px;
  }
  .tiny-btn {
    width: 24px;
    height: 24px;
  }
  .linkish {
    align-self: flex-start;
    display: inline-flex;
    align-items: center;
    gap: 5px;
    padding: 2px 4px;
    border: 0;
    background: none;
    color: var(--fg-soft);
    font-size: 12.5px;
    font-weight: 600;
    cursor: pointer;
  }
  .linkish:hover {
    color: var(--fg);
  }
  .add-row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
    margin-bottom: 12px;
  }
  .preset-btn {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    height: 32px;
    padding: 0 10px;
    border-radius: 5px;
    border: 1px dashed var(--line-strong);
    background: var(--bg-side);
    color: var(--fg-soft);
    font-size: 12px;
    font-weight: 600;
    cursor: pointer;
  }
  .preset-btn:hover {
    border-style: solid;
    color: var(--fg);
    background: var(--bg-hover);
  }
  .save-bar {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .saved-tag {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    font-size: 11.5px;
    font-weight: 700;
    color: var(--green);
  }
  .small {
    font-size: 12px;
  }
  .error {
    color: var(--red);
    font-size: 13px;
    margin: 8px 0 0;
  }
</style>
