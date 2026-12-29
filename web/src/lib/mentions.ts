// Chat-First @mention helpers for agents, roles, provider shortcuts, and project files (ADR 0036).
import type { RolePreset } from './roles'
import { kindLabel } from './sessions'
import type { Agent, Member, RoleFile } from './types'

export interface MentionSpan {
  start: number // index of '@'
  end: number // caret index
  query: string // text after '@'
}

export interface AgentMentionOption {
  handle: string // e.g. 'coder', 'reviewer', 'neon', 'opus', 'codex'
  label: string // e.g. '@coder'
  detail: string // e.g. 'Live · Antigravity' or 'Preset · Claude Opus'
  kind: string
  model?: string
  effort?: string
  mode?: string
  owns?: string
  skills?: string[]
  worktree?: boolean
  fresh?: boolean
  native_agent?: boolean
  note?: string
  context?: string
  role?: string
  agentId?: string // populated when already live in this session
  group: 'live' | 'role' | 'provider'
}

export const PROVIDER_SHORTCUTS: Omit<AgentMentionOption, 'label' | 'group'>[] = [
  { handle: 'opus', kind: 'claude', model: 'opus', effort: 'high', detail: 'Claude Opus · architect & review' },
  { handle: 'sonnet', kind: 'claude', model: 'sonnet', effort: 'medium', detail: 'Claude Sonnet · balanced' },
  { handle: 'claude', kind: 'claude', detail: 'Claude Code' },
  { handle: 'neon', kind: 'agy', model: 'gemini-4-neon-high', detail: 'Gemini Neon · fast builder' },
  { handle: 'carbon', kind: 'agy', model: 'gemini-4-carbon', detail: 'Gemini Carbon · lightweight' },
  { handle: 'agy', kind: 'agy', detail: 'Antigravity CLI' },
  { handle: 'codex', kind: 'codex', detail: 'OpenAI Codex CLI' },
  { handle: 'opencode', kind: 'opencode', detail: 'OpenCode CLI' },
]

/** Returns the active @query at the caret if the user is typing a mention
 *  (after start-of-string or whitespace, with no whitespace inside the token). */
export function activeMention(text: string, cursor: number): MentionSpan | null {
  if (cursor <= 0 || cursor > text.length) return null
  let i = cursor - 1
  while (i >= 0 && !/\s/.test(text[i])) i--
  const start = i + 1
  if (text[start] !== '@') return null
  const query = text.slice(start + 1, cursor)
  if (query.includes('@')) return null
  return { start, end: cursor, query }
}

/** Replaces the active @query span with `@<value> ` and returns the new text and caret. */
export function insertMention(text: string, span: MentionSpan, value: string): { text: string; cursor: number } {
  const before = text.slice(0, span.start)
  const after = text.slice(span.end)
  const needsSpace = after.length === 0 || !/^\s/.test(after)
  const inserted = `@${value}${needsSpace ? ' ' : ''}`
  return { text: before + inserted + after, cursor: before.length + inserted.length }
}

