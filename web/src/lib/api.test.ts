import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiError, Daemon, redeem } from './api'

afterEach(() => vi.unstubAllGlobals())

function stubFetch(status: number, body: unknown) {
  const f = vi.fn(async (_url: string, _init?: RequestInit) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } }))
  vi.stubGlobal('fetch', f)
  return f
}

describe('pairing codes', () => {
  it('redeems a code without sending a token', async () => {
    const f = stubFetch(201, { token: 'a'.repeat(64), name: 'pc' })
    expect(await redeem('https://pc.tail0000.ts.net', 'c'.repeat(32), 'Tofu on Pixel')).toEqual({ token: 'a'.repeat(64), name: 'pc' })
    const [url, init] = f.mock.calls[0]
    expect(url).toBe('https://pc.tail0000.ts.net/api/v1/pair/redeem')
    expect(init?.method).toBe('POST')
    expect(JSON.parse(String(init?.body))).toEqual({ code: 'c'.repeat(32), name: 'Tofu on Pixel' })
    expect(new Headers(init?.headers).has('Authorization')).toBe(false)
    expect(String(url)).not.toContain('c'.repeat(32))
  })

  it('reports a refused code', async () => {
    stubFetch(403, { error: { code: 'bad_code', message: 'this pairing code is wrong, used or expired' } })
    await expect(redeem('https://pc', 'c'.repeat(32), 'x')).rejects.toMatchObject({ status: 403, code: 'bad_code' })
  })

  it('tells an old pairing apart', async () => {
    stubFetch(401, { error: { code: 'pair_again', message: 'this device must be paired again' } })
    const err = await new Daemon({ url: 'https://pc', token: 't', name: 'pc' }).sessions().catch((e) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect(err.code).toBe('pair_again')
  })

  it('revokes itself by name', async () => {
    const f = stubFetch(204, null)
    f.mockImplementationOnce(async () => new Response(null, { status: 204 }))
    await new Daemon({ url: 'https://pc', token: 't', name: 'pc' }).revokeDevice('self')
    expect(f.mock.calls[0][0]).toBe('https://pc/api/v1/devices/self')
    expect(f.mock.calls[0][1]?.method).toBe('DELETE')
  })
})
