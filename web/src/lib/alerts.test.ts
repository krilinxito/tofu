import { describe, expect, it, vi } from 'vitest'
import { subscribeLink, watchActivity } from './alerts'

describe('subscribeLink', () => {
  it('names the server and topic', () => {
    expect(subscribeLink({ url: 'https://ntfy.sh', topic: 'tofu-x' })).toBe('ntfy://ntfy.sh/tofu-x?display=Tofu')
    expect(subscribeLink({ url: 'http://10.0.0.2:8080', topic: 't' })).toBe('ntfy://10.0.0.2:8080/t?display=Tofu&secure=false')
  })
})

describe('watchActivity', () => {
  it('tells at most every 20 seconds, until stopped', () => {
    const target = new EventTarget()
    const tell = vi.fn()
    let t = 0
    const stop = watchActivity(target, tell, () => t)
    const at = (ms: number, type: string) => {
      t = ms
      target.dispatchEvent(new Event(type))
    }
    at(0, 'pointermove')
    at(5_000, 'keydown')
    expect(tell).toHaveBeenCalledTimes(1)
    at(20_000, 'keydown')
    expect(tell).toHaveBeenCalledTimes(2)
    stop()
    at(60_000, 'wheel')
    expect(tell).toHaveBeenCalledTimes(2)
  })
})
