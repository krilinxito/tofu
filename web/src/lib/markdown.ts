import MarkdownIt, { type Token } from 'markdown-it'

// Agents write markdown. Their text can quote anything (web pages, files), so
// raw HTML stays text, links only open web addresses, and images aren't
// fetched: loading one would tell its server that the user read it.
const md = new MarkdownIt({ html: false, linkify: true, breaks: true, typographer: false })

const web = /^(?:https?:|mailto:)/i
const text = md.utils.escapeHtml
const attr = (t: Token, name: string) => String(t.attrGet(name) ?? '')

md.validateLink = () => true // decided below, so the label is kept
md.linkify.set({ fuzzyLink: false, fuzzyEmail: false }) // "notes.md" is a file

// In a project's own file, `env.local` marks links and images that name other
// files, for MarkdownFile.svelte to open or load from the device.
const local = (env: unknown, name: string, v: string) => ((env as { local?: boolean } | undefined)?.local && v ? ` data-${name}="${text(v)}"` : '')

md.renderer.rules.link_open = (tokens, i, _, env) => {
  const href = attr(tokens[i], 'href')
  return web.test(href) ? `<a href="${text(href)}" target="_blank" rel="noopener noreferrer">` : `<span class="ref"${local(env, 'href', href)}>`
}
md.renderer.rules.link_close = (tokens, i) => {
  let open = i - 1 // links don't nest
  while (open > 0 && tokens[open].type !== 'link_open') open--
  return web.test(attr(tokens[open], 'href')) ? '</a>' : '</span>'
}
md.renderer.rules.image = (tokens, i, _, env) => {
  const src = attr(tokens[i], 'src')
  const label = text(tokens[i].content || src || 'image')
  return web.test(src) ? `<a href="${text(src)}" target="_blank" rel="noopener noreferrer">${label}</a>` : `<span class="ref"${local(env, 'src', src)}>${label}</span>`
}
// Wide tables scroll on their own instead of stretching the page.
md.renderer.rules.table_open = () => '<div class="table"><table>'
md.renderer.rules.table_close = () => '</table></div>'

/** Safe HTML for an agent's markdown, or with `local` a project file's. */
export function markdown(src: string, local = false): string {
  return md.render(src, { local })
}