/** Builds the ordered, deduplicated list of @mentionable agents, roles, and provider shortcuts. */
export function buildAgentMentions(opts: {
  liveAgents?: Agent[]
  teamMembers?: Member[]
  roleFiles?: RoleFile[]
  presets?: RolePreset[]
  availableKinds?: string[]
}): AgentMentionOption[] {
  const out: AgentMentionOption[] = []
  const seen = new Set<string>()
  const avail = opts.availableKinds?.length ? new Set(opts.availableKinds) : null

  const push = (opt: AgentMentionOption) => {
    const key = opt.handle.toLowerCase()
    if (!key || seen.has(key)) return
    seen.add(key)
    out.push(opt)
  }

  // 1. Live agents in the current session first.
  for (const a of opts.liveAgents ?? []) {
    if (a.state === 'ended' || a.kind === 'shell') continue
    const handle = (a.role || a.kind).toLowerCase()
    push({
      handle,
      label: `@${handle}`,
      detail: `Live · ${kindLabel[a.kind] ?? a.kind}${a.model ? ` (${a.model})` : ''}`,
      kind: a.kind,
      model: a.model,
      effort: a.effort,
      role: a.role || undefined,
      agentId: a.id,
      group: 'live',
    })
  }

  // 2. Team members not yet running live.
  for (const m of opts.teamMembers ?? []) {
    if (m.kind === 'shell') continue
    const handle = m.role.toLowerCase()
    push({
      handle,
      label: `@${handle}`,
      detail: `Team role · ${kindLabel[m.kind] ?? m.kind}${m.note ? ` · ${m.note}` : ''}`,
      kind: m.kind,
      model: m.model,
      effort: m.effort,
      mode: m.mode,
      owns: m.owns,
      skills: m.skills,
      worktree: m.worktree,
      fresh: m.fresh,
      native_agent: m.native_agent,
      note: m.note,
      context: m.context,
      role: m.role,
      group: 'role',
    })
  }

  // 3. Project .tofu/roles/*.md files.
  for (const rf of opts.roleFiles ?? []) {
    const kind = rf.kind || 'agy'
    if (avail && !avail.has(kind)) continue
    const handle = rf.slug.toLowerCase()
    push({
      handle,
      label: `@${handle}`,
      detail: `.tofu/roles · ${kindLabel[kind] ?? kind}${rf.note ? ` · ${rf.note}` : ''}`,
      kind,
      model: rf.model,
      effort: rf.effort,
      mode: rf.mode,
      owns: rf.owns,
      skills: rf.skills,
      worktree: rf.worktree,
      fresh: rf.fresh,
      native_agent: rf.native_agent,
      note: rf.note,
      context: rf.body,
      role: handle,
      group: 'role',
    })
  }

  // 4. Built-in / custom role presets.
  for (const rp of opts.presets ?? []) {
    const m = rp.member
    if (avail && !avail.has(m.kind)) continue
    const handle = m.role.toLowerCase()
    push({
      handle,
      label: `@${handle}`,
      detail: `Role · ${kindLabel[m.kind] ?? m.kind}${m.note ? ` · ${m.note}` : ''}`,
      kind: m.kind,
      model: m.model,
      effort: m.effort,
      mode: m.mode,
      owns: m.owns,
      worktree: m.worktree,
      fresh: m.fresh,
      note: m.note,
      context: m.context,
      role: handle,
      group: 'role',
    })
  }

  // 5. Provider / model quick shortcuts (@opus, @neon, @carbon, @codex...).
  for (const sc of PROVIDER_SHORTCUTS) {
    if (avail && !avail.has(sc.kind)) continue
    push({
      ...sc,
      label: `@${sc.handle}`,
      role: sc.handle,
      group: 'provider',
    })
  }

  return out
}

/** Filters agent/role @mention options by query (prefix matches ranked first). */
export function filterAgentMentions(options: AgentMentionOption[], query: string, limit = 8): AgentMentionOption[] {
  const q = query.trim().toLowerCase()
  if (!q) return options.slice(0, limit)
  const prefix: AgentMentionOption[] = []
  const sub: AgentMentionOption[] = []
  for (const o of options) {
    if (o.handle.startsWith(q)) prefix.push(o)
    else if (o.handle.includes(q) || o.detail.toLowerCase().includes(q)) sub.push(o)
  }
  return [...prefix, ...sub].slice(0, limit)
}

/** Checks if a message begins with `@<handle> <body>` matching a known agent/role/provider. */
export function extractLeadingMention(
  text: string,
  options: AgentMentionOption[],
): { option: AgentMentionOption; body: string } | null {
  const m = /^@([a-z0-9][a-z0-9-]{0,23})\b[\s,:;-]*([\s\S]*)$/i.exec(text.trim())
  if (!m) return null
  const handle = m[1].toLowerCase()
  const body = m[2].trim()
  if (!body) return null
  const option = options.find((o) => o.handle.toLowerCase() === handle)
  if (!option) return null
  return { option, body }
}

/** Extracts all unique known agent/role/provider @mentions in order of appearance
 *  (e.g. `@opus diseña la arquitectura y @neon implementa los tests`). */
export function extractAllMentions(text: string, options: AgentMentionOption[]): AgentMentionOption[] {
  const byHandle = new Map(options.map((o) => [o.handle.toLowerCase(), o]))
  const found: AgentMentionOption[] = []
  const seen = new Set<string>()
  const re = /(?:^|[\s(,;])@([a-z0-9][a-z0-9-]{0,23})(?=$|[\s.,:;!?)\]])/gi
  let m: RegExpExecArray | null
  while ((m = re.exec(text)) !== null) {
    const key = m[1].toLowerCase()
    if (seen.has(key)) continue
    const opt = byHandle.get(key)
    if (opt) {
      seen.add(key)
      found.push(opt)
    }
  }
  return found
}
