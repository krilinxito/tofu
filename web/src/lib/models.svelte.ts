// What each agent can start with (DESIGN §13.1): models from the device
// (`GET /models/{kind}`) and the agents' own effort levels.
import type { Daemon } from './api'
import type { Model } from './types'

export const efforts: Record<string, string[]> = {
  claude: ['low', 'medium', 'high', 'xhigh', 'max'],
  agy: ['none', 'low', 'medium', 'high', 'xhigh', 'max'],
  opencode: ['none', 'minimal', 'low', 'medium', 'high', 'xhigh', 'max'], // each model takes some of them
  codex: ['minimal', 'low', 'medium', 'high', 'xhigh', 'max'], // the same
}

/** Permission modes supported by agy and claude (ADR 0031, ADR 0036). */
export const modes: { id: string; name: string }[] = [
  { id: '', name: 'Asks first' },
  { id: 'accept-edits', name: 'Accepts edits' },
  { id: 'auto', name: 'Auto' },
  { id: 'plan', name: 'Plans only' },
  { id: 'bypass', name: 'Turbo (Full Auto)' },
]

export const claudeModes = modes

export const codexModes: { id: string; name: string }[] = [
  { id: '', name: "Codex's own rules" },
  { id: 'default', name: 'Asks first' },
  { id: 'auto', name: 'Auto (Codex reviews)' },
  { id: 'plan', name: 'Plans only' },
  { id: 'bypass', name: 'Turbo (Full Auto)' },
]

export const opencodeModes: { id: string; name: string }[] = [
  { id: '', name: "OpenCode's own rules" },
  { id: 'plan', name: 'Plans only' },
  { id: 'bypass', name: 'Turbo (Full Auto)' },
]

/** A permission mode picked for a whole session, as one kind of agent takes it. */
export function modeForKind(kind: string, chosen: string | undefined): string | undefined {
  if (!chosen) return undefined
  if (kind === 'codex' && chosen === 'accept-edits') return 'auto'
  return modesFor(kind).some((m) => m.id === chosen) ? chosen : undefined
}

export function modesFor(kind: string): { id: string; name: string }[] {
  if (kind === 'claude' || kind === 'agy') return modes
  if (kind === 'codex') return codexModes
  if (kind === 'opencode') return opencodeModes
  return []
}

const cache = $state<Record<string, Model[]>>({})
const loaded = $state<Record<string, boolean>>({})
const asked = new Set<string>()

/** The models a device offers for an agent kind; [] until they arrive.
 *  Never mutates reactive `$state` synchronously so it is safe inside `$derived`. */
export function modelsOf(api: Daemon, base: string, kind: string): Model[] {
  const key = `${base} ${kind}`
  if (!asked.has(key) && kind && kind !== 'shell') {
    asked.add(key)
    api
      .models(kind)
      .then((ms) => {
        cache[key] = ms
        loaded[key] = true
        // Do not permanently freeze an empty response (e.g. CLI slow on first boot).
        if (ms.length === 0) {
          setTimeout(() => asked.delete(key), 15_000)
        }
      })
      .catch(() => {
        asked.delete(key)
        loaded[key] = true
      })
  }
  return cache[key] ?? []
}

/** True while GET /models/{kind} has not yet settled for this device and agent kind. */
export function modelsLoading(base: string, kind: string): boolean {
  if (!kind || kind === 'shell') return false
  return !loaded[`${base} ${kind}`]
}

/** A model's name for a chip: its list name, else the id itself. */
export function modelName(ms: Model[], id?: string): string {
  if (!id) return 'Default'
  return ms.find((m) => m.id === id)?.name ?? id
}
