<script lang="ts">
  import { agentStateText } from '../sessions'
  import { placeOf, roleLabel } from '../teamTalk'
  import type { Agent, Member } from '../types'

  // Where the agent of this chat sits in its team: its lead and the roles it
  // hands tasks to. A role with a running agent opens its chat.
  let { members, agent, agents, onselect }: { members: Member[]; agent: Agent; agents: Agent[]; onselect: (id: string) => void } = $props()

  const place = $derived(placeOf(members, agent.role ?? ''))
  const running = (role: string) => agents.find((a) => a.role === role && a.state !== 'ended')
</script>

{#snippet who(role: string)}
  {@const a = running(role)}
  {#if a}
    <button type="button" title="{roleLabel(role)}: {agentStateText(a)}. Open its chat" onclick={() => onselect(a.id)}>{roleLabel(role)}</button>
  {:else}
    <span class="off" title="It starts when it gets a task">{roleLabel(role)}</span>
  {/if}
{/snippet}

{#if place}
  <div class="place">
    <span>Reports to {#if place.lead}{@render who(place.lead)}{:else}<b>you</b>{/if}</span>
    {#if place.reports.length}
      <span>Leads {#each place.reports as r, i (r)}{i ? ', ' : ''}{@render who(r)}{/each}</span>
    {/if}
  </div>
{/if}

<style>
  .place {
    display: flex;
    flex-wrap: wrap;
    gap: 2px 16px;
    flex: none;
    padding: 5px 14px;
    border-bottom: 1px solid var(--line);
    color: var(--muted);
    font-size: 12.5px;
  }
  b,
  button {
    color: var(--fg);
    font-weight: 700;
  }
  button {
    padding: 0;
    border: 0;
    background: none;
    font-size: inherit;
    cursor: pointer;
  }
  button:hover {
    text-decoration: underline;
    text-underline-offset: 3px;
  }
  .off {
    font-weight: 600;
  }
</style>
