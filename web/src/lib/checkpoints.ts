import { sameMessage, type Block } from './conversation'
import { splitSystemPrompt } from './promptFold'
import type { Agent, Checkpoint, CheckpointRestoreResult } from './types'

/** Matches saved pre-turn git checkpoints to user message blocks in a chat. */
export function matchTurnCheckpoints(
  list: Block[],
  checkpoints: Checkpoint[],
  conversation: string,
): Map<string, Checkpoint> {
  const out = new Map<string, Checkpoint>()
  if (!list.length || !checkpoints.length) return out

  const turns = checkpoints
    .filter((c) => c.kind === 'turn' && (!c.conversation || !conversation || c.conversation === conversation))
    .slice()
    .sort((a, b) => a.created_at - b.created_at)
  if (!turns.length) return out

  const used = new Set<string>()
  for (const b of list) {
    if (b.type !== 'user') continue
    const msgText = (b.item.text ?? '').trim()
    if (!msgText) continue
    const folded = splitSystemPrompt(msgText)
    const rawBody = (folded.systemBlock ? folded.userBody : msgText).trim()
    if (!rawBody) continue
    const itemSec = b.item.at ? Math.floor(b.item.at / 1000) : 0

    let best: Checkpoint | undefined
    let bestScore = Number.POSITIVE_INFINITY
    for (const cp of turns) {
      if (used.has(cp.id)) continue
      const cpPrompt = (cp.prompt ?? '').trim()
      if (!cpPrompt) continue
      const textMatch = sameMessage(cpPrompt, rawBody) || sameMessage(cpPrompt, msgText)
      const cutMatch = Boolean(b.item.cut && cpPrompt.length > 20 && rawBody.length > 20 && sameMessage(cpPrompt.slice(0, rawBody.length), rawBody))
      if (!textMatch && !cutMatch) continue
      const delta = itemSec > 0 ? Math.abs(cp.created_at - itemSec) : 0
      if (delta < bestScore) {
        best = cp
        bestScore = delta
      }
    }
    if (best) {
      used.add(best.id)
      out.set(b.key, best)
    }
  }
  return out
}

/** Whether an idle agent can clear its conversation context as part of a rewind. */
export function canClearForRewind(a: Pick<Agent, 'kind' | 'runtime' | 'state' | 'stopped'>): boolean {
  if (a.kind === 'shell' || a.stopped || a.state !== 'idle') return false
  return a.runtime === 'acp' || a.kind === 'claude' || a.kind === 'agy'
}

/** Plain summary of what restoring a checkpoint changed on disk. */
export function formatRestoreSummary(res: CheckpointRestoreResult): string {
  const parts: string[] = []
  if (res.restored.length) {
    parts.push(`Restored ${res.restored.length} file${res.restored.length === 1 ? '' : 's'}`)
  }
  if (res.removed.length) {
    parts.push(`removed ${res.removed.length} file${res.removed.length === 1 ? '' : 's'}`)
  }
  if (!parts.length) return res.cleared ? 'Context cleared; files already matched' : 'Files already match this checkpoint'
  const text = parts.join(', ')
  return res.cleared ? `${text} and cleared context` : text
}
