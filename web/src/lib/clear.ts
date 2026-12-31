import type { Agent } from './types'

// Clearing an agent's context (DESIGN §13.1): Tofu types the agent's own
// command, as the user would; nothing else. Both agents start a new
// conversation with it, and Tofu follows them to it (§10.1). A subagent
// can't be cleared by itself: its context lives inside its agent's process,
// and clearing the agent ends it too.

/** The command that clears an agent's context; null for a shell. Verified
 *  on Claude Code 2.1.347 and agy 1.5.31 (docs/samples/agy/screen-clear.txt). */
export function clearCommand(kind: string): string | null {
  return kind === 'claude' || kind === 'agy' ? '/clear' : null
}

/** Whether an agent can be cleared now: between turns. (While it works a
 *  typed command would wait in its queue, and in a dialog it would be an
 *  answer.) */
export function canClear(a: Pick<Agent, 'kind' | 'state' | 'stopped'>): boolean {
  return clearCommand(a.kind) !== null && a.state === 'idle' && !a.stopped
}

/** What the confirmation says. */
export function clearAsk(name: string, a: Pick<Agent, 'subagents'>) {
  const subs = (a.subagents ?? []).filter((s) => !s.ended_at).length
  return {
    title: `Clear ${name}’s context?`,
    body:
      'Tofu types /clear into it: it starts a new, empty conversation and forgets everything so far. This can’t be undone, but you can still read what it said in Done.' +
      (subs ? ` Its ${subs} running subagent${subs > 1 ? 's' : ''} end with it.` : '') +
      ' A single subagent can’t be cleared: its context lives inside its agent.',
    ok: 'Clear context',
    danger: true,
    mood: 'surprised' as const,
  }
}
