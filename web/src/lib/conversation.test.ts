import { describe, expect, it } from 'vitest'
import { append, blocks, changes, diff, emptyFeed, nowDoing, prepend, sameMessage, shots, stepShots, stepTitle, summary, type Step } from './conversation'
import type { Item, TranscriptPage } from './types'

const item = (id: string, kind = 'text', more: Partial<Item> = {}): Item => ({ id, kind, text: id, ...more })
const tool = (id: string, kind: string, title = id): Item => ({ id, kind: 'tool', ref: 'r' + id, tool: { name: kind, kind, title } })
const page = (conversation: string, start: number, end: number, ids: string[], reset = false): TranscriptPage => ({
  conversation, start, end, reset, items: ids.map((i) => item(i)),
})
const ids = (xs: Item[]) => xs.map((i) => i.id).join('')

describe('feed', () => {
  it('grows at both ends', () => {
    let f = append(emptyFeed, page('c', 50, 90, ['c', 'd']))
    f = append(f, page('c', 90, 120, ['e']))
    f = append(f, page('c', 120, 130, []))
    f = prepend(f, page('c', 0, 50, ['a', 'b']))
    expect([ids(f.items), f.start, f.end]).toEqual(['abcde', 0, 130])
    expect(prepend(f, page('c', 0, 50, ['a', 'b']))).toBe(f)
  })
  it('starts over with another conversation', () => {
    const f = append(emptyFeed, page('c', 0, 90, ['a']))
    expect(ids(append(f, page('d', 0, 10, ['x'], true)).items)).toBe('x')
    expect(ids(append(f, page('c', 0, 10, ['y'], true)).items)).toBe('y') // its file was replaced
    expect(ids(prepend(f, page('d', 0, 10, ['x'], true)).items)).toBe('x')
    expect(append(f, page('', 0, 0, []))).toBe(emptyFeed)
    expect(append(emptyFeed, page('', 0, 0, []))).toBe(emptyFeed)
  })
})

describe('blocks', () => {
  it('joins results and groups work', () => {
    const result: Item = { id: '5', kind: 'result', ref: 'r2', text: 'ok' }
    const b = blocks([
      item('1', 'user'), tool('2', 'run'), item('3', 'thinking'), tool('4', 'read'), result,
      item('6'), { id: '7', kind: 'result', ref: 'gone' }, item('8', 'odd'),
      { id: '9', kind: 'tool', tool: { name: 'ExitPlanMode', kind: 'plan', detail: '# Plan' } },
    ])
    expect(b.map((x) => x.type)).toEqual(['user', 'work', 'text', 'plan'])
    const steps = (b[1] as { steps: Step[] }).steps
    expect(steps.map((s) => s.result?.text)).toEqual(['ok', undefined])
    expect(steps[1].before?.[0].id).toBe('3')
  })
  it('keeps thoughts with the calls they belong to', () => {
    const steps = (...xs: Item[]) => (blocks(xs)[0] as { steps: Step[] }).steps
    const [a, b] = [item('a', 'thinking'), item('b', 'thinking')]
    const [call] = steps(a, tool('c', 'run'), b)
    expect([call.item.id, call.before, call.after]).toEqual(['c', [a], [b]])
    expect(steps(a, b).map((s) => s.item)).toEqual([a, b])
  })
  it('sums work up', () => {
    const steps = ['read', 'read', 'run', 'edit', 'write', 'steps'].map((k) => ({ item: tool(k, k) }))
    expect(summary(steps)).toBe('Read 2 files, made 2 edits, ran a command, used a tool')
    expect(summary([{ item: item('x', 'thinking') }])).toBe('Thought')
  })
  it('leaves the list of steps to its own place', () => {
    const b = blocks([item('1'), tool('2', 'steps'), { id: '3', kind: 'result', ref: 'r2', text: 'ok' }, item('4')])
    expect(b.map((x) => x.key)).toEqual(['1', '4'])
  })
  it('finds the images of the work', () => {
    const b = blocks([tool('2', 'read', 'cat.png'), tool('3', 'run'), { id: '5', kind: 'result', ref: 'r2', images: 2 }, { id: '6', kind: 'result', ref: 'r3' }])
    expect(stepShots((b[0] as { steps: Step[] }).steps)).toEqual([
      { item: '5', n: 0, title: 'cat.png' },
      { item: '5', n: 1, title: 'cat.png' },
    ])
    expect(shots(undefined)).toEqual([])
  })
  it('always has a title', () => {
    expect(stepTitle({ item: { id: '1', kind: 'tool', tool: { name: 'AskUserQuestion', kind: 'ask', questions: [{ text: 'Tea?', options: [] }] } } })).toBe('Tea?')
    expect(stepTitle({ item: { id: '1', kind: 'tool', tool: { name: 'X', kind: 'other' } } })).toBe('X')
  })
})

describe('diff', () => {
  const show = (a: string, b: string) => diff(a, b).map((l) => l.op + l.text)
  it('matches lines', () => {
    expect(show('a\nb\nc\nd\n', 'a\nx\nc\ny\nd\n')).toEqual([' a', '-b', '+x', ' c', '+y', ' d'])
    expect(show('', 'new\nfile\n')).toEqual(['+new', '+file'])
    expect(show('gone', '')).toEqual(['-gone'])
    expect(show('same\r\n', 'same\n')).toEqual([' same'])
    expect(show('a\na', 'a')).toEqual([' a', '-a'])
  })
  it('copes with big ones', () => {
    const big = (p: string) => Array.from({ length: 2000 }, (_, i) => p + i).join('\n')
    expect(changes({ name: 'Write', kind: 'write', edits: [{ old: big('a'), new: big('b') }] })).toEqual({ add: 2000, del: 2000 })
  })
})

it('recognises a sent message', () => {
  expect(sameMessage('“sí” — ya…\n\nok', '"sí" - ya...\nok ')).toBe(true)
  expect(sameMessage('yes', 'no')).toBe(false)
})

it('says which step the agent is at', () => {
  const at = (...states: string[]) => nowDoing({ steps: states.map((state, i) => ({ title: 'abc'[i], state })) })
  expect(at('completed', 'in_progress', 'pending')).toEqual({ text: 'b', done: 1, total: 3 })
  expect(at('completed', 'pending').text).toBe('b')
  expect(at('completed', 'completed')).toEqual({ text: 'All done', done: 2, total: 2 })
  expect(nowDoing({})).toEqual({ text: '', done: 0, total: 0 })
})
