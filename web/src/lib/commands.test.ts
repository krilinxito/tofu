import { describe, expect, it } from 'vitest'
import { commandsFor, matchSlashCommands } from './commands'

describe('agent commands', () => {
  it('lists agent-specific commands and hides terminal-only ones in chat', () => {
    const claudeChat = commandsFor('claude', 'chat').map((c) => c.id)
    expect(claudeChat).toContain('compact')
    expect(claudeChat).toContain('rewind')
    expect(claudeChat).toContain('cycle-mode')
    expect(claudeChat).not.toContain('goal')
    expect(claudeChat).not.toContain('ctrl-l')

    const claudeTerm = commandsFor('claude', 'terminal').map((c) => c.id)
    expect(claudeTerm).toContain('ctrl-l')

    const agyChat = commandsFor('agy', 'chat').map((c) => c.id)
    expect(agyChat).toContain('goal')
    expect(agyChat).toContain('grill-me')
    expect(agyChat).not.toContain('rewind')

    const ocTerm = commandsFor('opencode', 'terminal').map((c) => c.id)
    expect(ocTerm).toContain('oc-models')
    expect(ocTerm).toContain('ctrl-l')

    const cxTerm = commandsFor('codex', 'terminal').map((c) => c.id)
    expect(cxTerm).toContain('cx-model')
    expect(cxTerm).toContain('cx-approvals')
  })

  it('filters slash autocomplete only while typing a leading slash command', () => {
    expect(matchSlashCommands('claude', 'hello')).toEqual([])
    expect(matchSlashCommands('claude', '/compact now')).toEqual([])
    expect(matchSlashCommands('claude', '/comp').map((c) => c.label)).toEqual(['/compact'])
    expect(matchSlashCommands('agy', '/gr').map((c) => c.label)).toEqual(['/grill-me'])
  })
})
