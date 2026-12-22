import { describe, expect, it, vi } from 'vitest'
import { MessageQueue } from './queue'

describe('MessageQueue', () => {
  it('enqueues, shifts in FIFO order, removes, and notifies subscribers', () => {
    const q = new MessageQueue()
    const notify = vi.fn()
    const unsub = q.subscribe(notify)

    expect(q.enqueue('a1', '   ')).toBeNull()
    const m1 = q.enqueue('a1', ' First task ')
    const m2 = q.enqueue('a1', 'Second task')
    const m3 = q.enqueue('a1', 'Third task')
    expect(m1?.text).toBe('First task')
    expect(q.list('a1').map((x) => x.text)).toEqual(['First task', 'Second task', 'Third task'])
    expect(notify).toHaveBeenCalledTimes(3)

    const removed = q.remove('a1', m2!.id)
    expect(removed?.text).toBe('Second task')
    expect(q.list('a1').map((x) => x.text)).toEqual(['First task', 'Third task'])

    expect(q.shift('a1')?.text).toBe('First task')
    expect(q.shift('a1')?.text).toBe('Third task')
    expect(q.shift('a1')).toBeUndefined()
    expect(q.list('a1')).toEqual([])

    q.enqueue('a2', 'Keep going')
    q.clear('a2')
    expect(q.list('a2')).toEqual([])
    unsub()
  })
})
