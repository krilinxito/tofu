<script lang="ts">
  import { app, type Dev } from '../state.svelte'
  import { proposalRoleRows, proposalTitle } from '../composer'
  import { ago, sessionTitle } from '../sessions'
  import type { Session, TeamRequest } from '../types'
  import AgentIcon from './AgentIcon.svelte'
  import Icon from './Icon.svelte'

  // Calm Hobonichi team proposal confirmation card (v0.32.0, ADR 0040).
  // Rendered right inside SessionView when an agent calls `team_compose` or
  // `team_start`, and reused in Inbox.svelte.
  let {
    dev,
    session,
    request,
    showSession = false,
    onopen,
  }: {
    dev: Dev
    session: Session
    request: TeamRequest
    showSession?: boolean
    onopen?: () => void
  } = $props()

  let busy = $state(false)
  let error = $state('')

  const title = $derived(proposalTitle(request))
  const rows = $derived(proposalRoleRows(request))

  async function decide(approve: boolean, alwaysAuto = false) {
    if (busy || dev.online === false) return
    busy = true
    error = ''
    try {
      await dev.api.approveTeamStart(session.id, approve, alwaysAuto)
      await app.refreshDev(dev)
      app.notify(
        approve
          ? alwaysAuto
            ? 'Team started and auto-start enabled'
            : 'Team started'
          : 'Team proposal declined',
        approve ? 'happy' : 'loaf',
      )
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      busy = false
    }
  }
</script>

<div class="proposal" role="region" aria-label={title}>
  <div class="head">
    <Icon name="network" size={14} />
    <strong class="heading">{title}</strong>
    {#if showSession}
      <span class="muted small">{sessionTitle(session)}</span>
    {/if}
    <span class="muted small time">{ago(request.at)}</span>
  </div>

  {#if request.reason}
    <p class="reason">{request.reason}</p>
  {/if}

  {#if rows.length > 0}
    <ul class="roles" aria-label="Proposed roles">
      {#each rows as row (row.role)}
        <li class="role-row">
          <div class="role-top">
            <AgentIcon kind={row.kind} size={14} />
            <strong class="role-name">{row.role}</strong>
            <span class="muted small">{row.kindName}</span>
            {#if row.spec}
              <span class="muted small mono">{row.spec}</span>
            {/if}
            {#if row.worktree}
              <span class="muted small mono">worktree</span>
            {/if}
            {#if row.owns}
              <span class="muted small mono">{row.owns}</span>
            {/if}
          </div>
          {#if row.focus || row.skills.length > 0}
            <div class="role-meta">
              {#if row.focus}
                <span class="focus">{row.focus}</span>
              {/if}
              {#if row.skills.length > 0}
                <span class="muted small mono">skills: {row.skills.join(', ')}</span>
              {/if}
            </div>
          {/if}
        </li>
      {/each}
    </ul>
  {/if}

  {#if error}
    <p class="error small">{error}</p>
  {/if}

  <div class="actions">
    <button type="button" class="btn primary" disabled={busy || dev.online === false} onclick={() => decide(true)}>
      {busy ? 'Starting…' : 'Approve & start'}
    </button>
    <button type="button" class="btn" disabled={busy || dev.online === false} onclick={() => decide(true, true)}>
      Always auto-start
    </button>
    <button type="button" class="btn" disabled={busy || dev.online === false} onclick={() => decide(false)}>
      Decline
    </button>
    {#if onopen}
      <span class="grow"></span>
      <button type="button" class="btn subtle" onclick={onopen}>Open session</button>
    {/if}
  </div>
</div>

<style>
  .proposal {
    display: flex;
    flex-direction: column;
    gap: 10px;
    padding: 12px 14px;
    border: 1px solid var(--line-strong, var(--line));
    border-bottom: 2px solid var(--ink);
    border-radius: 6px;
    background: var(--bg-raise);
  }
  .head {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 8px;
    color: var(--fg);
  }
  .heading {
    font-size: 13.5px;
    font-weight: 700;
  }
  .time {
    margin-left: auto;
  }
  .reason {
    margin: 0;
    font-size: 13px;
    line-height: 1.45;
    color: var(--fg);
  }
  .roles {
    list-style: none;
    margin: 0;
    padding: 0;
  }
  .role-row {
    display: flex;
    flex-direction: column;
    gap: 3px;
    padding: 7px 0;
    border-top: 1px solid var(--line);
  }
  .role-row:last-child {
    padding-bottom: 2px;
  }
  .role-top {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 8px;
    font-size: 13px;
  }
  .role-name {
    font-weight: 650;
    color: var(--fg);
  }
  .role-meta {
    display: flex;
    flex-wrap: wrap;
    gap: 6px 12px;
    padding-left: 22px;
    font-size: 12.5px;
    color: var(--fg-soft);
  }
  .focus {
    line-height: 1.35;
  }
  .actions {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 8px;
    padding-top: 2px;
  }
  .actions .btn {
    height: 32px;
    padding: 0 13px;
    font-size: 12.5px;
  }
  .grow {
    flex: 1;
  }
  .small {
    font-size: 12px;
  }
  .error {
    margin: 0;
    color: var(--red);
  }
</style>
