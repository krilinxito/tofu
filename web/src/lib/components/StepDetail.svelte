<script lang="ts">
  import { diff, shots, stepTitle, type Step } from '../conversation'
  import type { Conversation } from '../reader.svelte'
  import type { Item } from '../types'
  import Markdown from './Markdown.svelte'
  import Shots from './Shots.svelte'

  // What a call was given and what came back.
  let { conv, step, running = false, tall = false }: { conv: Conversation; step: Step; running?: boolean; tall?: boolean } = $props()

  const t = $derived(step.item.tool)
  const pictures = $derived(shots(step.result, stepTitle(step)))
  // agy says "Showing binary file…" next to the image itself.
  const binary = $derived(pictures.length > 0 && !!step.result?.text?.startsWith('Showing binary file'))
  const MAX_LINES = 400
</script>

<div class="detail" class:tall>
  {#if !t}
    <div class="thought"><Markdown text={step.item.text ?? ''} /></div>
  {:else}
    {@render thoughts(step.before)}
    {#if t.edits?.length}
      {#each t.edits as e}
        {@const lines = diff(e.old, e.new)}
        <div class="code diff mono scroll">
          <div>
            {#each lines.slice(0, MAX_LINES) as l}<div class="dl" class:add={l.op === '+'} class:del={l.op === '-'}>{l.op} {l.text}</div>{/each}
          </div>
        </div>
        {#if lines.length > MAX_LINES}<p class="cut">{lines.length - MAX_LINES} more lines</p>{/if}
      {/each}
    {:else if t.detail}
      <pre class="code mono scroll">{t.detail}</pre>
    {/if}
    {#if step.result?.text && !binary && !(t.edits?.length && !step.result.error)}
      <pre class="code out mono scroll" class:err={step.result.error}>{step.result.text}</pre>
    {:else if running}
      <p class="cut">Running…</p>
    {/if}
    {#if pictures.length}<Shots {conv} shots={pictures} big />{/if}
    {#if step.result?.cut || step.item.cut}<p class="cut">Shortened. The terminal has the rest.</p>{/if}
    {@render thoughts(step.after)}
  {/if}
</div>

{#snippet thoughts(items: Item[] | undefined)}
  {#each items ?? [] as x (x.id)}<div class="thought"><Markdown text={x.text ?? ''} /></div>{/each}
{/snippet}

<style>
  .detail {
    display: flex;
    flex-direction: column;
    gap: 6px;
    min-width: 0;
  }
  .code {
    margin: 0;
    padding: 8px 12px;
    max-height: 320px;
    border-radius: var(--r);
    background: var(--bg-side);
    font-size: 12px;
    line-height: 1.5;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .out {
    color: var(--fg-soft);
  }
  .err {
    color: var(--red);
  }
  .diff {
    padding: 8px 0;
    white-space: pre;
    overflow-wrap: normal;
  }
  .diff > div {
    width: max-content;
    min-width: 100%;
  }
  .dl {
    padding: 0 12px;
    min-height: 1.5em;
    color: var(--fg-soft);
  }
  .dl.add {
    color: var(--fg);
    background: color-mix(in srgb, var(--green) 16%, transparent);
  }
  .dl.del {
    color: var(--fg);
    background: color-mix(in srgb, var(--red) 14%, transparent);
  }
  .thought {
    font-size: 13.5px;
    color: var(--fg-soft);
  }
  .cut {
    margin: 0;
    font-size: 12px;
    color: var(--muted);
  }
  /* In the side panel, the panel is what scrolls. */
  .tall .code {
    max-height: none;
  }
</style>
