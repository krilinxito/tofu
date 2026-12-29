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

export interface ParsedMention extends AgentMentionOption {
  stopPct?: number
  max?: number
  saveAsRole?: string
}

const EFFORT_ALIASES: Record<string, string> = {
  low: 'low',
  bajo: 'low',
  baja: 'low',
  medium: 'medium',
  med: 'medium',
  medio: 'medium',
  media: 'medium',
  high: 'high',
  alto: 'high',
  alta: 'high',
  xhigh: 'xhigh',
  ultra: 'xhigh',
  max: 'max',
  maximo: 'max',
  máximo: 'max',
}

const MODE_ALIASES: Record<string, string> = {
  turbo: 'bypass',
  bypass: 'bypass',
  'full-auto': 'bypass',
  'full auto': 'bypass',
  auto: 'auto',
  'accept-edits': 'accept-edits',
  'accept edits': 'accept-edits',
  plan: 'plan',
}

export function normalizeEffort(raw?: string): string | undefined {
  if (!raw) return undefined
  return EFFORT_ALIASES[raw.trim().toLowerCase()]
}

export function normalizeMode(raw?: string): string | undefined {
  if (!raw) return undefined
  return MODE_ALIASES[raw.trim().toLowerCase()]
}

/** Applies a requested effort to a mention option, rewriting agy effort-suffixed model IDs cleanly. */
export function applyEffortToOption<T extends AgentMentionOption>(opt: T, rawEffort: string): T {
  const eff = normalizeEffort(rawEffort)
  if (!eff) return opt
  if (opt.kind === 'agy') {
    const agyEff = eff === 'max' ? 'xhigh' : eff
    if (opt.model && /-(low|medium|high|xhigh)$/i.test(opt.model)) {
      return {
        ...opt,
        model: opt.model.replace(/-(low|medium|high|xhigh)$/i, `-${agyEff}`),
        effort: agyEff,
      }
    }
    return { ...opt, effort: agyEff }
  }
  return { ...opt, effort: eff }
}

/** Compact space-separated model/effort/mode summary for UI previews (no middle dots). */
export function formatMentionSpec(m: {
  kind?: string
  model?: string
  effort?: string
  mode?: string
  worktree?: boolean
  max?: number
  stopPct?: number
}): string {
  const parts: string[] = []
  let prettyModel = ''
  if (m.model) {
    const agy = /^gemini-[\d.]+-([a-z0-9]+)(?:-(low|medium|high|xhigh))?$/i.exec(m.model)
    if (agy) {
      prettyModel = agy[2] ? `${agy[1]} ${agy[2]}` : agy[1]
    } else {
      prettyModel = m.model
    }
    parts.push(prettyModel)
  }
  if (m.effort) {
    const lowerModel = prettyModel.toLowerCase()
    if (!lowerModel.endsWith(` ${m.effort.toLowerCase()}`) && lowerModel !== m.effort.toLowerCase()) {
      parts.push(m.effort)
    }
  }
  if (m.mode) {
    parts.push(m.mode === 'bypass' ? 'turbo' : m.mode)
  }
  if (m.worktree) parts.push('worktree')
  if (m.max && m.max > 1) parts.push(`×${m.max}`)
  if (m.stopPct && m.stopPct > 0) parts.push(`≤${m.stopPct}%`)
  return parts.join(' ')
}

