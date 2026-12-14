<script lang="ts">
  import type { Snippet } from 'svelte'

  let { on, label, busy = false, onchange, children }: {
    on: boolean
    label: string
    busy?: boolean
    onchange: (on: boolean) => void
    children?: Snippet
  } = $props()
</script>

<label class="line">
  <span class="text">
    <span>{label}</span>
    {#if children}<span class="more">{@render children()}</span>{/if}
  </span>
  <input type="checkbox" role="switch" checked={on} disabled={busy} onchange={(e) => {
    const want = e.currentTarget.checked
    e.currentTarget.checked = on // it moves once the device agrees
    onchange(want)
  }} />
</label>

<style>
  .line {
    display: flex;
    align-items: flex-start;
    gap: 16px;
    padding: 6px 0;
    cursor: pointer;
  }
  .text {
    flex: 1;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .more {
    font-size: 12.5px;
    line-height: 1.5;
    color: var(--muted);
  }
  input {
    appearance: none;
    flex: none;
    position: relative;
    width: 38px;
    height: 22px;
    margin: 1px 0 0;
    border: var(--stroke) solid var(--muted);
    border-radius: 11px;
    background: none;
    cursor: inherit;
    transition: background 0.15s, border-color 0.15s;
  }
  input::before {
    content: '';
    position: absolute;
    top: 50%;
    left: 3px;
    width: 12px;
    height: 12px;
    border-radius: 50%;
    background: var(--muted);
    transform: translateY(-50%);
    transition: left 0.15s, background 0.15s;
  }
  input:checked {
    border-color: var(--ink);
    background: var(--ink);
  }
  input:checked::before {
    left: 19px;
    background: var(--bg);
  }
  input:focus-visible {
    outline: 2px solid var(--ink);
    outline-offset: 2px;
  }
  input:disabled {
    opacity: 0.5;
  }
</style>
