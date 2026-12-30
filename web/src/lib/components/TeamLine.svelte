<script lang="ts">
  import type { Snippet } from 'svelte'
  import Icon from './Icon.svelte'

  // What an agent told another, as one line of the chat: who, to whom and what
  // about. It opens the whole text (DESIGN §9.7).
  let {
    from, to, title, state = '', tone = '', text, children, onopen, openLabel = '',
  }: {
    from: string
    to: string
    title: string
    state?: string
    tone?: '' | 'ask' | 'work'
    text: string
    children?: Snippet
    onopen?: () => void // goes to the other agent's chat
    openLabel?: string
  } = $props()
</script>

<details class="talk">
  <summary>
    <span class="chev"><Icon name="chevron-right" size={13} /></span>
    <span class="who">{from} <span class="arrow" aria-label="to">→</span> {to}</span>
    <span class="what">{title}</span>
    {#if state}<span class="state {tone}">{state}</span>{/if}
  </summary>
  <div class="body">
    {#if text}<div class="text">{text}</div>{/if}
    {@render children?.()}
    {#if onopen}<button type="button" class="go" onclick={onopen}>{openLabel}</button>{/if}
  </div>
</details>

<style>
  .talk {
    min-width: 0;
    font-size: 13px;
  }
  :global(.talk) + .talk {
    margin-top: -8px;
  }
  summary {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: 0 8px;
    padding: 5px 8px;
    margin: 0 -8px;
    border-radius: 8px;
    list-style: none;
    cursor: pointer;
    color: var(--muted);
  }
  summary::-webkit-details-marker {
    display: none;
  }
  summary:hover {
    background: var(--bg-hover);
  }
  .chev {
    align-self: center;
    display: inline-flex;
  }
  .talk[open] .chev {
    transform: rotate(90deg);
  }
  .who {
    flex: none;
    font-weight: 700;
    color: var(--fg);
  }
  .arrow {
    color: var(--muted);
  }
  .what {
    flex: 1 1 120px;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .state {
    flex: none;
    font-size: 12px;
    font-weight: 600;
  }
  .state.ask {
    color: var(--amber);
  }
  .state.work {
    color: var(--blue);
  }
  .body {
    margin: 4px 0 6px 6px;
    padding-left: 14px;
    border-left: 1.5px solid var(--line);
  }
  .text {
    max-height: 420px;
    overflow-y: auto;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    color: var(--fg-soft);
    line-height: 1.5;
  }
  .go {
    margin-top: 6px;
    padding: 0;
    border: 0;
    background: none;
    color: var(--fg);
    font-size: 12.5px;
    font-weight: 700;
    text-decoration: underline;
    text-underline-offset: 3px;
    cursor: pointer;
  }
</style>
