import { describe, expect, it } from 'vitest'
import { splitSystemPrompt } from './promptFold'

describe('splitSystemPrompt', () => {
  it('leaves normal user prompts untouched', () => {
    const r = splitSystemPrompt('Fix the login button padding.')
    expect(r).toEqual({ metaBadge: '', systemBlock: '', userBody: 'Fix the login button padding.' })
  })

  it('folds compact v0.29 role briefs', () => {
    const msg = '[Role: coder | lead: orchestrator | owns: src/ | skills: /anti-slop]\n---\n[Task]\nImplement search filters.'
    const r = splitSystemPrompt(msg)
    expect(r.metaBadge).toBe('Role brief · coder')
    expect(r.systemBlock).toContain('[Role: coder')
    expect(r.userBody).toBe('Implement search filters.')
  })

  it('folds legacy role briefs for older sessions', () => {
    const msg = 'You are the worker in a team in Tofu. Your lead, the orchestrator, hands you tasks.\n\n---\nYour first task:\n\nAdd unit tests for parser.'
    const r = splitSystemPrompt(msg)
    expect(r.metaBadge).toBe('Role brief · worker')
    expect(r.systemBlock).toContain('You are the worker')
    expect(r.userBody).toBe('Add unit tests for parser.')
  })

  it('folds orchestrator setup while keeping the user goal visible', () => {
    const msg = 'Build dark mode\n\n---\nYou are the orchestrator of a team in Tofu. Keep going until the goal above is done.'
    const r = splitSystemPrompt(msg)
    expect(r.metaBadge).toBe('Orchestrator setup')
    expect(r.userBody).toBe('Build dark mode')
    expect(r.systemBlock).toContain('You are the orchestrator')
  })

  it('folds relay briefs and surfaces Current Task', () => {
    const msg =
      '[Tofu Relay Handoff] You are taking over for claude/opus (role: coder), which stopped because: 5h cap.\n\n## Current Task\nFinish the WebGL shader.\n\n## Last Progress From Previous Agent\nDone vertex shader.'
    const r = splitSystemPrompt(msg)
    expect(r.metaBadge).toBe('Relay brief')
    expect(r.userBody).toBe('Finish the WebGL shader.')
    expect(r.systemBlock).toContain('[Tofu Relay Handoff]')
  })

  it('folds Factory mode directives cleanly', () => {
    const msg =
      'Ship v0.29\n\n[Factory mode: work autonomously on `.tofu/cards` via `tofu tasks ready`]\n[Verification gate: `pnpm test`]'
    const r = splitSystemPrompt(msg)
    expect(r.metaBadge).toBe('Factory directive')
    expect(r.userBody).toBe('Ship v0.29')
    expect(r.systemBlock).toContain('[Factory mode:')
    expect(r.systemBlock).toContain('[Verification gate:')
  })
})
