import { describe, expect, it } from 'vitest'
import { inColumn, milestones, progress, taskOf } from './board'
import type { Card, Roadmap } from './types'

const card = (id: string, status: Card['status'], milestone?: string) => ({ id, title: id, status, milestone, body: '', etag: '' }) as Card
const roadmap: Roadmap = {
  text: '',
  etag: '"x"',
  milestones: [
    { title: 'v0.2', items: [{ text: 'a', done: true }, { text: 'b', done: false }] },
    { title: 'v0.3', items: [] },
  ],
}

describe('board', () => {
  it('lists the roadmap milestones first, then the cards’ own', () => {
    expect(milestones([card('1', 'todo', 'later'), card('2', 'todo', 'v0.3'), card('3', 'done')], roadmap)).toEqual(['v0.2', 'v0.3', 'later'])
    expect(milestones([], null)).toEqual([])
  })
  it('fills a column oldest first, by milestone', () => {
    const cs = [card('03', 'todo', 'v0.2'), card('01', 'todo'), card('02', 'doing'), card('00', 'todo', 'v0.2')]
    expect(inColumn(cs, 'todo').map((c) => c.id)).toEqual(['00', '01', '03'])
    expect(inColumn(cs, 'todo', 'v0.2').map((c) => c.id)).toEqual(['00', '03'])
    expect(inColumn(cs, 'review')).toEqual([])
  })
  it('counts a milestone’s checklist', () => {
    expect(progress(roadmap, 'v0.2')).toEqual([1, 2])
    expect(progress(roadmap, 'nope')).toEqual([0, 0])
  })
  it('tells the agent the title, then the notes', () => {
    expect(taskOf({ title: 'Fix login', body: '  steps \n' })).toBe('Fix login\n\nsteps')
    expect(taskOf({ title: 'Fix login', body: ' ' })).toBe('Fix login')
  })
})
