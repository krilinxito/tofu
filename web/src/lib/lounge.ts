import type { Mood } from './mood'
import { isActionableRemote } from './relay'
import { ago, inBackground, kindLabel, runningCommand, runningText, sessionBusy, waitingLabel } from './sessions'
import { ORCHESTRATOR, leadOf } from './team'
import type { Agent, Handoff, Member, Session } from './types'

export type LoungeTone = 'work' | 'ask' | 'err' | 'done' | 'rest'
export type LoungeEdgeState = 'idle' | 'working' | 'returning' | 'approval' | 'needs_input'

export interface LoungeCat {
  id: string
  device: string
  sessionId: string
  agentId?: string
  role?: string
  kind: string
  label: string
  sublabel: string
  mood: Mood
  bubble: string
  tone: LoungeTone
  status: string // under its name: what it is up to, and since when
  x: number // percent 8..92
  y: number // percent 28..86
  depth: number // 0 = root/solo, 1 = direct report, 2+ = nested
  roam: boolean // gentle patrolling (disabled on tree nodes so edges stay pinned)
  urgent: boolean
  standby?: boolean // team role with no spawned agent yet
  remoteDevice?: string
  needsApproval?: boolean
}

export interface LoungeEdge {
  id: string
  fromX: number
  fromY: number
  toX: number
  toY: number
  state: LoungeEdgeState
  label: string
  title: string
}

export interface LoungeZone {
  id: string
  device: string
  sessionId: string
  title: string
  isTeam: boolean
  factory: boolean
  x1: number
  x2: number
  cx: number
  catCount: number
  urgent: boolean
}

export interface LoungeScene {
  hidden: number // sessions that don't fit in the room
  cats: LoungeCat[]
  edges: LoungeEdge[]
  zones: LoungeZone[]
  maxDepth: number
  maxRowCount: number
}

/** Minimum pixel width of the Cat Lounge stage so role tags never overlap. */
export const LOUNGE_COL_PX = 124

export function loungeCanvasWidth(boxW: number, maxRowCount: number): number {
  return Math.max(boxW, Math.max(1, maxRowCount) * LOUNGE_COL_PX)
}

const IDLE_VARIETY: readonly Mood[] = ['loaf', 'reading', 'sleepy', 'coffee', 'gamer']

function hashStr(s: string): number {
  let h = 2166136261
  for (let i = 0; i < s.length; i++) {
    h ^= s.charCodeAt(i)
    h = Math.imul(h, 16777619)
  }
  return h >>> 0
}

function capRole(r: string): string {
  return r ? r[0].toUpperCase() + r.slice(1) : ''
}

function clip(s: string, max = 24): string {
  const clean = s.replace(/\s+/g, ' ').trim()
  return clean.length <= max ? clean : clean.slice(0, max - 1) + '…'
}

export function catStateForAgent(
  a: Agent,
  opts: { night?: boolean; approvals?: number; nowSec?: number } = {},
): { mood: Mood; bubble: string; tone: LoungeTone; roam: boolean; urgent: boolean } {
  const approvals = opts.approvals ?? a.approvals ?? 0
  if (a.state === 'needs_input') {
    return { mood: 'surprised', bubble: 'Needs you!', tone: 'ask', roam: false, urgent: true }
  }
  if (approvals > 0) {
    return {
      mood: 'surprised',
      bubble: approvals === 1 ? 'Approve task?' : `${approvals} to approve`,
      tone: 'ask',
      roam: false,
      urgent: true,
    }
  }
  if (a.state === 'auth_required') {
    return { mood: 'grumpy', bubble: 'Sign in needed', tone: 'err', roam: false, urgent: true }
  }
  if (a.state === 'error') {
    return { mood: 'grumpy', bubble: 'Hit an error', tone: 'err', roam: false, urgent: true }
  }
  if (a.stopped || a.state === 'over_limit') {
    return { mood: 'sleepy', bubble: 'Limit reached', tone: 'err', roam: false, urgent: false }
  }
  if (a.state === 'starting' && !silent(a, opts.nowSec)) {
    return { mood: 'running', bubble: 'Waking up…', tone: 'work', roam: true, urgent: false }
  }
  if (a.state === 'working') {
    const w = waitingLabel(a)
    if (w) {
      return {
        mood: a.role === ORCHESTRATOR ? 'conductor' : 'thinking',
        bubble: clip(w, 22),
        tone: 'work',
        roam: false,
        urgent: false,
      }
    }
    const cmd = runningCommand(a)
    if (cmd) {
      return { mood: 'coding', bubble: clip(cmd === 'command' ? runningText(cmd) : cmd, 22), tone: 'work', roam: false, urgent: false }
    }
    if (a.role === ORCHESTRATOR) {
      return { mood: 'conductor', bubble: 'Directing team…', tone: 'work', roam: false, urgent: false }
    }
    if (/(review|audit|qa|inspect|check)/i.test(a.role ?? '')) {
      return {
        mood: 'detective',
        bubble: a.task ? clip(a.task, 22) : 'Reviewing…',
        tone: 'work',
        roam: false,
        urgent: false,
      }
    }
    return {
      mood: 'coding',
      bubble: a.task ? clip(a.task, 22) : 'Coding…',
      tone: 'work',
      roam: true,
      urgent: false,
    }
  }
  const background = inBackground(a)
  if (background.length) {
    return { mood: 'thinking', bubble: clip(background[0], 22), tone: 'work', roam: false, urgent: false }
  }
  if (a.attention) {
    return { mood: a.role === ORCHESTRATOR ? 'celebrate' : 'happy', bubble: 'Finished!', tone: 'done', roam: false, urgent: false }
  }
  if (opts.night) {
    return { mood: 'night', bubble: '', tone: 'rest', roam: false, urgent: false }
  }
  const idleMood = IDLE_VARIETY[hashStr(a.id) % IDLE_VARIETY.length]
  return {
    mood: idleMood,
    bubble: '',
    tone: 'rest',
    roam: false,
    urgent: false,
  }
}

