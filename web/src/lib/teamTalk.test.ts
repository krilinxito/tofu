import { describe, expect, it } from 'vitest'
import type { Block } from './conversation'
import { checkOf, crashLoops, placeOf, talks, talkState, talkTitle, taskOf, tookText } from './teamTalk'
import type { Handoff, Member } from './types'

const h = (x: Partial<Handoff>): Handoff => ({
  id: 'h1', session: 's', from: 'lead', by: 'orchestrator', to: 'fe', role: 'frontend', kind: 'claude', text: 'Fix the menu\nIt overflows.', state: 'done', at: 100, ...x,
})
const block = (key: string, at?: number): Block => ({ type: 'text', key, item: { id: key, kind: 'text', at } })

describe('taskOf', () => {
  it('finds a task sent alone or after the brief', () => {
    expect(taskOf('Fix the menu\n  It overflows.', false, 0, 'fe', [h({})])?.id).toBe('h1')
    expect(taskOf('You are the frontend.\n\nFix the menu\nIt overflows.', false, 0, 'fe', [h({})])?.id).toBe('h1')
  })
  it('never takes what the user wrote for a task', () => {
    expect(taskOf('Fix the menu', false, 0, 'fe', [h({})])).toBeUndefined()
    expect(taskOf('Fix the menu\nIt overflows. Also the footer', false, 0, 'fe', [h({})])).toBeUndefined()
    expect(taskOf('Fix the menu\nIt overflows.', false, 0, 'other', [h({})])).toBeUndefined()
    expect(taskOf('', false, 0, 'fe', [h({ text: '' })])).toBeUndefined()
  })
  it('knows a shortened one', () => {
    const text = 'word '.repeat(500)
    expect(taskOf(text.slice(0, 900), true, 0, 'fe', [h({ text })])?.id).toBe('h1')
    expect(taskOf(text.slice(0, 900), false, 0, 'fe', [h({ text })])).toBeUndefined()
  })
  it('takes the closest of two equal tasks', () => {
    expect(taskOf('Fix the menu\nIt overflows.', false, 300_000, 'fe', [h({}), h({ id: 'h2', at: 299 })])?.id).toBe('h2')
  })
})

describe('talks', () => {
  const list = [block('a', 50_000), block('x'), block('b', 100_500), block('c', 200_000)]
  it('puts a task under what the lead was doing, and the answer in the worker’s chat', () => {
    expect(talks(list, 'lead', [h({})]).get('b')?.map((t) => t.way)).toEqual(['gave'])
    expect(talks(list, 'fe', [h({ done_at: 201 })]).get('c')?.map((t) => t.way)).toEqual(['answered'])
  })
  it('leaves out what is older than the loaded chat, and answers not given', () => {
    expect(talks(list, 'lead', [h({ at: 10 })]).size).toBe(0)
    expect(talks(list, 'fe', [h({ state: 'working' })]).size).toBe(0)
    expect(talks(list, 'fe', [h({ state: 'canceled', done_at: 201 })]).size).toBe(0)
  })
})

it('says where a role sits', () => {
  const team = [{ role: 'orchestrator' }, { role: 'frontend' }, { role: 'tester', reports_to: 'frontend' }] as Member[]
  expect(placeOf(team, 'orchestrator')).toEqual({ lead: '', reports: ['frontend'] })
  expect(placeOf(team, 'frontend')).toEqual({ lead: 'orchestrator', reports: ['tester'] })
  expect(placeOf(team, 'gone')).toBeUndefined()
})

it('titles a task by its first line', () => {
  expect(talkTitle('\n## **Fix** the `menu`\nmore')).toBe('Fix the menu')
  expect(talkState(h({ files: ['a'] }))).toBe('done · 1 file')
})

describe('what became of a task', () => {
  const h = (o: Partial<Handoff>): Handoff => ({ id: 'h', session: 's', from: 'a', role: 'coder', kind: 'agy', text: 't', state: 'done', at: 100, ...o })
  it('never calls finished work checked', () => {
    expect(checkOf(h({ files: ['a.ts'] }))).toBe('unchecked')
    expect(checkOf(h({}))).toBe('') // nothing to check
    expect(checkOf(h({ state: 'working', files: ['a.ts'] }))).toBe('')
    expect(checkOf(h({ verified: 'failed' }))).toBe('failed')
  })
  it('says how long it took', () => {
    expect([tookText(h({})), tookText(h({ done_at: 130 })), tookText(h({ done_at: 100 + 90 * 60 }))]).toEqual(['', '30s', '1h 30m'])
  })
  it('notices an agent that keeps failing', () => {
    const crash = h({ state: 'ended', reason: 'crash' })
    expect(crashLoops([crash, h({}), crash])).toEqual([])
    expect(crashLoops([crash, crash, h({ role: 'reviewer' })])).toEqual([{ role: 'coder', times: 2 }])
    expect(crashLoops([h({ state: 'ended' }), h({ state: 'ended' })])).toEqual([]) // the user stopped them
  })
})
