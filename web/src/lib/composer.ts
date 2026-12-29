// Shared helpers for the chat-first New Session / Home composer, CLI banner,
// and in-chat Team Proposal cards (v0.32.0, ADR 0040).
import { formatMentionSpec } from './mentions'
import { kindLabel } from './sessions'
import type { Blueprint, CLIStatus, Member, TeamRequest } from './types'

/** Returns coding agent CLIs installed on a device (excluding plain shell). */
export function installedCodingAgents(agents?: string[] | null): string[] {
  return (agents ?? []).filter((k) => k && k !== 'shell')
}

/** True when every local role in a blueprint can run on the device's installed CLIs. */
export function blueprintRunnable(bp: Blueprint, available: string[], deviceName?: string, tags?: string[] | null): boolean {
  const avail = new Set(available)
  const devName = deviceName?.toLowerCase() ?? ''
  const tagSet = new Set((tags ?? []).map((t) => t.toLowerCase()))
  return bp.team.members.every((m) => {
    if (m.device) {
      const target = m.device.toLowerCase()
      const local = (devName && target === devName) || tagSet.has(target)
      if (!local) return true
    }
    return avail.has(m.kind)
  })
}

export interface CliBannerIssue {
  kind: 'connect' | 'outdated'
  agents: CLIStatus[]
  message: string
  actionLabel?: string
  updateHint?: string
}

/** Derives calm, actionable onboarding issues from GET /api/v1/cli/status.
 *  Returns an empty list once all installed CLIs are connected and up to date. */
export function collectCliIssues(statuses: CLIStatus[]): CliBannerIssue[] {
  const installed = statuses.filter((s) => s.installed)
  const needConnect = installed.filter((s) => !s.mcp_connected || (s.hooks_supported && !s.hooks_connected))
  const outdated = installed.filter((s) => !!s.outdated_warning)
  const issues: CliBannerIssue[] = []

  if (needConnect.length === 1) {
    const one = needConnect[0]
    const name = kindLabel[one.agent] ?? one.agent
    const missing: string[] = []
    if (one.hooks_supported && !one.hooks_connected) missing.push('hooks')
    if (!one.mcp_connected) missing.push('MCP')
    issues.push({
      kind: 'connect',
      agents: [one],
      message: `${name} isn't connected yet (${missing.join(' and ')}).`,
      actionLabel: `Connect ${name}`,
    })
  } else if (needConnect.length > 1) {
    const names = needConnect.map((s) => kindLabel[s.agent] ?? s.agent).join(', ')
    issues.push({
      kind: 'connect',
      agents: needConnect,
      message: `${names} need Tofu hooks or MCP connected.`,
      actionLabel: 'Connect CLIs',
    })
  }

  for (const st of outdated) {
    issues.push({
      kind: 'outdated',
      agents: [st],
      message: st.outdated_warning!,
      updateHint: st.update_hint,
    })
  }

  return issues
}

export interface ProposalRoleRow {
  role: string
  kind: string
  kindName: string
  spec: string
  skills: string[]
  owns?: string
  worktree?: boolean
  focus: string
}

/** Formats the proposed worker roles of a TeamRequest for TeamProposalCard.svelte. */
export function proposalRoleRows(req: TeamRequest): ProposalRoleRow[] {
  return req.team.members
    .filter((m) => m.role !== 'orchestrator')
    .map((m) => ({
      role: m.role,
      kind: m.kind,
      kindName: kindLabel[m.kind] ?? m.kind,
      spec: formatMentionSpec({
        kind: m.kind,
        model: m.model,
        effort: m.effort,
        mode: m.mode,
        max: m.max,
        stopPct: m.stop_pct,
      }),
      skills: (m.skills ?? []).filter(Boolean),
      owns: m.owns?.trim() || undefined,
      worktree: !!m.worktree,
      focus: firstLineFocus(m),
    }))
}

function firstLineFocus(m: Member): string {
  const note = m.note?.trim()
  if (note) return note
  const ctx = m.context?.trim() ?? ''
  for (const line of ctx.split('\n')) {
    const clean = line.replace(/^[-*•#\s]+/, '').trim()
    if (clean) return clean.length > 140 ? clean.slice(0, 139) + '…' : clean
  }
  return ''
}

/** Derives a compact display title for a pending TeamRequest card. */
export function proposalTitle(req: TeamRequest): string {
  const name = req.blueprint?.trim()
  if (!name || name.toLowerCase() === 'custom team') return 'Proposed team'
  return `Proposed team: ${name}`
}
