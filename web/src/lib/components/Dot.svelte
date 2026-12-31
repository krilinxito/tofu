<script lang="ts">
  import { stateLabel } from '../sessions'
  import type { SessionState } from '../types'

  // waiting: it works by its state, but only waits for its team (DESIGN §9.7).
  // background: its turn ended and something it started goes on.
  // doing: what it is at, for the tooltip.
  // away: its computer doesn't answer, so the state is only the last one known.
  let {
    state,
    attention = false,
    waiting = '',
    background = false,
    doing = '',
    away = false,
  }: { state: SessionState; attention?: boolean; waiting?: string; background?: boolean; doing?: string; away?: boolean } = $props()
</script>

<span
  class="dot {away ? 'away' : state}"
  class:attention={attention && !away}
  class:waiting={!!waiting && state === 'working' && !away}
  class:background={background && state === 'idle' && !attention && !away}
  title={away ? `Can’t reach its computer · last seen ${stateLabel[state] ?? state}` : waiting || doing || stateLabel[state] || state}
></span>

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
    background: var(--blue);
    opacity: 1;
    animation: pulse 1.6s ease-in-out infinite;
  }
  .working.waiting,
  .idle.background {
    background: transparent;
    box-shadow: inset 0 0 0 1.75px var(--blue);
    animation: none;
  }
  /* Also where agents without `tofu integrate` stay: keep it quiet. */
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
  .away {
    background: transparent;
    border: 1.25px dashed var(--muted);
    opacity: 0.8;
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
