// What each agent can start with (DESIGN §13.1): models from the device
// (`GET /models/{kind}`) and the agents' own effort levels.
import type { Daemon } from './api'
import type { Model } from './types'

export const efforts: Record<string, string[]> = {
  claude: ['low', 'medium', 'high', 'xhigh', 'max'],
  agy: ['none', 'low', 'medium', 'high', 'xhigh', 'max'],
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
  { id: '', name: 'Asks first' },
  { id: 'auto', name: 'Auto' },
  { id: 'bypass', name: 'Turbo (Full Auto)' },
]

export function modesFor(kind: string): { id: string; name: string }[] {
  if (kind === 'claude' || kind === 'agy') return modes
  if (kind === 'codex') return codexModes
  return []
}

const cache = $state<Record<string, Model[]>>({})
const pending = $state<Record<string, boolean>>({})
const asked = new Set<string>()

/** The models a device offers for an agent kind; [] until they arrive. */
export function modelsOf(api: Daemon, base: string, kind: string): Model[] {
  const key = `${base} ${kind}`
  if (!asked.has(key) && kind && kind !== 'shell') {
    asked.add(key)
    pending[key] = true
    api
      .models(kind)
      .then((ms) => {
        cache[key] = ms
        // Do not permanently freeze an empty response (e.g. CLI slow on first boot).
        if (ms.length === 0) {
          setTimeout(() => asked.delete(key), 15_000)
        }
      })
      .catch(() => asked.delete(key))
      .finally(() => {
        delete pending[key]
      })
  }
  return cache[key] ?? []
}

/** True while GET /models/{kind} is in flight for this device and agent kind. */
export function modelsLoading(base: string, kind: string): boolean {
  if (!kind || kind === 'shell') return false
  return !!pending[`${base} ${kind}`]
}

/** A model's name for a chip: its list name, else the id itself. */
export function modelName(ms: Model[], id?: string): string {
  if (!id) return 'Default'
  return ms.find((m) => m.id === id)?.name ?? id
}
