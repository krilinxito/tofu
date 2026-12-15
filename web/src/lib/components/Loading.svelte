<script lang="ts">
  import Cat from './Cat.svelte'

  // Something is on its way: the cat runs (DESIGN §13.0).
  let { text = 'Loading…', size = 40 }: { text?: string; size?: number } = $props()
</script>

<div class="loading" role="status">
  <Cat mood="running" {size} />
  <span>{text}</span>
</div>

<style>
  .loading {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 12px 0;
    color: var(--fg-soft);
    font-size: 14px;
  }
</style>
