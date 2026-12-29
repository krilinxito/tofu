<script lang="ts">
  import type { Daemon } from '../api'
  import { ago } from '../sessions'
  import type { CatchUp } from '../types'
  import Icon from './Icon.svelte'

  // Quiet collapsible zero-token Catch-Up bar (ADR 0039).
  // Strictly Hobonichi hairline style: no nested cards, no glow, no gradients.
  let {
    api,
    sessionId,
    canRecap = false,
    onopenfile,
    ondeeprecap,
    onclose,
  }: {
    api: Daemon
    sessionId: string
    canRecap?: boolean
    onopenfile?: (path: string) => void
    ondeeprecap?: () => void
    onclose: () => void
  } = $props()

  let data = $state<CatchUp | null>(null)
  let loading = $state(true)
  let error = $state('')
  let showSteps = $state(false)

  $effect(() => {
    const a = api
    const sid = sessionId
    const ctl = new AbortController()
    loading = true
    error = ''
    a.catchUp(sid, ctl.signal)
      .then((res) => {
        if (!ctl.signal.aborted) data = res
      })
      .catch((e) => {
        if (!ctl.signal.aborted) error = e instanceof Error ? e.message : String(e)
      })
      .finally(() => {
        if (!ctl.signal.aborted) loading = false
      })
    return () => ctl.abort()
  })
</script>

<aside class="catchup" aria-label="Session catch-up summary">
  <div class="cu-head">
    <span class="cu-title">Catch up</span>
    {#if data?.updated_at}
      <span class="muted small">Updated {ago(data.updated_at)}</span>
    {/if}
    {#if data?.git_branch}
      <span class="cu-stat mono small">
        <Icon name="git-branch" size={12} />{data.git_branch}{#if data.git_commits} +{data.git_commits}{/if}
      </span>
    {/if}
    {#if data?.git_stat}
      <span class="cu-stat mono small muted">{data.git_stat}</span>
    {/if}
    {#if data && (data.plan_total ?? 0) > 0}
      <button type="button" class="cu-link small" onclick={() => (showSteps = !showSteps)}>
        <Icon name="list-checks" size={12} />
        <span>{data.plan_done ?? 0}/{data.plan_total} steps</span>
      </button>
    {/if}
    {#if data?.checks}
      <span
        class="cu-check small"
        class:pass={data.checks.has_run && data.checks.passed}
        class:fail={data.checks.has_run && !data.checks.passed}
      >
        {#if data.checks.has_run}
          <Icon name={data.checks.passed ? 'check' : 'triangle-alert'} size={12} />
          <span>{data.checks.passed ? `${data.checks.passed_count} checks passed` : `${data.checks.failed_count} check failed`}</span>
        {:else}
          <span>{data.checks.configured} checks configured</span>
        {/if}
      </span>
    {/if}
    {#if data && (data.pending_approvals ?? 0) > 0}
      <span class="cu-warn small">{data.pending_approvals} waiting approval</span>
    {/if}
    <span class="grow"></span>
    {#if canRecap && ondeeprecap}
      <button
        type="button"
        class="btn small-btn"
        title="Ask the active agent for a detailed recap"
        onclick={ondeeprecap}
      >
        Deep recap
      </button>
    {/if}
    <button type="button" class="btn icon small-icon" title="Dismiss catch-up" aria-label="Dismiss catch-up" onclick={onclose}>
      <Icon name="x" size={14} />
    </button>
  </div>

  {#if loading}
    <p class="cu-line muted small">Reading local session state…</p>
  {:else if error}
    <p class="cu-line err small">{error}</p>
  {:else if data}
    {#if data.goal}
      <p class="cu-line"><span class="cu-key muted">Goal</span><span>{data.goal}</span></p>
    {/if}
    {#if data.last_reply}
      <p class="cu-line"><span class="cu-key muted">Latest</span><span class="cu-reply">{data.last_reply}</span></p>
    {/if}
    {#if showSteps && data.plan_steps?.length}
      <ul class="cu-steps">
        {#each data.plan_steps as st, idx (idx)}
          <li class:done={st.state === 'completed'}>
            <span class="mono">{st.state === 'completed' ? '✓' : st.state === 'in_progress' ? '→' : '○'}</span>
            <span>{st.title}</span>
          </li>
        {/each}
      </ul>
    {/if}
    {#if data.files?.length}
      <div class="cu-files">
        <span class="cu-key muted">Files</span>
        <div class="cu-flist">
          {#each data.files.slice(0, 8) as fp (fp)}
            {#if onopenfile}
              <button type="button" class="cu-file mono" onclick={() => onopenfile(fp)}>{fp}</button>
            {:else}
              <span class="cu-file mono">{fp}</span>
            {/if}
          {/each}
          {#if data.files.length > 8}
            <span class="muted small">+{data.files.length - 8} more</span>
          {/if}
        </div>
      </div>
    {/if}
    {#if !data.goal && !data.last_reply && !data.files?.length}
      <p class="cu-line muted small">No transcript activity recorded yet.</p>
    {/if}
  {/if}
</aside>

<style>
  .catchup {
    flex: none;
    padding: 10px 16px;
    background: var(--bg-side);
    border-bottom: 1px solid var(--line);
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .cu-head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 10px;
  }
  .cu-title {
    font-size: 13px;
    font-weight: 700;
    color: var(--fg);
  }
  .cu-stat,
  .cu-check,
  .cu-link {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    font-variant-numeric: tabular-nums;
  }
  .cu-link {
    border: 0;
    padding: 0;
    background: none;
    color: var(--fg-soft);
    font-weight: 600;
  }
  .cu-link:hover {
    color: var(--fg);
    text-decoration: underline;
  }
  .cu-check {
    color: var(--fg-soft);
  }
  .cu-check.pass {
    color: var(--green);
  }
  .cu-check.fail {
    color: var(--red);
  }
  .cu-warn {
    color: var(--amber);
    font-weight: 650;
  }
  .grow {
    flex: 1;
  }
  .small {
    font-size: 12px;
  }
  .small-btn {
    height: 26px;
    padding: 0 10px;
    font-size: 12px;
  }
  .small-icon {
    width: 26px;
    height: 26px;
  }
  .cu-line {
    margin: 0;
    display: flex;
    gap: 10px;
    font-size: 13px;
    line-height: 1.45;
  }
  .cu-key {
    flex: none;
    width: 48px;
    font-size: 12px;
    font-weight: 600;
  }
  .cu-reply {
    color: var(--fg);
    display: -webkit-box;
    -webkit-line-clamp: 3;
    line-clamp: 3;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }
  .cu-files {
    display: flex;
    align-items: baseline;
    gap: 10px;
  }
  .cu-flist {
    display: flex;
    flex-wrap: wrap;
    gap: 4px 10px;
    min-width: 0;
  }
  .cu-file {
    border: 0;
    padding: 0;
    background: none;
    color: var(--fg-soft);
    font-size: 12px;
    text-align: left;
  }
  button.cu-file:hover {
    color: var(--fg);
    text-decoration: underline;
  }
  .cu-steps {
    list-style: none;
    margin: 0;
    padding: 0 0 0 58px;
    display: flex;
    flex-direction: column;
    gap: 2px;
    font-size: 12.5px;
  }
  .cu-steps li {
    display: flex;
    gap: 6px;
    color: var(--fg-soft);
  }
  .cu-steps li.done {
    color: var(--muted);
    text-decoration: line-through;
  }
  .err {
    color: var(--red);
  }
</style>