export const PROVIDER_SHORTCUTS: Omit<AgentMentionOption, 'label' | 'group'>[] = [
  { handle: 'opus', kind: 'claude', model: 'opus', effort: 'high', detail: 'Claude Opus' },
  { handle: 'sonnet', kind: 'claude', model: 'sonnet', effort: 'medium', detail: 'Claude Sonnet' },
  { handle: 'claude', kind: 'claude', detail: 'Claude Code' },
  { handle: 'neon', kind: 'agy', model: 'gemini-4-neon-high', detail: 'Gemini Neon' },
  { handle: 'carbon', kind: 'agy', model: 'gemini-4-carbon', detail: 'Gemini Carbon' },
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
  const avail = opts.availableKinds !== undefined ? new Set(opts.availableKinds) : null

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
  const defaultRoleKind = avail ? (avail.has('claude') ? 'claude' : ([...avail].find((k) => k !== 'shell') ?? '')) : 'agy'
  for (const rf of opts.roleFiles ?? []) {
    const kind = rf.kind || defaultRoleKind
    if (!kind || (avail && !avail.has(kind))) continue
    const handle = rf.slug.toLowerCase()
    push({
      handle,
      label: `@${handle}`,
      detail: `${kindLabel[kind] ?? kind}${rf.note ? ` — ${rf.note}` : ''}`,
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

function parseClauseModifiers(base: AgentMentionOption, suffix: string, clause: string): ParsedMention {
  let out: ParsedMention = { ...base }

  // 1. Inline shorthand right on @handle (e.g. @opus:max*2/15%, @coder:auto)
  if (suffix) {
    const colonRe = /:([a-z0-9-]+)/gi
    let cm: RegExpExecArray | null
    while ((cm = colonRe.exec(suffix)) !== null) {
      const tok = cm[1]
      const eff = normalizeEffort(tok)
      if (eff) {
        out = applyEffortToOption(out, eff)
        continue
      }
      const md = normalizeMode(tok)
      if (md) out = { ...out, mode: md }
    }
    const mult = /[*x×]([2-6])\b/i.exec(suffix)
    if (mult) out = { ...out, max: Number(mult[1]) }
    const cap = /\/(\d{1,3})%/.exec(suffix)
    if (cap) {
      const n = Math.min(100, Math.max(1, Number(cap[1])))
      out = { ...out, stopPct: n }
    }
  }

  // 2. Natural-language modifiers in the clause following this @handle (ES & EN).
  // Restrict bare effort/mode words to the opening modifier span (~72 chars) or explicit prepositions.
  const head = clause.slice(0, 84)
  const effMatch =
    /(?:^[\s,]+|\b(?:en|at|con|with|effort|esfuerzo)\s+)(low|medium|high|xhigh|max|bajo|baja|medio|media|alto|alta|m[aá]ximo)\b/i.exec(
      head,
    )
  if (effMatch) {
    out = applyEffortToOption(out, effMatch[1])
  }

  const modeMatch =
    /(?:^[\s,]+|\b(?:en|y|con|and|with|at|mode|modo)\s+)(turbo|bypass|full[- ]auto|auto|accept[- ]edits|plan)\b/i.exec(
      head,
    )
  if (modeMatch) {
    const md = normalizeMode(modeMatch[1])
    if (md) out = { ...out, mode: md }
  }

  if (/\b(?:con|en|with|in)?\s*worktree\b/i.test(clause)) {
    out = { ...out, worktree: true }
  }

  const parMatch =
    /\b(?:[x×*](\d))\b/i.exec(head) ??
    /\b([2-6])\s+(?:workers|agentes|agents|instancias|copies)\b/i.exec(clause)
  if (parMatch) {
    const n = Number(parMatch[1])
    if (n >= 2 && n <= 6) out = { ...out, max: n }
  }

  const capMatch = /\b(?:cap|l[ií]mite|stop|tope)\s*(?:de\s*)?(\d{1,3})\s*%/i.exec(clause)
  if (capMatch) {
    const n = Math.min(100, Math.max(1, Number(capMatch[1])))
    out = { ...out, stopPct: n }
  }

  const saveMatch =
    /(?:gu[aá]rdal[oa]|guard[ae]|guardar|save(?:\s+it)?)\s+(?:como|as)\s+(?:el\s+|un\s+|a\s+)?(?:rol|role)\s+@?([a-z0-9][a-z0-9_-]{0,23})\b/i.exec(
      clause,
    )
  if (saveMatch) {
    const slug = saveMatch[1].toLowerCase().replace(/_/g, '-').slice(0, 24)
    if (slug) out = { ...out, saveAsRole: slug }
  }

  return out
}

/** Checks if a message begins with `@<handle>[:modifiers] <body>` matching a known agent/role/provider. */
export function extractLeadingMention(
  text: string,
  options: AgentMentionOption[],
): { option: ParsedMention; body: string } | null {
  const m = /^@([a-z0-9][a-z0-9-]{0,23})((?::[a-z0-9-]+|[*x×][2-6]|\/\d{1,3}%)*)[\s,:;-]*([\s\S]*)$/i.exec(text.trim())
  if (!m) return null
  const handle = m[1].toLowerCase()
  const suffix = m[2] ?? ''
  const body = m[3].trim()
  if (!body) return null
  const option = options.find((o) => o.handle.toLowerCase() === handle)
  if (!option) return null
  return { option: parseClauseModifiers(option, suffix, body), body }
}

/** Extracts all unique known agent/role/provider @mentions in order of appearance,
 *  along with any shorthand or natural-language modifiers (effort, mode, worktree, cap, save-as-role). */
export function extractAllMentions(text: string, options: AgentMentionOption[]): ParsedMention[] {
  const byHandle = new Map(options.map((o) => [o.handle.toLowerCase(), o]))
  const matches: { handle: string; suffix: string; opt: AgentMentionOption; start: number; end: number }[] = []
  const re = /(?:^|[\s(,;])@([a-z0-9][a-z0-9-]{0,23})((?::[a-z0-9-]+|[*x×][2-6]|\/\d{1,3}%)*)(?=$|[\s.,:;!?)\]])/gi
  let m: RegExpExecArray | null
  while ((m = re.exec(text)) !== null) {
    const key = m[1].toLowerCase()
    const opt = byHandle.get(key)
    if (!opt) continue
    matches.push({
      handle: key,
      suffix: m[2] ?? '',
      opt,
      start: m.index,
      end: re.lastIndex,
    })
  }
  const found: ParsedMention[] = []
  const seen = new Set<string>()
  for (let i = 0; i < matches.length; i++) {
    const cur = matches[i]
    if (seen.has(cur.handle)) continue
    seen.add(cur.handle)
    const nextStart = i + 1 < matches.length ? matches[i + 1].start : text.length
    const clause = text.slice(cur.end, nextStart)
    found.push(parseClauseModifiers(cur.opt, cur.suffix, clause))
  }
  return found
}
