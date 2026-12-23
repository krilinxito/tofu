import { describe, expect, it } from 'vitest'
import { camelToKebab, formatDesignBrief, hasMeaningfulChange, parseTargetInput, shortSourceLabel, type DesignChangeItem } from './designDiff'

describe('designDiff', () => {
  it('converts camelCase style props to CSS kebab-case', () => {
    expect(camelToKebab('fontSize')).toBe('font-size')
    expect(camelToKebab('borderRadius')).toBe('border-radius')
    expect(camelToKebab('paddingTop')).toBe('padding-top')
    expect(camelToKebab('color')).toBe('color')
  })

  it('parses local dev ports, localhost URLs, and static project HTML paths', () => {
    expect(parseTargetInput('5173')).toEqual({ mode: 'port', port: 5173, path: '/', display: 'localhost:5173' })
    expect(parseTargetInput(':3000/dashboard')).toEqual({
      mode: 'port',
      port: 3000,
      path: '/dashboard',
      display: 'localhost:3000/dashboard',
    })
    expect(parseTargetInput('http://127.0.0.1:4321/pricing?x=1')).toEqual({
      mode: 'port',
      port: 4321,
      path: '/pricing?x=1',
      display: 'localhost:4321/pricing?x=1',
    })
    expect(parseTargetInput('localhost:8080')).toEqual({ mode: 'port', port: 8080, path: '/', display: 'localhost:8080' })
    expect(parseTargetInput('site/index.html')).toEqual({ mode: 'project', entry: 'site/index.html', display: 'site/index.html' })
  })

  it('refuses external URLs, bad ports, and path traversal', () => {
    expect(parseTargetInput('https://evil.example')).toBeNull()
    expect(parseTargetInput('//evil.example')).toBeNull()
    expect(parseTargetInput('0')).toBeNull()
    expect(parseTargetInput('70000')).toBeNull()
    expect(parseTargetInput('../secret.html')).toBeNull()
    expect(parseTargetInput('src/app.css')).toBeNull()
  })

  it('shortens component source paths cleanly', () => {
    expect(
      shortSourceLabel({
        framework: 'Svelte',
        file: 'C:\\Users\\barry\\maxi\\TOFU\\web\\src\\lib\\Hero.svelte',
        line: 42,
        component: 'Hero',
      }),
    ).toBe('web/src/lib/Hero.svelte:42')
    expect(shortSourceLabel({ framework: 'React', file: '', line: null, component: 'NavButton' })).toBe('NavButton')
    expect(shortSourceLabel(null)).toBe('')
  })

  it('formats a compact surgical design brief skipping empty items and unchanged styles', () => {
    const items: DesignChangeItem[] = [
      {
        selector: 'h1.hero-title',
        label: 'h1.hero-title',
        tag: 'h1',
        source: { framework: 'Svelte', file: '/repo/src/lib/Hero.svelte', line: 18, component: 'Hero' },
        styles: {
          fontSize: { from: '44px', to: '52px' },
          color: { from: '#1f1c18', to: '#1f1c18' }, // unchanged -> omitted
          letterSpacing: { from: '0px', to: '-1px' },
        },
        text: { from: 'Old Heading', to: 'New Heading' },
        note: 'Give it a tighter stationery editorial feel',
      },
      {
        selector: 'div.untouched',
        label: 'div.untouched',
        tag: 'div',
        source: null,
        styles: {},
        note: '   ',
      },
      {
        selector: 'button.cta',
        label: 'button.cta',
        tag: 'button',
        source: null,
        styles: { borderRadius: { from: '999px', to: '7px' } },
        note: '',
      },
    ]

    expect(hasMeaningfulChange(items[0])).toBe(true)
    expect(hasMeaningfulChange(items[1])).toBe(false)
    expect(hasMeaningfulChange(items[2])).toBe(true)

    const brief = formatDesignBrief('localhost:5173', items, 'Svelte')
    expect(brief).toContain('Tofu Design Canvas (`localhost:5173` · Svelte)')
    expect(brief).toContain('1. `h1.hero-title` (`src/lib/Hero.svelte:18`)')
    expect(brief).toContain('Text: "Old Heading" → "New Heading"')
    expect(brief).toContain('`font-size: 44px → 52px`, `letter-spacing: 0px → -1px`')
    expect(brief).not.toContain('color:')
    expect(brief).toContain('Note: Give it a tighter stationery editorial feel')
    expect(brief).toContain('2. `button.cta`')
    expect(brief).toContain('`border-radius: 999px → 7px`')
    expect(brief).not.toContain('untouched')
  })
})
