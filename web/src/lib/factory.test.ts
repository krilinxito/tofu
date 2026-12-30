import { expect, test } from 'vitest'
import { factoryDirective } from './factory'

test('a Factory run is told how to work alone', () => {
  expect(factoryDirective('Do it')).toBe('Do it')
  expect(factoryDirective('Do it', { enabled: false })).toBe('Do it')
  const s = factoryDirective(' Do it ', { enabled: true, verify_cmd: 'pnpm test' })
  expect(s.startsWith('Do it\n\n[Factory mode')).toBe(true)
  for (const word of ['task_ready', 'commit it', 'never edit `.tofu/`', '[Verification gate: `pnpm test`]']) expect(s).toContain(word)
})
