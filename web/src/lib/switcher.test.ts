import { describe, expect, it } from 'vitest'
import { filterSwitchItems, type SwitchItem } from './switcher'

const item = (id: string, kind: SwitchItem['kind'], title: string, subtitle = '', keywords = ''): SwitchItem => ({
  id,
  kind,
  title,
  subtitle,
  keywords,
  icon: 'search',
  run: () => {},
})

describe('quick switcher', () => {
  const all: SwitchItem[] = [
    item('h1', 'history', 'Old auth fix', 'tofu · 2d'),
    item('p1', 'project', 'pixel-engine', 'C:/dev/pixel-engine'),
    item('a1', 'action', 'New session', 'Start Solo or Orchestra', 'create'),
    item('l1', 'live', 'Shader pipeline', 'pixel-engine · live'),
  ]

  it('orders live sessions, actions, projects, then history when query is empty', () => {
    expect(filterSwitchItems(all, '').map((x) => x.id)).toEqual(['l1', 'a1', 'p1', 'h1'])
  })

  it('matches multi-token queries across title, subtitle, and keywords and prefers title prefix matches', () => {
    expect(filterSwitchItems(all, 'pixel').map((x) => x.id)).toEqual(['p1', 'l1'])
    expect(filterSwitchItems(all, 'create session').map((x) => x.id)).toEqual(['a1'])
    expect(filterSwitchItems(all, 'auth tofu').map((x) => x.id)).toEqual(['h1'])
  })
})
