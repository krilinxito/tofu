// What each agent can start with (DESIGN §13.1): models from the device
// (`GET /models/{kind}`) and the agents' own effort levels.
import type { Daemon } from './api'
import type { Model } from './types'

export const efforts: Record<string, string[]> = {
  claude: ['low', 'medium', 'high', 'xhigh', 'max'],
  agy: ['none', 'low', 'medium', 'high', 'xhigh', 'max'],
}

/** agy's --mode: how much it may do without asking. */
export const modes: { id: string; name: string }[] = [
  { id: '', name: 'Asks first' },
  { id: 'accept-edits', name: 'Accepts edits' },
  { id: 'auto', name: 'Auto' },
  { id: 'plan', name: 'Plans only' },
]

const cache = $state<Record<string, Model[]>>({})
const asked = new Set<string>()

/** The models a device offers for an agent kind; [] until they arrive. */
export function modelsOf(api: Daemon, base: string, kind: string): Model[] {
  const key = `${base} ${kind}`
  if (!asked.has(key) && kind !== 'shell') {
    asked.add(key)
    api
      .models(kind)
      .then((ms) => {
        cache[key] = ms
      })
      .catch(() => asked.delete(key))
  }
  return cache[key] ?? []
}

/** A model's name for a chip: its list name, else the id itself. */
export function modelName(ms: Model[], id?: string): string {
  if (!id) return 'Default'
  return ms.find((m) => m.id === id)?.name ?? id
}
