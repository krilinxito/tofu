// Who talks to whom in a team, for the chat (DESIGN §9.7). The sender and the
// receiver come from the handoffs the daemon keeps, never from the text.
import type { Block } from './conversation'
import { ORCHESTRATOR, leadOf, reportsOf } from './team'
import type { Handoff, Member, MergeJob } from './types'

export const roleLabel = (r: string) => (r ? r[0].toUpperCase() + r.slice(1) : '')

const flat = (s: string) => s.replace(/\s+/g, ' ').trim()

/** The first line that says something, without Markdown marks. */
export function talkTitle(text: string): string {
  for (const line of text.split('\n')) {
    const t = line.replace(/^[\s#>*\-–—]+/, '').replace(/[*`]/g, '').trim()
    if (t) return t
  }
  return ''
}

/** The task this message of an agent's chat is, if its team sent it. The text
 *  may start with the role's brief, and may have been shortened (`cut`). */
export function taskOf(text: string, cut: boolean, at: number | undefined, agent: string, handoffs: Handoff[]): Handoff | undefined {
  const said = flat(text)
  if (!said) return undefined
  const fits = handoffs.filter((h) => {
    if (h.to !== agent) return false
    const task = flat(h.text)
    if (!task) return false
    if (said === task || said.endsWith(` ${task}`)) return true
    return cut && (task.startsWith(said) || said.includes(task.slice(0, 200)))
  })
  // The same task can be sent twice: take the one closest in time.
  const far = (h: Handoff) => Math.abs(h.at * 1000 - (at ?? 0))
  return fits.sort((a, b) => far(a) - far(b))[0]
}

/** A line of the chat about another agent: a task it gave, or its answer. */
export interface Talk {
  id: string
  way: 'gave' | 'answered'
  h: Handoff
}

const startOf = (b: Block) => (b.type === 'work' ? b.steps[0]?.item.at : b.item.at)

/** Where each task the agent gave, and each answer it sent back, goes in its
 *  chat: under the last block that began before it. */
export function talks(list: Block[], agent: string, handoffs: Handoff[]): Map<string, Talk[]> {
  const out = new Map<string, Talk[]>()
  const events = handoffs
    .flatMap((h): { at: number; talk: Talk }[] => {
      if (h.from === agent) return [{ at: h.at, talk: { id: `${h.id}:gave`, way: 'gave', h } }]
      if (h.to === agent && h.state === 'done' && h.done_at) return [{ at: h.done_at, talk: { id: `${h.id}:answered`, way: 'answered', h } }]
      return []
    })
    .sort((a, b) => a.at - b.at)
  for (const { at, talk } of events) {
    const until = at * 1000 + 999 // the daemon counts in seconds
    let key = ''
    for (const b of list) {
      const start = startOf(b)
      if (start === undefined) continue
      if (start > until) break
      key = b.key
    }
    // Older than what is loaded: it shows once that is.
    if (key) out.set(key, [...(out.get(key) ?? []), talk])
  }
  return out
}

/** Where a role sits: who it reports to ('' = the user) and who reports to it. */
export function placeOf(members: Member[], role: string): { lead: string; reports: string[] } | undefined {
  const m = members.find((x) => x.role === role)
  if (!m) return undefined
  return { lead: role === ORCHESTRATOR ? '' : leadOf(m), reports: reportsOf(members, role).map((x) => x.role) }
}

const states: Record<string, string> = {
  approval: 'needs your OK',
  paused: 'on hold',
  remote: 'on another device',
  starting: 'starting',
  sent: 'sent',
  working: 'working',
  needs_input: 'needs you',
  done: 'done',
  ended: 'stopped',
  refused: 'not sent',
  canceled: 'canceled',
}

export type Check = 'passed' | 'failed' | 'unchecked' | ''

/** Whether a finished task was checked. Ending a turn says nothing about the
 *  work, so one nobody checked says so; '' where there is nothing to check. */
export function checkOf(h: Handoff): Check {
  if (h.verified) return h.verified
  return h.state === 'done' && !h.device && (h.files?.length || h.wt_commits) ? 'unchecked' : ''
}

export const checkText: Record<Exclude<Check, ''>, string> = {
  passed: 'checks passed',
  failed: 'checks failed',
  unchecked: 'not checked',
}

/** How long a task took, '' while it isn't over. */
export function tookText(h: Pick<Handoff, 'at' | 'done_at'>): string {
  if (!h.done_at || h.done_at < h.at) return ''
  const s = h.done_at - h.at
  if (s < 60) return `${s}s`
  const m = Math.round(s / 60)
  return m < 60 ? `${m}m` : `${Math.floor(m / 60)}h ${m % 60}m`
}

/** Roles whose agent failed in their last tasks, twice or more in a row. */
export function crashLoops(handoffs: Handoff[]): { role: string; times: number }[] {
  const runs = new Map<string, number>()
  for (const h of handoffs) {
    if (h.state === 'ended' && h.reason === 'crash') runs.set(h.role, (runs.get(h.role) ?? 0) + 1)
    else if (h.state === 'done') runs.delete(h.role)
  }
  return [...runs].filter(([, times]) => times > 1).map(([role, times]) => ({ role, times }))
}

const mergeSteps: Record<string, string> = {
  waiting: 'waiting its turn',
  updating: 'taking in main',
  checking: 'being checked together with main',
  merging: 'going into main',
}

export const mergeText = (j: MergeJob) => `${j.worktree}: ${mergeSteps[j.state] ?? j.state}`

export function filesText(h: Handoff): string {
  const n = h.state === 'done' ? (h.files?.length ?? 0) : 0
  return n ? `${n} ${n === 1 ? 'file' : 'files'}` : ''
}

export const talkState = (h: Handoff): string => [states[h.state] ?? h.state, filesText(h)].filter(Boolean).join(' · ')
