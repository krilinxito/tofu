<script lang="ts">
  import type { Answer, Prompt } from '../types'
  import Icon from './Icon.svelte'

  // The question an agent is asking in its terminal (DESIGN §9.6).
  let {
    prompt,
    busy,
    onanswer,
    onautotrust,
  }: {
    prompt: Prompt
    busy: boolean
    onanswer: (a: Answer) => void
    onautotrust?: (option: number) => void
  } = $props()

  // Strict match for "Do you trust this folder?" startup screens when auto-trust is off.
  const trustOption = $derived.by(() => {
    if (prompt.multi || prompt.options.length < 2) return -1
    const text = `${prompt.title ?? ''}\n${prompt.body ?? ''}`.toLowerCase()
    if (!text.includes('trust') || !/(folder|workspace|directory|project)/.test(text)) return -1
    const idx = prompt.options.findIndex((o) => {
      if (o.check || o.input) return false
      const l = o.label.trim().toLowerCase()
      return (l.startsWith('yes') && (l.includes('trust') || l.includes('proceed'))) || l.startsWith('trust ') || l === 'trust'
    })
    return idx
  })

  let writing = $state(-1) // the option whose text is being written
  let text = $state('')

  // Another question: forget what was being written for the last one.
  let last = ''
  $effect.pre(() => {
    if (prompt.id !== last) {
      last = prompt.id
      writing = -1
      text = ''
    }
  })

  const body = $derived((prompt.body ?? '').split('\n'))
  const op = (l: string) => /^\s*\d+\s+([-+])/.exec(l)?.[1] ?? ''

  function choose(i: number) {
    const o = prompt.options[i]
    if (o.input) {
      writing = writing === i ? -1 : i
      text = ''
      return
    }
    onanswer({ id: prompt.id, option: i })
  }
  const write = () => text.trim() && onanswer({ id: prompt.id, option: writing, text: text.trim() })
</script>

<div class="question" aria-busy={busy}>
  {#if prompt.title}<p class="ask">{prompt.title}</p>{/if}
  {#if prompt.body}
    <div class="body mono scroll">{#each body as l}<div class:add={op(l) === '+'} class:del={op(l) === '-'}>{l || ' '}</div>{/each}</div>
  {/if}
  <div class="options">
    {#each prompt.options as o, i (i)}
      <button class="option" class:checked={o.checked} disabled={busy} onclick={() => choose(i)} aria-pressed={o.check ? !!o.checked : undefined}>
        {#if o.check}<span class="box">{#if o.checked}<Icon name="check" size={13} stroke={2.4} />{/if}</span>{/if}
        <span class="what">
          {o.label}
          {#if o.detail && o.detail !== o.label}<small>{o.detail}</small>{/if}
        </span>
        {#if o.input}<Icon name="pencil" size={14} />{/if}
      </button>
      {#if writing === i}
        <form class="write" onsubmit={(e) => (e.preventDefault(), write())}>
          <input class="field" bind:value={text} {@attach (el) => el.focus()} disabled={busy} placeholder="Your answer" />
          <button class="btn primary" disabled={busy || !text.trim()}>Send</button>
        </form>
      {/if}
    {/each}
  </div>
  <div class="foot">
    <button class="btn" disabled={busy} onclick={() => onanswer({ id: prompt.id, cancel: true })}>Cancel</button>
    {#if trustOption >= 0 && onautotrust}
      <button class="btn primary" disabled={busy} onclick={() => onautotrust(trustOption)}>
        <Icon name="check" size={14} />Trust &amp; auto-trust my registered Tofu projects
      </button>
    {/if}
    {#if prompt.submit}
      <button class="btn primary" disabled={busy} onclick={() => onanswer({ id: prompt.id, submit: true })}>{prompt.submit}</button>
    {/if}
  </div>
</div>

<style>
  .question {
    display: flex;
    flex-direction: column;
    gap: 10px;
    min-height: 0;
  }
  .ask {
    margin: 0;
    font-size: 16px;
    font-weight: 750;
  }
  .body {
    min-height: 44px;
    max-height: 30vh;
    padding: 9px 12px;
    border-radius: var(--r);
    background: var(--bg-side);
    font-size: 12.5px;
    line-height: 1.5;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .add {
    background: color-mix(in srgb, var(--green) 16%, transparent);
  }
  .del {
    background: color-mix(in srgb, var(--red) 14%, transparent);
  }
  .options {
    display: flex;
    flex-direction: column;
    gap: 6px;
    min-height: 120px;
    overflow-y: auto;
    padding: 1px;
  }
  .option {
    display: flex;
    flex: none;
    align-items: center;
    gap: 10px;
    min-height: 44px;
    padding: 8px 14px;
    border: var(--stroke) solid var(--line);
    border-radius: 14px;
    background: var(--bg-raise);
    font-weight: 650;
    text-align: left;
    transition: border-color 0.12s;
  }
  .option:hover:not(:disabled),
  .option.checked {
    border-color: var(--ink);
  }
  .option:disabled {
    opacity: 0.5;
    cursor: default;
  }
  .what {
    flex: 1;
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .what small {
    display: block;
    font-size: 12.5px;
    font-weight: 500;
    color: var(--muted);
    white-space: pre-line;
  }
  .box {
    display: grid;
    place-items: center;
    flex: none;
    width: 20px;
    height: 20px;
    border: var(--stroke) solid var(--ink);
    border-radius: 6px;
  }
  .checked .box {
    background: var(--ink);
    color: var(--bg);
  }
  .write {
    display: flex;
    align-items: center;
    gap: 8px;
    flex: none;
  }
  .foot {
    display: flex;
    justify-content: space-between;
    flex: none;
  }
</style>
