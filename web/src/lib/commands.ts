// CLI slash commands and shortcuts Tofu can type into each agent's own
// interactive input (DESIGN §20: Tofu is a window, never a harness).

import type { ExtItem } from './types'

export type CommandGroup = 'skills' | 'context' | 'mode' | 'workflow' | 'tools' | 'keys'

export interface AgentCommand {
  id: string
  label: string
  description: string
  group: CommandGroup
  /** Slash command text sent to the agent. */
  send?: string
  /** Fill into composer with a trailing space so the user can add arguments. */
  fill?: boolean
  /** Multiplexer keys sent via POST /keys in chat view. */
  keys?: string[]
  /** Raw VT sequence sent over the PTY socket in terminal view. */
  terminalSeq?: string
  /** Ask confirmation before sending (destructive commands like /clear). */
  confirm?: boolean
  /** Likely opens an interactive CLI menu; prompt polling should look for it. */
  menu?: boolean
  /** Should only run while the agent is idle (not mid-turn). */
  idleOnly?: boolean
  /** Only show in terminal view. */
  terminalOnly?: boolean
}

export const GROUP_LABELS: Record<CommandGroup, string> = {
  skills: 'Skills',
  context: 'Context',
  mode: 'Model & mode',
  workflow: 'Workflow & review',
  tools: 'Tools & info',
  keys: 'Keys',
}

const SHARED: AgentCommand[] = [
  { id: 'compact', label: '/compact', description: 'Summarize context to free up space', group: 'context', send: '/compact', idleOnly: true },
  { id: 'clear', label: '/clear', description: 'Start a new, empty conversation', group: 'context', send: '/clear', confirm: true, idleOnly: true },
  { id: 'model', label: '/model', description: 'Switch model', group: 'mode', send: '/model', menu: true },
  { id: 'plan', label: '/plan', description: 'Enter or preview plan mode', group: 'mode', send: '/plan' },
  { id: 'cycle-mode', label: 'Shift+Tab', description: 'Cycle permission / edit mode', group: 'mode', keys: ['BTab'], terminalSeq: '\x1b[Z' },
  { id: 'usage', label: '/usage', description: 'Check subscription usage and quota', group: 'tools', send: '/usage' },
  { id: 'status', label: '/status', description: 'Show session and agent status', group: 'tools', send: '/status' },
  { id: 'mcp', label: '/mcp', description: 'Inspect connected MCP servers', group: 'tools', send: '/mcp', menu: true },
  { id: 'help', label: '/help', description: 'Show all CLI commands', group: 'tools', send: '/help' },
  { id: 'esc', label: 'Escape', description: 'Interrupt / stop current turn', group: 'keys', keys: ['Escape'], terminalSeq: '\x1b' },
  { id: 'ctrl-c', label: 'Ctrl+C', description: 'Cancel input or running process', group: 'keys', keys: ['C-c'], terminalSeq: '\x03' },
  { id: 'ctrl-l', label: 'Ctrl+L', description: 'Clear terminal screen', group: 'keys', terminalSeq: '\x0c', terminalOnly: true },
]

const CLAUDE: AgentCommand[] = [
  { id: 'context', label: '/context', description: 'Inspect what fills the context window', group: 'context', send: '/context' },
  { id: 'rewind', label: '/rewind', description: 'Rewind conversation or code to a checkpoint', group: 'context', send: '/rewind', menu: true },
  { id: 'effort', label: '/effort', description: 'Change reasoning effort', group: 'mode', send: '/effort', menu: true },
  { id: 'permissions', label: '/permissions', description: 'View or edit tool permissions', group: 'mode', send: '/permissions', menu: true },
  { id: 'fast', label: '/fast', description: 'Toggle fast mode', group: 'mode', send: '/fast' },
  { id: 'diff', label: '/diff', description: 'Show uncommitted git diff', group: 'workflow', send: '/diff' },
  { id: 'review', label: '/review', description: 'Ask Claude to review current changes', group: 'workflow', send: '/review' },
  { id: 'cost', label: '/cost', description: 'Show session token & cost summary', group: 'tools', send: '/cost' },
  { id: 'memory', label: '/memory', description: 'Open or edit CLAUDE.md memory', group: 'tools', send: '/memory', menu: true },
  { id: 'resume', label: '/resume', description: 'Switch to another conversation', group: 'tools', send: '/resume', menu: true },
  { id: 'export', label: '/export', description: 'Export this conversation', group: 'tools', send: '/export' },
  { id: 'ctrl-o', label: 'Ctrl+O', description: 'Toggle verbose transcript output', group: 'keys', keys: ['C-o'], terminalSeq: '\x0f' },
]

