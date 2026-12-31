import { afterEach, expect, it, vi } from 'vitest'
import { ApiError, type Daemon, type TranscriptQuery } from './api'
import { Conversation, ConversationSlot } from './reader.svelte'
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

it('keeps the progress up to date', async () => {
  vi.useFakeTimers()
  const steps = (state: string) => ({ steps: [{ title: 'a', state }] })
  const api = fake([
    { ...page('c', 0, 10, ['a']), progress: steps('pending') },
    { ...page('c', 10, 20, ['b']), progress: steps('completed') },
    page('c', 20, 30, ['c']), // an older daemon says nothing
    page('d', 0, 10, ['x'], true),
  ])
  const c = new Conversation(api, 's', 'a', undefined)
  const seen: unknown[] = []
  const transcript = api.transcript
  api.transcript = ((...a: Parameters<typeof transcript>) => (seen.push(c.progress.steps?.[0].state), transcript(...a))) as Daemon['transcript']
  c.start()
  await vi.advanceTimersByTimeAsync(0)
  expect(seen).toEqual([undefined, 'pending', 'completed', 'completed', undefined])
  c.stop()
})

it('fetches an image once, and again if it failed', async () => {
  const image = vi.fn(async () => new Blob(['x'])).mockRejectedValueOnce(new Error('network'))
  const revoke = vi.fn()
  vi.stubGlobal('URL', Object.assign(URL, { createObjectURL: () => 'blob:1', revokeObjectURL: revoke }))
  const c = new Conversation(Object.assign(fake([page('c', 0, 20, ['hi'])]), { image }), 's', 'a', 'sub')
  c.start(false)
  await vi.waitFor(() => expect(c.status).toBe('live'))
  const shot = { item: '20.0', n: 1, title: '' }
  await expect(c.image(shot)).rejects.toThrow()
  expect(await c.image(shot)).toBe('blob:1')
  expect(await c.image(shot)).toBe('blob:1')
  expect(image).toHaveBeenCalledTimes(2)
  expect(image).toHaveBeenLastCalledWith('s', 'a', { sub: 'sub', conversation: 'c', item: '20.0', n: 1 })
  c.dispose()
  await vi.waitFor(() => expect(revoke).toHaveBeenCalledWith('blob:1'))
})

it('keeps the same Conversation instance and prepended feed when agent object updates with same id', async () => {
  const image = vi.fn(async () => new Blob(['img']))
  const revoke = vi.fn()
  vi.stubGlobal('URL', Object.assign(URL, { createObjectURL: () => 'blob:keep', revokeObjectURL: revoke }))
  const api = Object.assign(
    fake([page('c1', 10, 20, ['latest'])]),
    {
      image,
      transcript: vi.fn((_s: string, _a: string, q: TranscriptQuery, signal?: AbortSignal) => {
        if (q.before !== undefined) return Promise.resolve(page('c1', 0, 10, ['older']))
        if (!q.after) return Promise.resolve(page('c1', 10, 20, ['latest']))
        return new Promise<TranscriptPage>((_, no) => signal?.addEventListener('abort', () => no(new Error('aborted'))))
      }),
    },
  ) as unknown as Daemon

  const slot = new ConversationSlot()
  const c1 = slot.get(api, 's1', 'a1', undefined)
  c1.start(true)
  await vi.waitFor(() => expect(c1.status).toBe('live'))
  await c1.older()
  const blobUrl = await c1.image({ item: '20.0', n: 1, title: 'pic' })
  expect(blobUrl).toBe('blob:keep')
  expect(texts(c1)).toBe('older,latest')

  // Simulate repeated SSE session.updated replacements for the same agent id (state/tokens changed)
  const c2 = slot.get(api, 's1', 'a1', undefined)
  const c3 = slot.get(api, 's1', 'a1', undefined)
  expect(c2).toBe(c1)
  expect(c3).toBe(c1)
  expect(texts(c3)).toBe('older,latest')
  expect(revoke).not.toHaveBeenCalled()

  // Switching to another agent id replaces and disposes the old Conversation
  const cOther = slot.get(api, 's1', 'a2', undefined)
  expect(cOther).not.toBe(c1)
  await vi.waitFor(() => expect(revoke).toHaveBeenCalledWith('blob:keep'))
  slot.dispose()
})

it('knows a sent message that got the role before it', async () => {
  const api = fake([page('c', 0, 20, ['hi'])])
  const c = new Conversation(api, 's', 'a', undefined)
  c.start(false)
  await vi.waitFor(() => expect(c.status).toBe('live'))
  await c.send('go on', now)
  Object.assign(api, { transcript: fake([page('c', 20, 30, ['[Role: coder | reports to orchestrator]\nBe careful.\n---\n[Task]\n\ngo on'])]).transcript })
  c.start(false)
  await vi.waitFor(() => expect(c.pending).toEqual([]))
})

it('reads an earlier conversation by its id', async () => {
  const api = fake([page('old', 10, 20, ['a']), page('old', 0, 10, ['z'])])
  const c = new Conversation(api, 's', 'a', undefined, 'old')
  c.start(false)
  await vi.waitFor(() => expect(c.status).toBe('live'))
  await c.older()
  expect(texts(c)).toBe('z,a')
  expect(api.asked.every((q) => q.past === 'old')).toBe(true)
})
