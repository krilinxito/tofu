<script lang="ts">
  import { changes, diff, stepTitle, summary, type Step } from '../conversation'
  import type { IconName } from '../icons'
  import type { Item } from '../types'
  import Icon from './Icon.svelte'
  import Markdown from './Markdown.svelte'

  // What an agent did between two messages: one line per call, folded into
  // a summary when there are many.
  let { steps, live = false }: { steps: Step[]; live?: boolean } = $props()

  const FOLD = 3
  let unfolded = $state(false)
  let open = $state<Record<string, boolean>>({})

  const folds = $derived(steps.length > FOLD)
  // While it works, the latest call stays visible under the summary.
  const shown = $derived(!folds || unfolded ? steps : live ? steps.slice(-1) : [])

  const icon: Record<string, IconName> = {
    run: 'terminal', read: 'file-text', edit: 'pencil', write: 'pencil', search: 'search', web: 'globe',
    agent: 'bot', ask: 'message-circle-question', plan: 'list-checks', steps: 'list-checks',
  }
  const MAX_LINES = 400
</script>

<div class="work">
  {#if folds}
    <button class="line sum" aria-expanded={unfolded} onclick={() => (unfolded = !unfolded)}>
      <Icon name={unfolded ? 'chevron-down' : 'chevron-right'} size={14} />
      <span class="text">{summary(steps)}</span>
    </button>
  {/if}
  {#each shown as s (s.item.id)}
    {@const t = s.item.tool}
    {@const n = changes(t)}
    {@const running = live && !!t && !s.result}
    <button class="line" aria-expanded={!!open[s.item.id]} onclick={() => (open[s.item.id] = !open[s.item.id])}>
      <Icon name={t ? (icon[t.kind] ?? 'wrench') : 'ellipsis'} size={14} />
      <span class="text" class:running>{stepTitle(s)}</span>
      {#if n}<span class="n mono"><span class="add">+{n.add}</span> <span class="del">−{n.del}</span></span>{/if}
      {#if s.result?.error}<span class="bad">{s.result.text === 'You said no' ? 'declined' : 'failed'}</span>{/if}
    </button>
    {#if open[s.item.id]}
      <div class="detail">
        {#if !t}
          <div class="thought"><Markdown text={s.item.text ?? ''} /></div>
        {:else}
          {@render thoughts(s.before)}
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
          {:else if t.steps?.length}
            <ul class="todo">
              {#each t.steps as x}<li class={x.state}>{x.title}</li>{/each}
            </ul>
          {:else if t.detail}
            <pre class="code mono scroll">{t.detail}</pre>
          {/if}
          {#if s.result?.text && !(t.edits?.length && !s.result.error)}
            <pre class="code out mono scroll" class:err={s.result.error}>{s.result.text}</pre>
          {:else if running}
            <p class="cut">Running…</p>
          {/if}
          {#if s.result?.cut || s.item.cut}<p class="cut">Shortened. The terminal has the rest.</p>{/if}
          {@render thoughts(s.after)}
        {/if}
      </div>
    {/if}
  {/each}
</div>

{#snippet thoughts(items: Item[] | undefined)}
  {#each items ?? [] as x (x.id)}<div class="thought"><Markdown text={x.text ?? ''} /></div>{/each}
{/snippet}

<style>
  .work {
    display: flex;
    flex-direction: column;
    align-items: stretch;
  }
  .line {
    display: flex;
    align-items: center;
    gap: 9px;
    min-height: 30px;
    padding: 3px 8px;
    margin: 0 -8px;
    border: 0;
    border-radius: 8px;
    background: none;
    color: var(--muted);
    font-size: 13.5px;
    font-weight: 600;
    text-align: left;
    min-width: 0;
  }
  .line:hover {
    background: var(--bg-hover);
    color: var(--fg-soft);
  }
  .text {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .running {
    color: var(--blue);
  }
  .n {
    flex: none;
    font-size: 12px;
  }
  .add {
    color: var(--green);
  }
  .del {
    color: var(--red);
  }
  .bad {
    flex: none;
    font-size: 12px;
    color: var(--red);
  }
  .detail {
    display: flex;
    flex-direction: column;
    gap: 6px;
    margin: 2px 0 10px 23px;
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
  .todo {
    margin: 0;
    padding: 0;
    list-style: none;
    font-size: 13.5px;
  }
  .todo li::before {
    content: '○';
    display: inline-block;
    width: 1.5em;
    color: var(--muted);
  }
  .todo .completed {
    color: var(--muted);
  }
  .todo .completed::before {
    content: '●';
  }
  .todo .in_progress::before {
    content: '◐';
    color: var(--blue);
  }
</style>