const AGY: AgentCommand[] = [
  { id: 'goal', label: '/goal', description: 'Run thoroughly until a goal is achieved', group: 'workflow', send: '/goal', fill: true },
  { id: 'grill-me', label: '/grill-me', description: 'Align on a plan via interactive interview', group: 'workflow', send: '/grill-me', fill: true },
  { id: 'boost', label: '/boost', description: 'Deep thinking, planning and verification', group: 'workflow', send: '/boost', fill: true },
  { id: 'learn', label: '/learn', description: 'Persist a correction or setup as a rule/skill', group: 'workflow', send: '/learn', fill: true },
  { id: 'schedule', label: '/schedule', description: 'Run on a recurring schedule or timer', group: 'workflow', send: '/schedule', fill: true },
  { id: 'browser', label: '/browser', description: 'Web browsing and interaction task', group: 'workflow', send: '/browser', fill: true },
  { id: 'teamwork', label: '/teamwork', description: 'Coordinate multiple autonomous agents', group: 'workflow', send: '/teamwork', fill: true },
  { id: 'skills', label: '/skills', description: 'List installed skills', group: 'tools', send: '/skills' },
]

const OPENCODE: AgentCommand[] = [
  { id: 'oc-models', label: '/models', description: 'Switch provider & model', group: 'mode', send: '/models' },
  { id: 'oc-tab', label: 'Tab', description: 'Switch OpenCode agent/mode', group: 'mode', keys: ['Tab'], terminalSeq: '\t' },
  { id: 'oc-new', label: '/new', description: 'Start a new session', group: 'context', send: '/new' },
  { id: 'oc-compact', label: '/compact', description: 'Compact conversation context', group: 'context', send: '/compact' },
  { id: 'oc-sessions', label: '/sessions', description: 'Switch between sessions', group: 'workflow', send: '/sessions' },
  { id: 'oc-undo', label: '/undo', description: 'Undo last turn and file edits', group: 'workflow', send: '/undo' },
  { id: 'oc-redo', label: '/redo', description: 'Redo undone turn', group: 'workflow', send: '/redo' },
  { id: 'oc-share', label: '/share', description: 'Share current session', group: 'tools', send: '/share' },
  { id: 'oc-help', label: '/help', description: 'Show OpenCode commands', group: 'tools', send: '/help' },
  { id: 'esc', label: 'Escape', description: 'Interrupt / cancel current action', group: 'keys', keys: ['Escape'], terminalSeq: '\x1b' },
  { id: 'ctrl-c', label: 'Ctrl+C', description: 'Cancel input or running process', group: 'keys', keys: ['C-c'], terminalSeq: '\x03' },
  { id: 'ctrl-l', label: 'Ctrl+L', description: 'Clear terminal screen', group: 'keys', terminalSeq: '\x0c', terminalOnly: true },
]

const CODEX: AgentCommand[] = [
  { id: 'cx-model', label: '/model', description: 'Switch Codex model', group: 'mode', send: '/model' },
  { id: 'cx-approvals', label: '/approvals', description: 'Change approval / sandbox mode', group: 'mode', send: '/approvals' },
  { id: 'cx-new', label: '/new', description: 'Start a new conversation', group: 'context', send: '/new' },
  { id: 'cx-compact', label: '/compact', description: 'Compact conversation context', group: 'context', send: '/compact' },
  { id: 'cx-diff', label: '/diff', description: 'Show uncommitted git diff', group: 'workflow', send: '/diff' },
  { id: 'cx-status', label: '/status', description: 'Show session and model status', group: 'tools', send: '/status' },
  { id: 'cx-mcp', label: '/mcp', description: 'Inspect connected MCP servers', group: 'tools', send: '/mcp' },
  { id: 'cx-help', label: '/help', description: 'Show Codex commands', group: 'tools', send: '/help' },
  { id: 'esc', label: 'Escape', description: 'Interrupt current turn', group: 'keys', keys: ['Escape'], terminalSeq: '\x1b' },
  { id: 'ctrl-c', label: 'Ctrl+C', description: 'Cancel input or running process', group: 'keys', keys: ['C-c'], terminalSeq: '\x03' },
  { id: 'ctrl-l', label: 'Ctrl+L', description: 'Clear terminal screen', group: 'keys', terminalSeq: '\x0c', terminalOnly: true },
]

