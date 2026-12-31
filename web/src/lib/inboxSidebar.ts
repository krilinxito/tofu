import { collectInbox, isActionableRemote } from './relay'
import { sessionBusy, type DeviceSession } from './sessions'
import type { Dev } from './state.svelte'
import type { Session } from './types'

export type SidebarMode = 'inbox' | 'projects'
export type SnoozePreset = '15m' | '1h' | 'tomorrow9'

export interface InboxBuckets {
  pinned: DeviceSession[]
  needsYou: DeviceSession[]
  working: DeviceSession[]
  idle: DeviceSession[]
  snoozed: DeviceSession[]
  settled: DeviceSession[]
}

export interface InboxTarget {
  device: string
  session: string
  agent?: string
}

/** True while a session is actively snoozed into the future. */
export function isSessionSnoozed(s: Pick<Session, 'snoozed_until'>, nowSec = Math.floor(Date.now() / 1000)): boolean {
  return !!s.snoozed_until && s.snoozed_until > nowSec
}

/** True when a snooze deadline has arrived and the session should resurface. */
export function isSnoozeWoken(s: Pick<Session, 'snoozed_until'>, nowSec = Math.floor(Date.now() / 1000)): boolean {
  return !!s.snoozed_until && s.snoozed_until <= nowSec
}

const NEEDS_STATES = new Set(['needs_input', 'error', 'auth_required', 'over_limit'])

/** True when a live session has something actionable waiting on the user. */
export function sessionNeedsYou(s: Session, nowSec = Math.floor(Date.now() / 1000)): boolean {
  if (isSnoozeWoken(s, nowSec)) return true
  if (s.team_request?.state === 'pending') return true
  if ((s.handoffs ?? []).some((h) => h.state === 'approval' || isActionableRemote(h))) return true
  return s.agents.some((a) => a.state !== 'ended' && (NEEDS_STATES.has(a.state) || !!a.attention))
}

function needsUrgency(s: Session): number {
  if (s.team_request?.state === 'pending' || (s.handoffs ?? []).some((h) => h.state === 'approval')) return 0
  if ((s.handoffs ?? []).some(isActionableRemote)) return 1
  if (s.agents.some((a) => a.state !== 'ended' && NEEDS_STATES.has(a.state))) return 2
  return 3
}

/** Buckets live sessions for the Inbox-first Sidebar (ADR 0039):
 *  Pinned -> Needs you -> Working -> Idle -> Snoozed -> Settled. */
export function bucketInboxSessions(live: DeviceSession[], nowSec = Math.floor(Date.now() / 1000)): InboxBuckets {
  const pinned: DeviceSession[] = []
  const needsYou: DeviceSession[] = []
  const working: DeviceSession[] = []
  const idle: DeviceSession[] = []
  const snoozed: DeviceSession[] = []
  const settled: DeviceSession[] = []

  for (const s of live) {
    if (s.ended_at) continue
    if (s.pinned) {
      pinned.push(s)
    } else if (isSessionSnoozed(s, nowSec)) {
      snoozed.push(s)
    } else if (s.settled) {
      settled.push(s)
    } else if (sessionNeedsYou(s, nowSec)) {
      needsYou.push(s)
    } else if (sessionBusy(s)) {
      working.push(s)
    } else {
      idle.push(s)
    }
  }

  const byUpdatedDesc = (a: DeviceSession, b: DeviceSession) => (b.updated_at || 0) - (a.updated_at || 0)
  pinned.sort((a, b) => Number(sessionNeedsYou(b, nowSec)) - Number(sessionNeedsYou(a, nowSec)) || byUpdatedDesc(a, b))
  needsYou.sort((a, b) => needsUrgency(a) - needsUrgency(b) || byUpdatedDesc(a, b))
  working.sort(byUpdatedDesc)
  idle.sort(byUpdatedDesc)
  snoozed.sort((a, b) => (a.snoozed_until ?? 0) - (b.snoozed_until ?? 0))
  settled.sort(byUpdatedDesc)

  return { pinned, needsYou, working, idle, snoozed, settled }
}

