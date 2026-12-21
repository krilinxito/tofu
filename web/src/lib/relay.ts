import type { Dev } from './state.svelte'
import type { Agent, Handoff, Session, TeamRequest } from './types'

/** Finds an online device matching `target` (case-insensitive) by name or tag. */
export function findTargetDevice(devices: Dev[], target: string): Dev | undefined {
  const needle = target.trim().toLowerCase()
  if (!needle) return undefined
  const online = devices.filter((d) => d.online === true)
  return (
    online.find(
      (d) =>
        d.name.toLowerCase() === needle ||
        (d.info?.name ? d.info.name.toLowerCase() === needle : false),
    ) ??
    online.find((d) => (d.info?.tags ?? []).some((t) => t.toLowerCase() === needle))
  )
}

/** An actionable item across all devices' live sessions. */
export type InboxItem =
  | { kind: 'approval'; device: Dev; session: Session; handoff: Handoff }
  | { kind: 'team_start'; device: Dev; session: Session; request: TeamRequest }
  | { kind: 'remote'; device: Dev; session: Session; handoff: Handoff; target?: Dev }
  | { kind: 'needs_input'; device: Dev; session: Session; agent: Agent }
  | { kind: 'attention'; device: Dev; session: Session; agent: Agent }

const URGENCY: Record<InboxItem['kind'], number> = {
  approval: 0,
  team_start: 0,
  remote: 1,
  needs_input: 2,
  attention: 3,
}

const REMOTE_OPEN_STATES = new Set(['starting', 'sent', 'working', 'needs_input'])

/** True when a handoff is a cross-device handoff awaiting dispatch or reply sync. */
export function isActionableRemote(h: Handoff): boolean {
  if (h.state === 'remote') return true
  return !!h.device && REMOTE_OPEN_STATES.has(h.state)
}

function itemTime(item: InboxItem): number {
  if (item.kind === 'approval' || item.kind === 'remote') {
    return item.handoff.at || item.session.updated_at || 0
  }
  if (item.kind === 'team_start') {
    return item.request.at || item.session.updated_at || 0
  }
  return item.agent.updated_at || item.agent.created_at || item.session.updated_at || 0
}

/** Collects actionable items across all devices' live sessions, sorted by
 *  urgency (approval -> remote -> needs_input -> attention), then newest first. */
export function collectInbox(devices: Dev[]): InboxItem[] {
  const items: InboxItem[] = []
  for (const device of devices) {
    for (const session of device.sessions) {
      if (session.ended_at) continue
      if (session.team_request?.state === 'pending') {
        items.push({ kind: 'team_start', device, session, request: session.team_request })
      }
      for (const handoff of session.handoffs ?? []) {
        if (handoff.state === 'approval') {
          items.push({ kind: 'approval', device, session, handoff })
        } else if (isActionableRemote(handoff)) {
          const target = handoff.device ? findTargetDevice(devices, handoff.device) : undefined
          items.push({ kind: 'remote', device, session, handoff, target })
        }
      }
      for (const agent of session.agents) {
        if (agent.state === 'ended') continue
        if (agent.state === 'needs_input') {
          items.push({ kind: 'needs_input', device, session, agent })
        } else if (agent.attention) {
          items.push({ kind: 'attention', device, session, agent })
        }
      }
    }
  }
  return items.sort((a, b) => URGENCY[a.kind] - URGENCY[b.kind] || itemTime(b) - itemTime(a))
}

/** Dispatches a remote handoff onto `targetDev` and updates the source daemon. */
export async function dispatchRemoteHandoff(
  sourceDev: Dev,
  session: Session,
  handoff: Handoff,
  targetDev: Dev,
  targetProject?: string,
): Promise<{ remoteSessionId: string; remoteAgentId: string }> {
  let projects = targetDev.projects
  if (!projects) {
    try {
      projects = await targetDev.api.projects()
    } catch {
      projects = []
    }
  }
  const hasSameProject = projects.some((p) => p.id === session.project)
  const project = hasSameProject ? session.project : targetProject || 'scratch'

  const member = session.team?.members.find((m) => m.role === handoff.role)
  const taskText = member?.brief ? `${member.brief}\n\n${handoff.text}` : handoff.text
  const { session: remote } = await targetDev.api.createSession({
    project,
    title: `Remote · ${handoff.role}`,
    agent: handoff.kind,
    ...(member?.model ? { model: member.model } : {}),
    ...(member?.effort ? { effort: member.effort } : {}),
    ...(member?.mode ? { mode: member.mode } : {}),
    task: taskText,
  })
  const remoteSessionId = remote.id
  const remoteAgentId = remote.agents[0]?.id ?? ''

  await sourceDev.api.relayHandoff(session.id, handoff.id, {
    state: 'working',
    remote_session: remoteSessionId,
    remote_agent: remoteAgentId,
  })

  return { remoteSessionId, remoteAgentId }
}

/** Checks if the remote agent finished; if so, relays its final reply back to
 *  `sourceDev` and returns `true`. */
export async function completeRemoteHandoff(
  sourceDev: Dev,
  session: Session,
  handoff: Handoff,
  targetDev: Dev,
): Promise<boolean> {
  if (!handoff.remote_session) return false

  const pickAgent = (s: Session | undefined): Agent | undefined =>
    s?.agents.find((a) => (handoff.remote_agent ? a.id === handoff.remote_agent : true)) ?? s?.agents[0]

  let remoteSession: Session | undefined = targetDev.sessions.find((s) => s.id === handoff.remote_session)
  let agent = pickAgent(remoteSession)

  if ((!agent || (agent.state !== 'idle' && agent.state !== 'ended')) && typeof targetDev.api?.sessions === 'function') {
    try {
      const list = await targetDev.api.sessions()
      const fresh = list.find((s) => s.id === handoff.remote_session)
      if (fresh) {
        remoteSession = fresh
        agent = pickAgent(fresh)
      }
    } catch {
      /* keep cached session if refresh fails */
    }
  }

  if (!remoteSession || !agent || (agent.state !== 'idle' && agent.state !== 'ended')) {
    return false
  }

  let reply = `Completed on ${targetDev.name}`
  try {
    const page = await targetDev.api.transcript(remoteSession.id, agent.id, { limit: 50 })
    for (let i = page.items.length - 1; i >= 0; i--) {
      const it = page.items[i]
      if (it.kind === 'text' && it.text?.trim()) {
        reply = it.text.trim()
        break
      }
    }
  } catch {
    /* keep fallback reply */
  }

  await sourceDev.api.relayHandoff(session.id, handoff.id, {
    state: agent.state === 'ended' ? 'ended' : 'done',
    reply,
  })
  return true
}