const SHELL: AgentCommand[] = [
  { id: 'git-status', label: 'git status', description: 'Show working tree status', group: 'workflow', send: 'git status' },
  { id: 'git-diff', label: 'git diff --stat', description: 'Summary of modified files', group: 'workflow', send: 'git diff --stat' },
  { id: 'lazygit', label: 'lazygit', description: 'Open lazygit UI in this shell', group: 'workflow', send: 'lazygit' },
  { id: 'ctrl-c', label: 'Ctrl+C', description: 'Interrupt running process', group: 'keys', keys: ['C-c'], terminalSeq: '\x03' },
  { id: 'ctrl-l', label: 'Ctrl+L', description: 'Clear screen', group: 'keys', terminalSeq: '\x0c', terminalOnly: true },
]

const GROUP_ORDER: CommandGroup[] = ['skills', 'context', 'mode', 'workflow', 'tools', 'keys']

/** Turns an agent's installed skills into manual slash commands for the composer. */
export function skillCommands(items: ExtItem[], kind: string): AgentCommand[] {
  const seen = new Set<string>()
  const out: AgentCommand[] = []
  for (const it of items) {
    if (it.type !== 'skill' || it.agent !== kind || !it.name || seen.has(it.name)) continue
    seen.add(it.name)
    out.push({
      id: `skill:${it.name}`,
      label: `/${it.name}`,
      description: it.description || 'Installed skill',
      group: 'skills',
      send: `/${it.name}`,
      fill: true,
    })
  }
  return out.sort((a, b) => a.label.localeCompare(b.label))
}

/** All commands for an agent kind, ordered by group. */
export function commandsFor(kind: string, where: 'chat' | 'terminal' = 'chat', extra: AgentCommand[] = []): AgentCommand[] {
  let raw: AgentCommand[]
  if (kind === 'shell') raw = SHELL
  else if (kind === 'claude') raw = [...SHARED, ...CLAUDE]
  else if (kind === 'agy') raw = [...SHARED, ...AGY]
  else if (kind === 'opencode') raw = OPENCODE
  else if (kind === 'codex') raw = CODEX
  else raw = SHARED
  const filtered = [...extra, ...raw].filter((c) => (where === 'chat' ? !c.terminalOnly : true))
  return filtered.sort((a, b) => GROUP_ORDER.indexOf(a.group) - GROUP_ORDER.indexOf(b.group))
}

/** Slash commands matching the user's current composer text (when starting with '/'). */
export function matchSlashCommands(kind: string, text: string, extra: AgentCommand[] = []): AgentCommand[] {
  if (!text.startsWith('/') || /[\s\n]/.test(text)) return []
  const q = text.slice(1).toLowerCase()
  return commandsFor(kind, 'chat', extra).filter(
    (c) => c.send?.startsWith('/') && (c.send.slice(1).toLowerCase().includes(q) || c.description.toLowerCase().includes(q)),
  )
}

/** Copies text to the clipboard, with a fallback for non-secure contexts. */
export async function copyToClipboard(text: string): Promise<boolean> {
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text)
      return true
    }
  } catch {
    /* fallback below */
  }
  try {
    const el = document.createElement('textarea')
    el.value = text
    el.style.position = 'fixed'
    el.style.opacity = '0'
    document.body.appendChild(el)
    el.select()
    const ok = document.execCommand('copy')
    el.remove()
    return ok
  } catch {
    return false
  }
}
