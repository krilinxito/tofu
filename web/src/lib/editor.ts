// CodeMirror, loaded only when a text file is opened.
import { defaultKeymap, history, historyKeymap, indentWithTab } from '@codemirror/commands'
import { bracketMatching, HighlightStyle, indentOnInput, LanguageDescription, syntaxHighlighting } from '@codemirror/language'
import { languages } from '@codemirror/language-data'
import { highlightSelectionMatches, search, searchKeymap } from '@codemirror/search'
import { Compartment, EditorState, type Extension } from '@codemirror/state'
import { drawSelection, EditorView, highlightActiveLine, highlightSpecialChars, keymap, lineNumbers } from '@codemirror/view'
import { tags as t } from '@lezer/highlight'

const colors = HighlightStyle.define([
  { tag: [t.comment, t.meta, t.processingInstruction], color: 'var(--muted)' },
  { tag: [t.keyword, t.operatorKeyword, t.modifier, t.tagName], color: 'var(--blue)' },
  { tag: [t.string, t.special(t.string), t.regexp, t.inserted], color: 'var(--green)' },
  { tag: [t.number, t.bool, t.null, t.atom, t.attributeName, t.propertyName], color: 'var(--amber)' },
  { tag: [t.deleted, t.invalid], color: 'var(--red)' },
  { tag: [t.heading, t.strong], fontWeight: '700' },
  { tag: t.emphasis, fontStyle: 'italic' },
  { tag: [t.link, t.url], textDecoration: 'underline', textDecorationColor: 'var(--muted)' },
])

const look = EditorView.theme({
  '&': { height: '100%', backgroundColor: 'transparent', color: 'var(--fg)', fontSize: '12.5px' },
  '&.cm-focused': { outline: 'none' },
  '.cm-scroller': { fontFamily: 'var(--font-mono)', lineHeight: '1.6', scrollbarWidth: 'thin', scrollbarColor: 'var(--line) transparent' },
  '.cm-content': { padding: '10px 0 24px', caretColor: 'var(--fg)' },
  '.cm-line': { padding: '0 14px 0 8px' },
  '.cm-gutters': { backgroundColor: 'var(--bg)', color: 'var(--muted)', border: 'none' },
  '.cm-lineNumbers .cm-gutterElement': { padding: '0 8px 0 14px', opacity: '0.65' },
  '.cm-cursor': { borderLeftColor: 'var(--fg)' },
  '.cm-activeLine': { backgroundColor: 'var(--accent-soft)' },
  '&.cm-focused > .cm-scroller > .cm-selectionLayer .cm-selectionBackground, .cm-selectionBackground': { backgroundColor: '#4a8ad433' },
  '.cm-selectionMatch': { backgroundColor: '#cf8d1c2e' },
  '.cm-searchMatch': { backgroundColor: '#cf8d1c40', outline: 'none' },
  '.cm-searchMatch-selected': { backgroundColor: '#cf8d1c80' },
  '.cm-matchingBracket, &.cm-focused .cm-matchingBracket': { backgroundColor: 'var(--bg-active)', outline: 'none' },
  '.cm-panels': { backgroundColor: 'var(--bg-side)', color: 'var(--fg)' },
  '.cm-panels.cm-panels-bottom': { borderTop: '1px solid var(--line)' },
  '.cm-textfield': { backgroundColor: 'var(--bg-raise)', border: '1px solid var(--line)', borderRadius: '8px', padding: '4px 8px' },
  '.cm-button': { backgroundImage: 'none', backgroundColor: 'var(--bg-active)', border: 'none', borderRadius: '8px', padding: '4px 10px' },
})

const PROSE = /\.(md|markdown|txt|log|rst|adoc)$/i
const ALIAS: Record<string, string> = { svelte: 'html', astro: 'html', jsonc: 'json', jsonl: 'json', mts: 'ts', cts: 'ts' }

/** The state for a file's text; exported for the round-trip test. */
export function stateFor(text: string, eol: string, extensions: Extension = []) {
  // Set even for \n: left to guess, CodeMirror would turn every \r\n into \n.
  return EditorState.create({ doc: text, extensions: [EditorState.lineSeparator.of(eol), extensions] })
}

export interface EditorOptions {
  name: string
  text: string
  eol: string
  editable: boolean
  onchange: () => void
  onsave: () => void
}

export function createEditor(parent: HTMLElement, o: EditorOptions) {
  const language = new Compartment()
  const mode = new Compartment()
  const modeOf = (on: boolean): Extension =>
    on ? [EditorView.editable.of(true), highlightActiveLine()] : [EditorState.readOnly.of(true), EditorView.editable.of(false)]

  const extensions = (editable: boolean): Extension => [
    lineNumbers(),
    highlightSpecialChars(),
    history(),
    drawSelection(),
    indentOnInput(),
    bracketMatching(),
    highlightSelectionMatches(),
    search({ top: false }),
    syntaxHighlighting(colors),
    look,
    PROSE.test(o.name) ? EditorView.lineWrapping : [],
    keymap.of([
      { key: 'Mod-s', preventDefault: true, run: () => (o.onsave(), true) },
      ...searchKeymap,
      ...historyKeymap,
      ...defaultKeymap,
      indentWithTab, // Esc, then Tab, still leaves the editor
    ]),
    EditorView.contentAttributes.of({ 'aria-label': o.name, autocapitalize: 'off', autocorrect: 'off', spellcheck: 'false' }),
    EditorView.updateListener.of((u) => u.docChanged && o.onchange()),
    language.of([]),
    mode.of(modeOf(editable)),
  ]
  const view = new EditorView({ parent, state: stateFor(o.text, o.eol, extensions(o.editable)) })

  const ext = o.name.split('.').pop()?.toLowerCase() ?? ''
  const found = LanguageDescription.matchFilename(languages, ALIAS[ext] ? `x.${ALIAS[ext]}` : o.name)
  let support: Extension = []
  found?.load().then(
    (l) => {
      support = l
      view.dispatch({ effects: language.reconfigure(l) })
    },
    () => {}, // offline: plain text
  )

  return {
    text: () => view.state.sliceDoc(),
    /** Shows another version of the file, keeping the place. */
    replace(text: string, eol: string, editable: boolean) {
      const top = view.scrollDOM.scrollTop
      view.setState(stateFor(text, eol, extensions(editable)))
      view.dispatch({ effects: language.reconfigure(support) })
      view.scrollDOM.scrollTop = top
    },
    setEditable(on: boolean) {
      view.dispatch({ effects: mode.reconfigure(modeOf(on)) })
      if (on) view.focus()
    },
    destroy: () => view.destroy(),
  }
}

export type Editor = ReturnType<typeof createEditor>