/** An open shell, or an agent that never reported back (it isn't set up with
 *  `tofu integrate`): "starting" is all that is known, not that it works. */
const silent = (a: Agent, nowSec = 0) => a.state === 'starting' && (a.kind === 'shell' || nowSec - a.updated_at > 90)

/** What a cat is up to in two words, and for how long: "Working · 4m". */
export function catStatus(a: Agent, nowSec: number): string {
  const says =
    a.state === 'needs_input' ? 'Needs you'
    : a.state === 'working' ? (waitingLabel(a) ? 'Waiting for team' : 'Working')
    : silent(a, nowSec) ? (a.kind === 'shell' ? 'Open' : 'No reports')
    : a.state === 'starting' ? 'Starting'
    : a.state === 'idle' && !a.stopped ? (inBackground(a).length ? 'In background' : 'Idle')
    : ''
  return says && `${says} · ${ago(a.updated_at, nowSec)}`
}

/** Counts for the lounge's sign: who works, who is free, who isn't there yet. */
export function loungeSummary(cats: LoungeCat[]): { asking: number; working: number; idle: number; absent: number } {
  const here = cats.filter((c) => !c.standby)
  return {
    asking: cats.filter((c) => c.urgent).length,
    working: here.filter((c) => c.tone === 'work').length,
    idle: here.filter((c) => c.tone === 'rest' || c.tone === 'done').length,
    absent: cats.filter((c) => c.standby && !c.urgent).length,
  }
}

export interface SessionSource {
  device: string
  session: Session
}

interface TreeNode {
  member: Member
  children: TreeNode[]
  depth: number
  leaves: number
}

function buildRoleTree(members: Member[]): { roots: TreeNode[]; maxDepth: number } {
  const byRole = new Map<string, TreeNode>()
  for (const m of members) {
    byRole.set(m.role, { member: m, children: [], depth: 0, leaves: 1 })
  }
  const roots: TreeNode[] = []
  for (const m of members) {
    const node = byRole.get(m.role)!
    const parentRole = leadOf(m)
    const parent = parentRole ? byRole.get(parentRole) : undefined
    if (parent && parent !== node) parent.children.push(node)
    else roots.push(node)
  }
  // Cycle-safe depth & subtree leaf count computation.
  let maxDepth = 0
  const visited = new Set<string>()
  const walk = (n: TreeNode, d: number): number => {
    if (visited.has(n.member.role)) return 1
    visited.add(n.member.role)
    n.depth = d
    if (d > maxDepth) maxDepth = d
    if (!n.children.length) {
      n.leaves = 1
      return 1
    }
    let total = 0
    for (const c of n.children) total += walk(c, d + 1)
    n.leaves = Math.max(1, total)
    return n.leaves
  }
  for (const r of roots) walk(r, 0)
  return { roots, maxDepth }
}

function levelY(depth: number, maxDepth: number): number {
  if (maxDepth <= 0) return 64
  if (maxDepth === 1) return depth === 0 ? 35 : 73
  if (maxDepth === 2) return depth === 0 ? 27 : depth === 1 ? 54 : 80
  const t = depth / maxDepth
  return Math.round((24 + t * 58) * 10) / 10
}

