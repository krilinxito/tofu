// Built-in & custom reusable Role Presets (ADR 0031): drop pre-tuned roles
// into any Orchestra/Squad in 1 click without rewriting instructions every time.
import { roleSlug } from './team'
import type { Member } from './types'

export interface RolePreset {
  id: string
  name: string
  builtin?: boolean
  member: Omit<Member, 'reports_to' | 'x' | 'y' | 'brief'>
}

const STORAGE_KEY = 'tofu.role_presets'

/** Default roles tuned for two $20/mo subscriptions (Claude Pro + Antigravity Pro). */
export const BUILTIN_ROLES: RolePreset[] = [
  {
    id: 'builtin:designer',
    name: 'Designer',
    builtin: true,
    member: {
      role: 'designer',
      kind: 'claude',
      model: 'sonnet',
      effort: 'medium',
      note: 'Design, UX, specs and visual review',
      context: 'Focus on architecture, UX flow, and crisp specs. Save contracts with `tofu spec write <slug>` and upsert decisions via `tofu mem add --key <slug>`; delegate implementation to coders instead of writing boilerplate.',
    },
  },
  {
    id: 'builtin:coder',
    name: 'Coder',
    builtin: true,
    member: {
      role: 'coder',
      kind: 'agy',
      model: 'gemini-4-neon-medium',
      mode: 'accept-edits',
      max: 2,
      worktree: true,
      fresh: true,
      note: 'Implements features, builds and runs tests',
      context: 'Check `tofu spec list` and `tofu mem search` before exploring. Keep diffs minimal inside your `owns` paths, run tests/build, commit on your branch, and reply with files changed + verification results only.',
    },
  },
  {
    id: 'builtin:verifier',
    name: 'Anti-Slop Verifier',
    builtin: true,
    member: {
      role: 'verifier',
      kind: 'claude',
      model: 'sonnet',
      effort: 'medium',
      mode: 'plan',
      fresh: true,
      note: 'Audits real diffs against specs; blocks slop, dead code and fake tests',
      context: 'Trust code over prose. Inspect `tofu team diff` and `.tofu/specs/` rather than relying on worker summaries. Flag only real bugs, scope drift, debug leftovers, speculative abstractions, or unverified claims with file + line. Approve concisely when clean.',
    },
  },
  {
    id: 'builtin:reviewer',
    name: 'Reviewer',
    builtin: true,
    member: {
      role: 'reviewer',
      kind: 'claude',
      model: 'sonnet',
      effort: 'medium',
      mode: 'plan',
      fresh: true,
      note: 'Reviews diffs for bugs, regressions and edge cases',
      context: 'Review diffs concisely (`tofu team diff`): list only real bugs, regressions, security issues, or missing tests with file + line. Skip nitpicks and long praise.',
    },
  },
  {
    id: 'builtin:game-designer',
    name: 'Game Designer',
    builtin: true,
    member: {
      role: 'game-designer',
      kind: 'claude',
      model: 'sonnet',
      effort: 'medium',
      note: 'Game mechanics, balance, UI feel and asset specs',
      context: 'Define mechanics, tuning tables, state flows, and asset specs crisply. Pin numbers/contracts with `tofu mem` / `tofu team note` so coders build without guessing.',
    },
  },
  {
    id: 'builtin:debugger',
    name: 'Debugger',
    builtin: true,
    member: {
      role: 'debugger',
      kind: 'agy',
      model: 'gemini-4-neon-medium',
      mode: 'accept-edits',
      fresh: true,
      note: 'Reproduces bugs, fixes root cause and adds a regression test',
      context: 'Reproduce the failure first, fix the root cause with minimal diff, add/run a regression test, and report root cause + fix in 3 lines.',
    },
  },
  {
    id: 'builtin:explorer',
    name: 'Explorer',
    builtin: true,
    member: {
      role: 'explorer',
      kind: 'agy',
      model: 'gemini-4-neon-low',
      mode: 'plan',
      fresh: true,
      note: 'Reads codebase and docs, reports compact facts',
      context: 'Read-only exploration. Return exact file paths, symbol names, and line numbers in bullet points — no walls of prose.',
    },
  },
]

export function loadCustomRoles(): RolePreset[] {
  try {
    const raw = localStorage.getItem(STORAGE_KEY)
    if (!raw) return []
    const parsed = JSON.parse(raw)
    if (!Array.isArray(parsed)) return []
    return parsed.filter((x): x is RolePreset => !!x && typeof x.id === 'string' && typeof x.name === 'string' && !!x.member?.role)
  } catch {
    return []
  }
}

export function saveCustomRole(name: string, m: Member): RolePreset[] {
  const cleanName = name.trim() || m.role
  const slug = roleSlug(cleanName) || 'role'
  const preset: RolePreset = {
    id: `custom:${slug}`,
    name: cleanName,
    member: {
      role: slug,
      kind: m.kind,
      model: m.model,
      effort: m.effort,
      mode: m.mode,
      max: m.max,
      note: m.note,
      owns: m.owns,
      context: m.context,
      subagents: m.subagents,
      worktree: m.worktree,
      fresh: m.fresh,
      warn_pct: m.warn_pct,
      stop_pct: m.stop_pct,
      device: m.device,
    },
  }
  const existing = loadCustomRoles().filter((x) => x.id !== preset.id)
  const next = [preset, ...existing]
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(next))
  } catch {
    /* ignore storage errors */
  }
  return next
}

export function deleteCustomRole(id: string): RolePreset[] {
  const next = loadCustomRoles().filter((x) => x.id !== id)
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(next))
  } catch {
    /* ignore storage errors */
  }
  return next
}

export function allRolePresets(): RolePreset[] {
  return [...loadCustomRoles(), ...BUILTIN_ROLES]
}
