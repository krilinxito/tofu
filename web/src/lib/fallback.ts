import { groupModels, idFor } from './efforts'
import { kindLabel } from './sessions'
import type { Agent, FallbackRule, FallbackSettings, FallbackTarget, Model, Team } from './types'

export const FALLBACK_KINDS = ['claude', 'agy', 'codex', 'opencode'] as const

export const DEFAULT_FALLBACK: FallbackSettings = {
  mode: 'both',
  on_quota: true,
  on_error: true,
  max_hops: 2,
  rules: [],
}

export function normalizeFallback(raw?: FallbackSettings | null): FallbackSettings {
  if (!raw) return cloneFallback(DEFAULT_FALLBACK)
  return {
    mode: raw.mode === 'off' || raw.mode === 'factory' || raw.mode === 'both' ? raw.mode : 'both',
    on_quota: raw.on_quota ?? true,
    on_error: raw.on_error ?? true,
    max_hops: Math.min(4, Math.max(1, Number(raw.max_hops) || 2)),
    rules: (raw.rules ?? []).map((r) => ({
      from_kind: r.from_kind,
      from_model: r.from_model || undefined,
      chain: (r.chain ?? []).map((t) => ({
        kind: t.kind,
        model: t.model || undefined,
        effort: t.effort || undefined,
        mode: t.mode || undefined,
      })),
    })),
  }
}

export function cloneFallback(cfg: FallbackSettings): FallbackSettings {
  return {
    ...cfg,
    rules: cfg.rules.map((r) => ({
      ...r,
      chain: r.chain.map((t) => ({ ...t })),
    })),
  }
}

export function effectiveAgentModel(a: Pick<Agent, 'model' | 'running'>): string {
  return (a.model || a.running?.model || '').trim()
}

function modelMatches(pattern: string | undefined, actual: string): boolean {
  const pat = (pattern ?? '').trim().toLowerCase()
  if (!pat) return true
  const got = actual.trim().toLowerCase()
  if (!got) return false
  return got === pat || got.includes(pat)
}

/**
 * Mirrors daemon matchingChainLocked (ADR 0035):
 * 1. Role-level Member.fallback override when set.
 * 2. Specific (from_kind + from_model) rule match.
 * 3. Wildcard (from_kind + empty from_model) rule match.
 */
export function matchFallbackChain(
  agent: Pick<Agent, 'kind' | 'model' | 'running' | 'role'>,
  team?: Team,
  cfg?: FallbackSettings,
): FallbackTarget[] {
  if (agent.role && team?.members?.length) {
    const m = team.members.find((x) => x.role === agent.role)
    if (m?.fallback?.length) return m.fallback
  }
  const rules = cfg?.rules ?? []
  if (!rules.length) return []
  const kind = agent.kind.toLowerCase()
  const model = effectiveAgentModel(agent)

  // Specific model rule first.
  for (const r of rules) {
    if (r.from_kind.toLowerCase() !== kind) continue
    if (!r.from_model?.trim()) continue
    if (modelMatches(r.from_model, model)) return r.chain
  }
  // Wildcard rule for that provider.
  for (const r of rules) {
    if (r.from_kind.toLowerCase() !== kind) continue
    if (r.from_model?.trim()) continue
    return r.chain
  }
  return []
}

function targetSig(kind: string, model?: string): string {
  return `${kind.trim().toLowerCase()}|${(model ?? '').trim().toLowerCase()}`
}

/** First usable target in the matched chain (skipping self and uninstalled kinds). */
export function nextFallbackTarget(
  agent: Pick<Agent, 'kind' | 'model' | 'running' | 'role'>,
  team?: Team,
  cfg?: FallbackSettings,
  installedKinds?: string[],
): FallbackTarget | null {
  const chain = matchFallbackChain(agent, team, cfg)
  const selfSig = targetSig(agent.kind, effectiveAgentModel(agent))
  const avail = installedKinds?.length ? new Set(installedKinds) : null
  for (const t of chain) {
    if (!t.kind) continue
    if (avail && !avail.has(t.kind)) continue
    if (targetSig(t.kind, t.model) === selfSig) continue
    return t
  }
  return null
}

const shortKindName: Record<string, string> = {
  claude: 'Claude',
  agy: 'Agy',
  codex: 'Codex',
  opencode: 'OpenCode',
}