function edgeActivityFor(
  fromRole: string,
  toRole: string,
  handoffs: Handoff[],
  nowSec: number,
): { state: LoungeEdgeState; label: string; title: string } {
  let best: { prio: number; state: LoungeEdgeState; label: string; title: string } = {
    prio: 99,
    state: 'idle',
    label: '',
    title: '',
  }
  for (const h of handoffs) {
    const by = h.by || ORCHESTRATOR
    if (by !== fromRole || h.role !== toRole) continue
    if (h.state === 'approval' || h.state === 'remote' || h.state === 'paused') {
      const label = h.state === 'remote' ? 'Remote' : h.state === 'paused' ? 'Paused' : 'Approve?'
      if (best.prio > 0) best = { prio: 0, state: 'approval', label, title: h.text }
    } else if (h.state === 'needs_input') {
      const label = h.reason === 'budget' ? '5h cap' : h.reason === 'auth' ? 'Sign in' : 'Needs you'
      if (best.prio > 1) best = { prio: 1, state: 'needs_input', label, title: h.text }
    } else if (h.state === 'working' || h.state === 'sent' || h.state === 'starting') {
      if (best.prio > 2) best = { prio: 2, state: 'working', label: clip(h.text, 20), title: h.text }
    } else if (h.state === 'done' && h.done_at && nowSec - h.done_at <= 15) {
      const fl = h.files?.length ? `✓ ${h.files.length} ${h.files.length === 1 ? 'file' : 'files'}` : '✓ done'
      if (best.prio > 3) best = { prio: 3, state: 'returning', label: fl, title: h.text }
    }
  }
  return { state: best.state, label: best.label, title: best.title }
}

function pickPrimaryAgent(list: Agent[]): Agent | undefined {
  if (!list.length) return undefined
  return (
    list.find((a) => a.state === 'needs_input' || (a.approvals ?? 0) > 0) ??
    list.find((a) => a.state === 'error' || a.state === 'auth_required') ??
    list.find((a) => a.state === 'working' || a.state === 'starting') ??
    list.find((a) => inBackground(a).length) ??
    list.find((a) => a.attention) ??
    list[0]
  )
}

/**
 * Builds the full hierarchical Tofu Cat Lounge scene across one or multiple
 * live sessions:
 * - Orchestra sessions render their true `reports_to` hierarchy tree (all
 *   levels!) with live animated handoff communication threads between parent
 *   and child cats.
 * - Multiple sessions on Home automatically partition into distinct studio
 *   zones so teams and solo sessions never collide or mix.
 */
