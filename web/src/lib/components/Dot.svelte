<script lang="ts">
  import { stateLabel } from '../sessions'
  import type { SessionState } from '../types'

  let { state, attention = false }: { state: SessionState; attention?: boolean } = $props()
</script>

<span class="dot {state}" class:attention title={stateLabel[state] ?? state}></span>

<style>
  .dot {
    flex: none;
    display: inline-block;
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: var(--muted);
    opacity: 0.55;
  }
  .idle {
    background: var(--green);
    opacity: 0.85;
  }
  .working {
    background: var(--accent);
    opacity: 1;
    animation: pulse 1.6s ease-in-out infinite;
  }
  /* Agents stay "starting" until hooks report state (Phase 3): keep it quiet. */
  .starting {
    background: var(--muted);
    opacity: 0.6;
  }
  .needs_input,
  .attention {
    background: var(--amber);
    opacity: 1;
  }
  .error,
  .auth_required,
  .over_limit {
    background: var(--red);
    opacity: 1;
  }
  .ended,
  .empty {
    background: transparent;
    box-shadow: inset 0 0 0 1.25px var(--muted);
  }
  @keyframes pulse {
    50% {
      opacity: 0.35;
    }
  }
</style>