/** Human-friendly concise label for a target, e.g. "Agy · Carbon" or "Claude · Sonnet (high)". */
export function formatTargetLabel(t: Pick<FallbackTarget, 'kind' | 'model' | 'effort'>, models?: Model[]): string {
  const k = shortKindName[t.kind] ?? kindLabel[t.kind] ?? t.kind
  if (!t.model) return t.effort ? `${k} (${t.effort})` : k
  const resolved = models?.find((m) => m.id === t.model)?.name ?? t.model
  const nice = resolved.replace(/^Gemini\s+/i, '').replace(/^Claude\s+/i, '')
  return `${k} · ${nice}${t.effort ? ` (${t.effort})` : ''}`
}

/** Common model match suggestions per provider for the "When" filter input. */
export function modelFilterPresets(kind: string): { value: string; label: string }[] {
  if (kind === 'claude') {
    return [
      { value: '', label: 'Any Claude model' },
      { value: 'opus', label: 'Opus (matches any Opus)' },
      { value: 'sonnet', label: 'Sonnet (matches any Sonnet)' },
      { value: 'haiku', label: 'Haiku (matches any Haiku)' },
    ]
  }
  if (kind === 'agy') {
    return [
      { value: '', label: 'Any Antigravity model' },
      { value: 'carbon', label: 'Carbon (matches any Carbon)' },
      { value: 'neon', label: 'Neon (matches any Neon)' },
      { value: 'helium', label: 'Helium (matches any Helium)' },
      { value: 'hydrogen', label: 'Hydrogen (matches any Hydrogen)' },
      { value: 'claude', label: '3rd-party Claude on Agy' },
    ]
  }
  return [{ value: '', label: `Any ${kindLabel[kind] ?? kind} model` }]
}

export interface StarterPreset {
  id: string
  label: string
  detail: string
  rule: FallbackRule
}

function pickModelId(models: Model[] | undefined, needle: string): string | undefined {
  if (!models?.length) return undefined
  const grouped = groupModels(models)
  const hit = grouped.find((c) => c.name.toLowerCase().includes(needle) || c.key.toLowerCase().includes(needle))
  return hit ? idFor(hit, 'high') : undefined
}

/** 1-click starter fallback rules tailored to the providers & models installed on this device. */
export function starterPresets(
  installedKinds: string[],
  modelsByKind: Record<string, Model[]> = {},
): StarterPreset[] {
  const has = (k: string) => installedKinds.includes(k)
  const out: StarterPreset[] = []
  const agyModels = modelsByKind.agy ?? []
  const claudeModels = modelsByKind.claude ?? []

  if (has('claude') && has('agy')) {
    const carbonId = pickModelId(agyModels, 'carbon')
    const neonId = pickModelId(agyModels, 'neon')
    const opusChain: FallbackTarget[] = []
    if (carbonId) opusChain.push({ kind: 'agy', model: carbonId })
    if (neonId && neonId !== carbonId) opusChain.push({ kind: 'agy', model: neonId })
    if (!opusChain.length) opusChain.push({ kind: 'agy' })
    if (has('codex')) opusChain.push({ kind: 'codex' })

    out.push({
      id: 'opus-to-carbon',
      label: carbonId ? 'Opus → Carbon' + (neonId ? ' → Neon' : '') : 'Claude Opus → Antigravity',
      detail: 'If Opus caps or errors, hand off to Antigravity Gemini pool',
      rule: { from_kind: 'claude', from_model: 'opus', chain: opusChain },
    })

    const sonnetId = pickModelId(claudeModels, 'sonnet')
    out.push({
      id: 'agy-to-claude',
      label: 'Antigravity → Claude Sonnet',
      detail: 'If Antigravity caps or errors, continue on Claude',
      rule: {
        from_kind: 'agy',
        chain: [{ kind: 'claude', model: sonnetId ?? 'sonnet' }],
      },
    })
  }

  if (has('claude') && has('codex')) {
    out.push({
      id: 'claude-to-codex',
      label: 'Claude → Codex',
      detail: 'Any Claude agent falls back to Codex CLI',
      rule: { from_kind: 'claude', chain: [{ kind: 'codex' }] },
    })
  }

  if (has('agy') && has('codex')) {
    out.push({
      id: 'agy-to-codex',
      label: 'Antigravity → Codex',
      detail: 'Any Antigravity agent falls back to Codex CLI',
      rule: { from_kind: 'agy', chain: [{ kind: 'codex' }] },
    })
  }

  return out
}