export function buildLoungeScene(
  sources: SessionSource[],
  opts: { night?: boolean; singleSession?: boolean; filterSessionId?: string; nowSec?: number } = {},
): LoungeScene {
  const nowSec = opts.nowSec ?? Math.floor(Date.now() / 1000)
  const active = sources.filter((src) => {
    if (src.session.ended_at) return false
    if (opts.filterSessionId && `${src.device}:${src.session.id}` !== opts.filterSessionId) return false
    if (src.session.team?.members?.length) return true
    return src.session.agents.some((a) => a.state !== 'ended')
  })

  if (!active.length) {
    return { hidden: 0, cats: [], edges: [], zones: [], maxDepth: 0, maxRowCount: 0 }
  }

  // Urgent sessions first, then the ones at work and teams, capped at 4 visible zones on Home for legibility.
  const ordered = [...active]
    .sort((l, r) => {
      const score = (s: Session) => {
        const urg = s.agents.some((a) => a.state !== 'ended' && (a.state === 'needs_input' || (a.approvals ?? 0) > 0))
        if (urg) return 0
        if (sessionBusy(s)) return 1
        if (s.team?.members?.length) return 2
        return 3
      }
      const d = score(l.session) - score(r.session)
      if (d !== 0) return d
      return r.session.updated_at - l.session.updated_at
    })
    .slice(0, opts.singleSession ? 1 : 4)

  // Compute proportional horizontal weight for each session zone.
  const meta = ordered.map((src) => {
    const s = src.session
    const isTeam = !!(s.team && s.team.members.length > 0)
    if (isTeam) {
      const tree = buildRoleTree(s.team!.members)
      const leaves = tree.roots.reduce((sum, r) => sum + r.leaves, 0)
      return { src, isTeam, tree, weight: Math.max(2, Math.min(5, leaves)) }
    }
    const live = s.agents.filter((a) => a.state !== 'ended')
    return { src, isTeam: false, tree: null, weight: Math.max(1, Math.min(2.2, live.length)) }
  })

  const totalWeight = meta.reduce((sum, m) => sum + m.weight, 0)
  const X_MIN = ordered.length === 1 ? 8 : 7
  const X_MAX = ordered.length === 1 ? 92 : 93
  const GAP = ordered.length === 1 ? 0 : 2.5
  const usable = X_MAX - X_MIN - GAP * (ordered.length - 1)

  const cats: LoungeCat[] = []
  const edges: LoungeEdge[] = []
  const zones: LoungeZone[] = []
  let globalMaxDepth = 0

  let cursor = X_MIN
  for (const item of meta) {
    const w = (item.weight / totalWeight) * usable
    const x1 = cursor
    const x2 = cursor + w
    cursor = x2 + GAP

    const { src, isTeam, tree } = item
    const s = src.session
    const night = opts.night || !!s.factory?.enabled
    const liveAgents = s.agents.filter((a) => a.state !== 'ended')
    const handoffs = s.handoffs ?? []
    const zoneStartCats = cats.length

    if (isTeam && tree) {
      if (tree.maxDepth > globalMaxDepth) globalMaxDepth = tree.maxDepth
      const posByRole = new Map<string, { x: number; y: number }>()
      const totalLeaves = tree.roots.reduce((sum, r) => sum + r.leaves, 0)
      const pad = Math.min(4.5, Math.max(1.5, w * 0.1))
      const innerX1 = x1 + pad
      const innerW = Math.max(8, w - pad * 2)

      const place = (node: TreeNode, spanLeft: number, spanW: number) => {
        const cx = Math.round((spanLeft + spanW / 2) * 10) / 10
        const cy = levelY(node.depth, tree.maxDepth)
        const m = node.member
        posByRole.set(m.role, { x: cx, y: cy })

        const roleAgents = liveAgents.filter((a) => a.role === m.role)
        const primary = pickPrimaryAgent(roleAgents)
        const pendingApproval = handoffs.filter((h) => h.role === m.role && h.state === 'approval').length
        const pendingRemote = handoffs.find((h) => h.role === m.role && isActionableRemote(h))

        let mood: Mood
        let bubble: string
        let tone: LoungeTone
        let urgent = false
        let standby = false
        let needsApproval = false

        const activeHandoff = handoffs.find(
          (h) => h.role === m.role && (h.state === 'working' || h.state === 'sent' || h.state === 'starting'),
        )

        if (primary) {
          // For the orchestrator, approvals belong to its target roles on the tree;
          // only mark orchestrator urgent if it itself needs user input.
          const st = catStateForAgent(primary, { night, nowSec, approvals: m.role === ORCHESTRATOR ? 0 : pendingApproval })
          mood = st.mood
          bubble =
            st.tone === 'work' && activeHandoff?.text && !primary.waiting_cmd && !primary.waiting?.length && !primary.task
              ? clip(activeHandoff.text, 22)
              : st.bubble
          tone = st.tone
          urgent = st.urgent
          needsApproval = pendingApproval > 0 && m.role !== ORCHESTRATOR
        } else if (pendingApproval > 0) {
          mood = 'surprised'
          bubble = pendingApproval === 1 ? 'Approve task?' : `${pendingApproval} to approve`
          tone = 'ask'
          urgent = true
          standby = true
          needsApproval = true
        } else if (pendingRemote) {
          mood = 'thinking'
          bubble = m.device ? `Remote: ${m.device}` : 'Remote task'
          tone = 'work'
          standby = true
        } else {
          mood = night ? 'night' : 'sleepy'
          bubble = ''
          tone = 'rest'
          standby = true
        }

        const label = m.role === ORCHESTRATOR ? 'Orchestrator' : capRole(m.role)
        const subParts: string[] = []
        if (roleAgents.length > 1) subParts.push(`×${roleAgents.length}`)
        if (primary?.branch) subParts.push(primary.branch.replace(/^tofu\//, ''))
        else if (m.device) subParts.push(m.device)
        else if (m.owns) subParts.push(m.owns)

        cats.push({
          id: `${src.device}:${s.id}:role:${m.role}`,
          device: src.device,
          sessionId: s.id,
          agentId: primary?.id,
          role: m.role,
          kind: primary?.kind ?? m.kind,
          label,
          sublabel: clip(subParts.join(' · '), 18),
          mood,
          bubble,
          tone,
          status: primary ? catStatus(primary, nowSec) : urgent ? '' : 'Not started',
          x: cx,
          y: cy,
          depth: node.depth,
          roam: false, // stay pinned to hierarchy tree coordinates
          urgent,
          standby,
          remoteDevice: m.device,
          needsApproval,
        })

        let childCursor = spanLeft
        for (const child of node.children) {
          const cw = (child.leaves / node.leaves) * spanW
          place(child, childCursor, cw)
          childCursor += cw
        }
      }

      let rootCursor = innerX1
      for (const r of tree.roots) {
        const rw = (r.leaves / totalLeaves) * innerW
        place(r, rootCursor, rw)
        rootCursor += rw
      }

      // Build communication edges between every lead and its direct reports.
      for (const m of s.team!.members) {
        const parentRole = leadOf(m)
        if (!parentRole) continue
        const p = posByRole.get(parentRole)
        const c = posByRole.get(m.role)
        if (!p || !c) continue
        const act = edgeActivityFor(parentRole, m.role, handoffs, nowSec)
        edges.push({
          id: `${src.device}:${s.id}:${parentRole}>${m.role}`,
          fromX: p.x,
          fromY: p.y,
          toX: c.x,
          toY: c.y,
          ...act,
        })
      }
    } else {
      // Solo or non-team multi-agent session in its own studio zone.
      const count = liveAgents.length
      liveAgents.forEach((a, idx) => {
        const frac = count === 1 ? 0.5 : (idx + 0.5) / count
        const cx = Math.round((x1 + w * frac) * 10) / 10
        const cy = count > 2 && idx % 2 === 1 ? 74 : 66
        const st = catStateForAgent(a, { night, nowSec })
        cats.push({
          id: `${src.device}:${s.id}:${a.id}`,
          device: src.device,
          sessionId: s.id,
          agentId: a.id,
          kind: a.kind,
          label: kindLabel[a.kind] ?? a.kind,
          sublabel: clip(opts.singleSession ? a.running?.model || '' : s.title || s.project, 20),
          ...st,
          status: catStatus(a, nowSec),
          x: cx,
          y: cy,
          depth: 0,
          roam: st.roam && ordered.length === 1,
        })
      })
    }

    const zoneCats = cats.slice(zoneStartCats)
    zones.push({
      id: `${src.device}:${s.id}`,
      device: src.device,
      sessionId: s.id,
      title: clip(s.title || s.project, 22),
      isTeam,
      factory: !!s.factory?.enabled,
      x1,
      x2,
      cx: Math.round(((x1 + x2) / 2) * 10) / 10,
      catCount: zoneCats.length,
      urgent: zoneCats.some((c) => c.urgent),
    })
  }

  const perDepth = new Map<number, number>()
  for (const c of cats) {
    perDepth.set(c.depth, (perDepth.get(c.depth) ?? 0) + 1)
  }
  let maxRowCount = 0
  for (const n of perDepth.values()) {
    if (n > maxRowCount) maxRowCount = n
  }
  if (zones.length > 1) {
    // Reserve horizontal width across multi-session zones (cats + dividers +
    // outer pill/bubble margin) so the 4th column in Home All (4) never clips.
    const zoneSlots = meta.reduce((sum, item) => {
      if (item.isTeam && item.tree) {
        const leaves = item.tree.roots.reduce((s, r) => s + r.leaves, 0)
        return sum + Math.max(1.5, leaves)
      }
      const n = item.src.session.agents.filter((a) => a.state !== 'ended').length
      return sum + Math.max(1.25, n)
    }, 0)
    maxRowCount = Math.max(maxRowCount, Math.ceil(zoneSlots + zones.length * 0.4))
  }

  return { hidden: active.length - ordered.length, cats, edges, zones, maxDepth: globalMaxDepth, maxRowCount }
}

/** Convenience wrapper returning just the placed cats. */
export function buildLoungeCats(sources: SessionSource[], opts: { night?: boolean; singleSession?: boolean } = {}): LoungeCat[] {
  return buildLoungeScene(sources, opts).cats
}

/** Picks a gentle nearby floor destination for a roaming solo cat. */
export function nextRoamSpot(cat: LoungeCat, step: number): { x: number; y: number } {
  const h = hashStr(`${cat.id}:${step}`)
  const dx = ((h % 15) - 7) * 1.4
  const dy = (((h >>> 8) % 9) - 4) * 1.2
  return {
    x: Math.max(14, Math.min(86, Math.round((cat.x + dx) * 10) / 10)),
    y: Math.max(58, Math.min(86, Math.round((cat.y + dy) * 10) / 10)),
  }
}
