<script lang="ts">
  import { copyToClipboard } from '../commands'
  import { markdown } from '../markdown'

  let { text }: { text: string } = $props()
  const html = $derived(markdown(text))
  let box: HTMLDivElement | undefined = $state()

  $effect(() => {
    void html
    if (!box) return
    for (const pre of box.querySelectorAll('pre')) {
      if (pre.querySelector(':scope > .cp')) continue
      const btn = document.createElement('button')
      btn.type = 'button'
      btn.className = 'cp'
      btn.textContent = 'Copy'
      btn.title = 'Copy code'
      btn.addEventListener('click', async () => {
        const code = pre.querySelector('code')?.textContent ?? pre.textContent ?? ''
        if (await copyToClipboard(code)) {
          btn.textContent = 'Copied'
          btn.classList.add('ok')
          setTimeout(() => {
            btn.textContent = 'Copy'
            btn.classList.remove('ok')
          }, 1500)
        }
      })
      pre.appendChild(btn)
    }
  })
</script>

<!-- markdown() escapes HTML and only links to web addresses. -->
<div class="md" bind:this={box}>{@html html}</div>

<style>
  .md {
    overflow-wrap: anywhere;
  }
  :global(.md :is(p, ul, ol, pre, blockquote, .table)) {
    margin: 0.65em 0;
  }
  :global(.md :is(h1, h2, h3, h4, h5, h6)) {
    margin: 1.1em 0 0.4em;
    font-size: 1.05em;
    font-weight: 800;
    line-height: 1.3;
  }
  :global(.md h1) {
    font-size: 1.25em;
  }
  :global(.md h2) {
    font-size: 1.15em;
  }
  :global(.md :is(ul, ol)) {
    padding-left: 1.4em;
  }
  :global(.md li + li) {
    margin-top: 0.2em;
  }
  :global(.md li > :is(ul, ol)) {
    margin: 0.2em 0;
  }
  :global(.md strong) {
    font-weight: 750;
  }
  :global(.md a) {
    color: inherit;
    text-decoration-color: var(--muted);
    text-underline-offset: 3px;
  }
  :global(.md code) {
    font: 400 0.88em/1.5 var(--font-mono);
    padding: 0.1em 0.35em;
    border-radius: 6px;
    background: var(--bg-hover);
  }
  :global(.md pre) {
    position: relative;
    padding: 10px 12px;
    border-radius: var(--r);
    background: var(--bg-side);
    overflow-x: auto;
    scrollbar-width: thin;
    scrollbar-color: var(--line) transparent;
  }
  :global(.md pre .cp) {
    position: sticky;
    float: right;
    top: 4px;
    right: 4px;
    margin: -4px -4px 4px 8px;
    padding: 2px 8px;
    border: 1px solid var(--line);
    border-radius: 7px;
    background: var(--bg-raise);
    color: var(--fg-soft);
    font: 650 11px/1.4 var(--font-ui);
    opacity: 0;
    transition: opacity 0.12s;
    cursor: pointer;
  }
  :global(.md pre:hover .cp),
  :global(.md pre .cp:focus-visible),
  :global(.md pre .cp.ok) {
    opacity: 1;
  }
  :global(.md pre .cp:hover) {
    color: var(--fg);
    border-color: var(--ink);
  }
  :global(.md pre .cp.ok) {
    color: var(--green);
  }
  @media (hover: none) {
    :global(.md pre .cp) {
      opacity: 0.85;
    }
  }
  :global(.md pre code) {
    padding: 0;
    background: none;
    overflow-wrap: normal;
  }
  :global(.md blockquote) {
    padding-left: 12px;
    border-left: 3px solid var(--line);
    color: var(--fg-soft);
  }
  :global(.md hr) {
    border: 0;
    border-top: 1px solid var(--line);
    margin: 1.2em 0;
  }
  :global(.md .table) {
    overflow-x: auto;
    scrollbar-width: thin;
  }
  :global(.md table) {
    border-collapse: collapse;
    font-size: 0.94em;
  }
  :global(.md :is(th, td)) {
    padding: 5px 14px 5px 0;
    border-bottom: 1px solid var(--line);
    text-align: left;
    vertical-align: top;
    overflow-wrap: normal;
  }
  :global(.md th) {
    font-weight: 750;
  }
  :global(.md > :first-child) {
    margin-top: 0;
  }
  :global(.md > :last-child) {
    margin-bottom: 0;
  }
</style>
