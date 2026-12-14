import { afterEach, expect, it, vi } from 'vitest'
import { ApiError, type Daemon, type TranscriptQuery } from './api'
import { Conversation } from './reader.svelte'
import type { TranscriptPage } from './types'

afterEach(() => vi.useRealTimers())

const page = (conversation: string, start: number, end: number, said: string[], reset = false): TranscriptPage => ({
  conversation, start, end, reset, items: said.map((text, i) => ({ id: `${end}.${i}`, kind: 'user', text })),
})

/** An API that answers with the given pages, then holds like a long poll. */
function fake(answers: (TranscriptPage | Error)[]) {
  const asked: TranscriptQuery[] = []
  const api = {
    asked,
    transcript: (_s: string, _a: string, q: TranscriptQuery, signal?: AbortSignal) => {
      asked.push(q)
      const a = answers.shift()
      if (a instanceof Error) return Promise.reject(a)
      if (a) return Promise.resolve(a)
      return new Promise((_, no) => signal?.addEventListener('abort', () => no(new Error('aborted'))))
    },
    send: vi.fn(async () => {}),
  }
  return api as typeof api & Daemon
}
const texts = (c: Conversation) => c.feed.items.map((i) => i.text).join(',')
const now = async () => {}

it('follows a conversation', async () => {
  vi.useFakeTimers()
  const api = fake([page('c', 10, 20, ['a']), page('c', 20, 30, ['b']), new Error('network'), page('c', 30, 40, ['c'])])
  const c = new Conversation(api, 's', 'a', undefined)
  c.start()
  await vi.advanceTimersByTimeAsync(0)
  expect([texts(c), c.status, c.more]).toEqual(['a,b', 'offline', true])
  await vi.advanceTimersByTimeAsync(600)
  expect([texts(c), c.status]).toEqual(['a,b,c', 'live'])
  expect(api.asked[1]).toMatchObject({ conversation: 'c', after: 20, wait: 25 })
  expect(api.asked[3].wait).toBeUndefined() // catching up doesn't wait
  c.stop()
})

it('shows sent messages until they arrive', async () => {
  const api = fake([page('c', 0, 20, ['hi'])])
  const c = new Conversation(api, 's', 'a', undefined)
  c.start(false)
  await vi.waitFor(() => expect(c.status).toBe('live'))
  await c.send('“hi”', now) // an equal, older message isn't this one
  await c.send('other', now)
  expect(c.pending.map((p) => p.text)).toEqual(['“hi”', 'other'])
  const next = fake([page('c', 20, 30, ['"hi" '])])
  Object.assign(api, { transcript: next.transcript })
  c.start(false)
  await vi.waitFor(() => expect(c.pending.map((p) => p.text)).toEqual(['other']))
  Object.assign(api, { transcript: fake([page('d', 0, 5, [], true)]).transcript })
  c.start(false)
  await vi.waitFor(() => expect(c.pending).toEqual([])) // /clear
})

it('takes back what could not be sent', async () => {
  const api = fake([])
  Object.assign(api, { send: () => Promise.reject(new ApiError(409, 'conflict', 'busy')) })
  const c = new Conversation(api, 's', 'a', undefined)
  await expect(c.send('x', now)).rejects.toThrow('busy')
  expect(c.pending).toEqual([])
})

it('stops on errors that asking again will not fix', async () => {
  const api = fake([new ApiError(404, 'not_found', 'x')])
  const c = new Conversation(api, 's', 'a', 'sub')
  c.start()
  await vi.waitFor(() => expect(c.status).toBe('failed'))
  expect([c.error, api.asked.length]).toEqual(['This conversation is gone', 1])
})
