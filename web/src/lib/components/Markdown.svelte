<script lang="ts">
  import { markdown } from '../markdown'

  let { text }: { text: string } = $props()
  const html = $derived(markdown(text))
</script>

<!-- markdown() escapes HTML and only links to web addresses. -->
<div class="md">{@html html}</div>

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
    padding: 10px 12px;
    border-radius: var(--r);
    background: var(--bg-side);
    overflow-x: auto;
    scrollbar-width: thin;
    scrollbar-color: var(--line) transparent;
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
