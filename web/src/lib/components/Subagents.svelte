<script lang="ts">
  import { ago } from '../sessions'
  import type { Budget, Subagent } from '../types'
  import { pct, short, subOver, tokenCount } from '../usage'
  import ContextMeter from './ContextMeter.svelte'
  import Dot from './Dot.svelte'
  import Icon from './Icon.svelte'

  // An agent's subagents (DESIGN §9.5, §13.1): a line that opens into one
  // row per subagent, and each row into its task, context window and tokens.
  let { subs, open, onopen, budget }: { subs: Subagent[]; open?: string; onopen: (id: string) => void; budget?: Budget } =
    $props()

  const label = (s: Subagent) => s.type || 'Subagent'
  // Running first; finished ones stay a while, dimmed.
  const running = $derived(subs.filter((s) => !s.ended_at))
  const shown = $derived([...running, ...subs.filter((s) => s.ended_at).reverse()])

  // Open by itself while something runs, until the user says otherwise.
  let unfolded = $state<boolean | null>(null)
  const expanded = $derived(unfolded ?? running.length > 0)
  let detail = $state('')
  const took = (s: Subagent) => (s.ended_at ? `done ${ago(s.ended_at)} ago` : `running ${ago(s.started_at)}`)
</script>

{#if shown.length}
  <div class="subs" class:expanded>
    <button class="head" aria-expanded={expanded} onclick={() => (unfolded = !expanded)}>
      <Icon name={expanded ? 'chevron-down' : 'chevron-right'} size={12} />
      <Icon name="bot" size={14} />
      <span>Subagents</span>
      <span class="muted">
        {running.length ? `${running.length} running` : ''}{running.length && shown.length > running.length ? ' · ' : ''}{shown.length >
        running.length
          ? `${shown.length - running.length} done`
          : ''}
      </span>
      {#if !expanded}
        <span class="dots">
          {#each shown.slice(0, 8) as s (s.id)}<Dot state={s.ended_at ? 'ended' : 'working'} />{/each}
        </span>
      {/if}
    </button>

    {#if expanded}
      <div class="list scroll">
        {#each shown as s (s.id)}
          {@const over = subOver(s, budget)}
          {@const isOpen = detail === s.id}
          <div class="sub" class:done={!!s.ended_at} class:reading={open === s.id} class:over>
            <button class="row" aria-expanded={isOpen} onclick={() => (detail = isOpen ? '' : s.id)}>
              <Dot state={s.ended_at ? 'ended' : 'working'} />
              <span class="name">{label(s)}</span>
              <span class="task muted">{s.description}</span>
              <span class="grow"></span>
              <ContextMeter c={s.context} compact />
              <span class="tok muted" title="Tokens, all calls">{s.usage ? tokenCount(s.usage.tokens) : '—'}</span>
              <Icon name={isOpen ? 'chevron-down' : 'chevron-right'} size={12} />
            </button>
            {#if isOpen}
              <div class="detail">
                {#if s.description}<p class="desc">{s.description}</p>{/if}
                <dl>
                  <dt>Status</dt>
                  <dd>{took(s)}</dd>
                  <dt>Context</dt>
                  <dd><ContextMeter c={s.context} /></dd>
                  {#if s.usage}
                    {@const t = s.usage.tokens}
                    <dt>Tokens</dt>
                    <dd class="mono">
                      {short(t.input)} in · {short(t.output)} out · {short(t.cache_read)} cache read · {short(t.cache_write)} cache write
                    </dd>
                    <dt>5-hour window</dt>
                    <dd class:warn={over}>≈ {pct(s.usage.share_5h)}{over ? ' · past the warning for each subagent' : ''}</dd>
                  {/if}
                </dl>
                <button class="btn outline read" onclick={() => onopen(s.id)}>
                  <Icon name="message-circle" size={14} />
                  {open === s.id ? 'Close its conversation' : 'Read its conversation'}
                </button>
              </div>
            {/if}
          </div>
        {/each}
      </div>
    {/if}
  </div>
{/if}

<style>
  .subs {
    flex: none;
    font-size: 12.5px;
    color: var(--fg-soft);
    background: var(--term-bg);
    border-bottom: 1px solid var(--line);
  }
  .head {
    display: flex;
    align-items: center;
    gap: 7px;
    width: 100%;
    padding: 5px 12px;
    border: 0;
    background: none;
    color: inherit;
    font-weight: 700;
    text-align: left;
  }
  .head:hover {
    color: var(--fg);
  }
  .dots {
    display: inline-flex;
    gap: 4px;
    margin-left: 4px;
  }
  .list {
    max-height: min(46vh, 420px);
    padding: 0 6px 6px;
  }
  .sub {
    border-radius: 10px;
  }
  .sub.reading {
    background: var(--bg-hover);
  }
  .row {
    display: flex;
    align-items: center;
    gap: 8px;
    width: 100%;
    min-width: 0;
    padding: 5px 8px;
    border: 0;
    border-radius: 10px;
    background: none;
    color: inherit;
    text-align: left;
  }
  .row:hover {
    background: var(--bg-hover);
  }
  .name {
    flex: none;
    font-weight: 700;
    color: var(--fg);
  }
  .done .name {
    color: var(--fg-soft);
  }
  .task {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .grow {
    flex: 1;
  }
  .tok {
    flex: none;
    min-width: 34px;
    text-align: right;
    font-variant-numeric: tabular-nums;
  }
  .over .tok,
  .warn {
    color: var(--amber);
  }
  .detail {
    padding: 2px 10px 10px 28px;
  }
  .desc {
    margin: 0 0 8px;
    color: var(--fg);
    white-space: pre-wrap;
  }
  dl {
    display: grid;
    grid-template-columns: max-content 1fr;
    gap: 4px 14px;
    margin: 0 0 10px;
  }
  dt {
    color: var(--muted);
  }
  dd {
    margin: 0;
    min-width: 0;
  }
  .mono {
    font-size: 11.5px;
  }
  .read {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    height: 28px;
    font-size: 12.5px;
  }
  @media (max-width: 760px) {
    .task {
      display: none;
    }
  }
</style>
