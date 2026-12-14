<script lang="ts">
  import { changes, stepShots, stepTitle, summary, type Step } from '../conversation'
  import type { IconName } from '../icons'
  import type { Conversation } from '../reader.svelte'
  import Icon from './Icon.svelte'
  import Shots from './Shots.svelte'
  import StepDetail from './StepDetail.svelte'

  // What an agent did between two messages: one line per call, folded into
  // a summary when there are many. Details open below, or wherever `onpick`
  // shows them. Images are always in sight.
  let {
    conv, steps, live = false, tail = 1, picked, onpick,
  }: {
    conv: Conversation
    steps: Step[]
    live?: boolean
    tail?: number // how many of the latest calls stay visible while it works
    picked?: string
    onpick?: (id: string) => void
  } = $props()

  const FOLD = 3
  let unfolded = $state(false)
  let open = $state<Record<string, boolean>>({})

  const folds = $derived(steps.length > (live ? Math.max(FOLD, tail) : FOLD))
  // An open step shows its own.
  const pictures = $derived(stepShots(onpick ? steps : steps.filter((s) => !open[s.item.id])))
  const shown = $derived(!folds || unfolded ? steps : live ? steps.slice(-tail) : [])

  const icon: Record<string, IconName> = {
    run: 'terminal', read: 'file-text', edit: 'pencil', write: 'pencil', search: 'search', web: 'globe',
    agent: 'bot', ask: 'message-circle-question', plan: 'list-checks', steps: 'list-checks',
  }

  function tap(id: string) {
    if (onpick) onpick(id)
    else open[id] = !open[id]
  }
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
    <button class="line" class:picked={picked === s.item.id} aria-expanded={onpick ? picked === s.item.id : !!open[s.item.id]} onclick={() => tap(s.item.id)}>
      <Icon name={t ? (icon[t.kind] ?? 'wrench') : 'ellipsis'} size={14} />
      <span class="text" class:running>{stepTitle(s)}</span>
      {#if n}<span class="n mono"><span class="add">+{n.add}</span> <span class="del">−{n.del}</span></span>{/if}
      {#if s.result?.error}<span class="bad">{s.result.text === 'You said no' ? 'declined' : 'failed'}</span>{/if}
    </button>
    {#if !onpick && open[s.item.id]}<div class="detail"><StepDetail {conv} step={s} {running} /></div>{/if}
  {/each}
  {#if pictures.length}<div class="pictures"><Shots {conv} shots={pictures} /></div>{/if}
</div>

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
  .picked {
    background: var(--bg-active);
    color: var(--fg);
  }
  .detail {
    margin: 2px 0 10px 23px;
  }
  .pictures {
    margin: 6px 0 2px;
  }
</style>
