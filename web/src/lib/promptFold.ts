/**
 * Splits Tofu-generated system/role/relay/factory boilerplate from the actual
 * user or delegated task so Reader.svelte can show a clean chat bubble with a
 * collapsible Hobonichi audit stamp above it (ADR 0036).
 */
export interface SplitPrompt {
  metaBadge: string
  systemBlock: string
  userBody: string
}

const COMPACT_ROLE_RE = /^\[Role:\s*([a-z0-9-]+)[^\]]*\]/i
const LEGACY_ROLE_RE = /^You are the ([a-z0-9-]+) in a team in Tofu\b/i
const ORCHESTRATOR_MARKER = 'You are the orchestrator of a team in Tofu.'
const RELAY_PREFIX = '[Tofu Relay Handoff]'
const FACTORY_LINE_RE = /^\[(Factory mode|Verification gate):[^\]]*\]$/i

export function splitSystemPrompt(raw: string): SplitPrompt {
  const text = (raw ?? '').replace(/\r\n/g, '\n').trim()
  if (!text) return { metaBadge: '', systemBlock: '', userBody: '' }

  // 1. Relay handoff brief (`[Tofu Relay Handoff]...`)
  if (text.startsWith(RELAY_PREFIX)) {
    const taskMatch = /\n## Current Task\n([\s\S]*?)(?:\n## Last Progress|\n## |$)/.exec(text)
    const extracted = taskMatch ? taskMatch[1].trim() : ''
    return {
      metaBadge: 'Relay brief',
      systemBlock: text,
      userBody: extracted || 'Continuing task from previous agent.',
    }
  }

  // 2. Compact v0.29 role brief (`[Role: coder | ...]\n...\n---\n[Task]\n<body>`)
  const compactMatch = COMPACT_ROLE_RE.exec(text)
  if (compactMatch) {
    const role = compactMatch[1]
    const sep = text.indexOf('\n---\n[Task]')
    if (sep >= 0) {
      const header = text.slice(0, sep + '\n---\n[Task]'.length).trim()
      const body = text.slice(sep + '\n---\n[Task]'.length).trim()
      return { metaBadge: `Role brief · ${role}`, systemBlock: header, userBody: body }
    }
    const nl = text.indexOf('\n')
    if (nl >= 0) {
      return {
        metaBadge: `Role brief · ${role}`,
        systemBlock: text.slice(0, nl).trim(),
        userBody: text.slice(nl + 1).trim(),
      }
    }
    return { metaBadge: `Role brief · ${role}`, systemBlock: text, userBody: '' }
  }

  // 3. Legacy role brief (`You are the <role> in a team in Tofu... --- Your first task:`)
  const legacyMatch = LEGACY_ROLE_RE.exec(text)
  if (legacyMatch) {
    const role = legacyMatch[1]
    const marker = '\n---\nYour first task:'
    const idx = text.indexOf(marker)
    if (idx >= 0) {
      const header = text.slice(0, idx + marker.length).trim()
      const body = text.slice(idx + marker.length).trim()
      return { metaBadge: `Role brief · ${role}`, systemBlock: header, userBody: body }
    }
  }

  // 4. Orchestrator setup (`<goal>\n\n---\nYou are the orchestrator...` or standalone)
  const orchIdx = text.indexOf(ORCHESTRATOR_MARKER)
  if (orchIdx >= 0) {
    const before = text.slice(0, orchIdx).trim()
    if (!before) {
      return { metaBadge: 'Orchestrator setup', systemBlock: text, userBody: '' }
    }
    const cleanedGoal = before.replace(/\n*---\s*$/, '').trim()
    // Also strip trailing Factory directives out of the goal into the system block if present.
    const inner = extractFactoryLines(cleanedGoal)
    const sys = inner.factoryLines.length
      ? `${inner.factoryLines.join('\n')}\n\n${text.slice(orchIdx).trim()}`
      : text.slice(orchIdx).trim()
    return {
      metaBadge: 'Orchestrator setup',
      systemBlock: sys,
      userBody: inner.cleanBody,
    }
  }

  // 5. Factory directive lines (`[Factory mode: ...]`, `[Verification gate: ...]`)
  const fac = extractFactoryLines(text)
  if (fac.factoryLines.length > 0) {
    return {
      metaBadge: 'Factory directive',
      systemBlock: fac.factoryLines.join('\n'),
      userBody: fac.cleanBody,
    }
  }

  return { metaBadge: '', systemBlock: '', userBody: text }
}

function extractFactoryLines(text: string): { factoryLines: string[]; cleanBody: string } {
  const lines = text.split('\n')
  const factoryLines: string[] = []
  const kept: string[] = []
  for (const line of lines) {
    if (FACTORY_LINE_RE.test(line.trim())) {
      factoryLines.push(line.trim())
    } else {
      kept.push(line)
    }
  }
  return {
    factoryLines,
    cleanBody: kept.join('\n').replace(/\n{3,}/g, '\n\n').trim(),
  }
}
