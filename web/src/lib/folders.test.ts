import { describe, expect, it } from 'vitest'
import { startFolder } from './folders'

const p = (id: string, root: string, created_at: number) => ({ id, root, created_at })
const home = 'C:\\Users\\me'

describe('startFolder', () => {
  it('opens next to the newest project inside home', () => {
    expect(startFolder([p('a', 'C:\\Users\\me\\old\\a', 1), p('tofu', 'C:\\Users\\me\\maxi\\TOFU', 5)], home)).toBe('maxi')
    expect(startFolder([p('x', 'C:\\Users\\ME\\code\\web\\x', 1)], home)).toBe('code/web')
  })
  it('falls back to home', () => {
    expect(startFolder([], home)).toBe('')
    expect(startFolder([p('scratch', 'C:\\Users\\me\\AppData\\Local\\tofu\\scratch', 9)], home)).toBe('')
    expect(startFolder([p('d', 'D:\\work\\d', 1)], home)).toBe('')
    expect(startFolder([p('h', 'C:\\Users\\me\\h', 1)], home)).toBe('')
    expect(startFolder([p('m', 'C:\\Users\\meow\\m', 1)], home)).toBe('')
  })
  it('handles unix paths', () => {
    expect(startFolder([p('a', '/home/me/src/a', 1)], '/home/me')).toBe('src')
  })
})