/** Computes a unix-seconds wake timestamp for one of the standard snooze presets. */
export function snoozeUntilPreset(preset: SnoozePreset, nowMs = Date.now()): number {
  if (preset === '15m') return Math.floor((nowMs + 15 * 60_000) / 1000)
  if (preset === '1h') return Math.floor((nowMs + 60 * 60_000) / 1000)
  const d = new Date(nowMs)
  d.setDate(d.getDate() + 1)
  d.setHours(9, 0, 0, 0)
  return Math.floor(d.getTime() / 1000)
}

/** Formats a snoozed_until unix timestamp cleanly without middots. */
export function formatWakeTime(untilSec: number, nowMs = Date.now()): string {
  if (!untilSec) return ''
  const target = new Date(untilSec * 1000)
  const now = new Date(nowMs)
  const hhmm = target.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })
  if (
    target.getFullYear() === now.getFullYear() &&
    target.getMonth() === now.getMonth() &&
    target.getDate() === now.getDate()
  ) {
    return hhmm
  }
  const tomorrow = new Date(nowMs)
  tomorrow.setDate(tomorrow.getDate() + 1)
  if (
    target.getFullYear() === tomorrow.getFullYear() &&
    target.getMonth() === tomorrow.getMonth() &&
    target.getDate() === tomorrow.getDate()
  ) {
    return `Tomorrow ${hhmm}`
  }
  const day = target.toLocaleDateString([], { month: 'short', day: 'numeric' })
  return `${day} ${hhmm}`
}

/** Deduplicated ordered list of actionable inbox targets across all paired devices. */
export function inboxTargets(devices: Dev[], nowSec = Math.floor(Date.now() / 1000)): InboxTarget[] {
  const items = collectInbox(devices, nowSec)
  const out: InboxTarget[] = []
  const seen = new Set<string>()
  for (const it of items) {
    const agent = it.kind === 'needs_input' || it.kind === 'attention' ? it.agent.id : undefined
    const key = `${it.device.url}\0${it.session.id}\0${agent ?? ''}`
    if (seen.has(key)) continue
    seen.add(key)
    out.push({ device: it.device.url, session: it.session.id, agent })
  }
  return out
}

/** Picks the next (dir=1) or previous (dir=-1) actionable inbox target across
 *  all paired devices. When `excludeCurrent` is true (e.g. after Ctrl+Enter
 *  send-and-jump or settle-and-jump), returns null if only the current item exists. */
export function nextInboxTarget(
  devices: Dev[],
  current?: { device: string; session: string; agent?: string },
  dir: 1 | -1 = 1,
  excludeCurrent = false,
  nowSec = Math.floor(Date.now() / 1000),
): InboxTarget | null {
  const list = inboxTargets(devices, nowSec)
  if (!list.length) return null

  const same = (t: InboxTarget) =>
    !!current &&
    t.device === current.device &&
    t.session === current.session &&
    (!current.agent || !t.agent || t.agent === current.agent)

  const curIdx = current ? list.findIndex(same) : -1
  if (excludeCurrent) {
    const others = list.filter((t) => !same(t))
    if (!others.length) return null
    if (curIdx >= 0) {
      // Pick the item immediately following curIdx in urgency order, wrapping around.
      for (let step = 1; step < list.length; step++) {
        const cand = list[(curIdx + step * dir + list.length) % list.length]
        if (!same(cand)) return cand
      }
    }
    return dir === 1 ? others[0] : others[others.length - 1]
  }

  if (curIdx < 0) return dir === 1 ? list[0] : list[list.length - 1]
  if (list.length === 1) return list[0]
  return list[(curIdx + dir + list.length) % list.length]
}

/** Counts other actionable inbox targets excluding the currently open agent/session. */
export function otherInboxCount(
  devices: Dev[],
  current: { device: string; session: string; agent?: string },
  nowSec = Math.floor(Date.now() / 1000),
): number {
  const list = inboxTargets(devices, nowSec)
  return list.filter(
    (t) =>
      !(
        t.device === current.device &&
        t.session === current.session &&
        (!current.agent || !t.agent || t.agent === current.agent)
      ),
  ).length
}
