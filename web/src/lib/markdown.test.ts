import { describe, expect, it } from 'vitest'
import { markdown } from './markdown'

describe('markdown', () => {
  it('renders what agents write', () => {
    expect(markdown('**a** `b`\n\n- x\n- y')).toBe('<p><strong>a</strong> <code>b</code></p>\n<ul>\n<li>x</li>\n<li>y</li>\n</ul>\n')
    expect(markdown('```go\na < b\n```')).toBe('<pre><code class="language-go">a &lt; b\n</code></pre>\n')
    expect(markdown('|a|\n|-|\n|1|')).toContain('<div class="table"><table>')
  })
  it('keeps HTML as text', () => {
    for (const s of ['<script>alert(1)</script>', '<img src=x onerror=alert(1)>', '`<b>`', '```"><img src=x>\nx\n```']) {
      expect(markdown(s)).not.toMatch(/<(script|img|b)\b/)
    }
  })
  it('only links to the web', () => {
    expect(markdown('[a](https://x.dev/?q=1&r="2)')).toContain('<a href="https://x.dev/?q=1&amp;r=%222" target="_blank" rel="noopener noreferrer">a</a>')
    expect(markdown('see https://x.dev')).toContain('<a href="https://x.dev"')
    for (const s of ['[a](javascript:alert(1))', '[a](JaVaScript:alert(1))', '[a](&#106;avascript:alert(1))', '[a](data:text/html,x)', '[a](file:///C:/x.go)', '[a](src/x.go)', '[a](//evil.dev)']) {
      const h = markdown(s)
      expect(h, s).not.toMatch(/<a\b/)
      expect(h, s).toContain('<span class="ref">a</span>')
    }
    expect(markdown('open notes.md')).toBe('<p>open notes.md</p>\n')
  })
  it('never loads images', () => {
    expect(markdown('![alt](https://x.dev/pixel.png)')).toContain('>alt</a>')
    expect(markdown('![](C:/x.png) ![a](javascript:x)')).not.toMatch(/<(img|a)\b/)
  })
  it('marks the files a project file names, and nothing else', () => {
    expect(markdown('[a](src/x.go) ![b](img/y.png)', true)).toBe('<p><span class="ref" data-href="src/x.go">a</span> <span class="ref" data-src="img/y.png">b</span></p>\n')
    expect(markdown('[a](x"onclick=1)', true)).not.toMatch(/"onclick/)
    expect(markdown('![a](https://x.dev/p.png)', true)).not.toMatch(/data-|<img/)
    expect(markdown('[a](src/x.go)')).not.toContain('data-')
  })
})
