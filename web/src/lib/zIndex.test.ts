import { describe, expect, it } from 'vitest'
import addAgentSrc from './components/AddAgent.svelte?raw'
import automationSrc from './components/Automation.svelte?raw'
import budgetMeterSrc from './components/BudgetMeter.svelte?raw'
import cardDialogSrc from './components/CardDialog.svelte?raw'
import contextMeterSrc from './components/ContextMeter.svelte?raw'
import createSkillDialogSrc from './components/CreateSkillDialog.svelte?raw'
import dialogSrc from './components/Dialog.svelte?raw'
import extDialogSrc from './components/ExtDialog.svelte?raw'
import newSessionSrc from './components/NewSession.svelte?raw'
import projectDialogSrc from './components/ProjectDialog.svelte?raw'
import pwaPromptSrc from './components/PwaPrompt.svelte?raw'
import quickSwitcherSrc from './components/QuickSwitcher.svelte?raw'
import sessionRowSrc from './components/SessionRow.svelte?raw'
import teamAlertsFloatSrc from './components/TeamAlertsFloat.svelte?raw'
import toastSrc from './components/Toast.svelte?raw'
import transferDialogSrc from './components/TransferDialog.svelte?raw'

function parseRootZVars(css: string): Record<string, number> {
  const vars: Record<string, number> = {}
  for (const m of css.matchAll(/(--z-[a-z-]+)\s*:\s*(\d+)\s*;/g)) {
    vars[m[1]] = Number(m[2])
  }
  return vars
}

function resolveZ(expr: string, vars: Record<string, number>): number {
  const s = expr.trim()
  const direct = /^\d+$/.exec(s)
  if (direct) return Number(direct[0])
  const varMatch = /^var\((--z-[a-z-]+)(?:,\s*(\d+))?\)$/.exec(s)
  if (varMatch) return vars[varMatch[1]] ?? Number(varMatch[2])
  const calcMatch = /^calc\(\s*var\((--z-[a-z-]+)(?:,\s*(\d+))?\)\s*([+-])\s*(\d+)\s*\)$/.exec(s)
  if (calcMatch) {
    const base = vars[calcMatch[1]] ?? Number(calcMatch[2])
    const delta = Number(calcMatch[4])
    return calcMatch[3] === '+' ? base + delta : base - delta
  }
  throw new Error(`Unsupported z-index expression: ${expr}`)
}

function zValuesFor(src: string, vars: Record<string, number>): number[] {
  const style = /<style[^>]*>([\s\S]*?)<\/style>/.exec(src)?.[1] ?? ''
  return [...style.matchAll(/z-index\s*:\s*([^;]+);/g)].map((m) => resolveZ(m[1], vars))
}

async function loadAppCss(): Promise<string> {
  const fsSpec = 'node:fs'
  const fs = (await import(/* @vite-ignore */ fsSpec)) as { readFileSync: (p: URL, enc: 'utf8') => string }
  return fs.readFileSync(new URL('../app.css', import.meta.url), 'utf8')
}

describe('overlay z-index hierarchy and modal scrollability', async () => {
  const vars = parseRootZVars(await loadAppCss())

  it('orders the semantic z-index scale strictly from float to toast', () => {
    expect(vars['--z-float']).toBeGreaterThan(0)
    expect(vars['--z-popover']).toBeGreaterThan(vars['--z-float'])
    expect(vars['--z-sheet']).toBeGreaterThan(vars['--z-popover'])
    expect(vars['--z-subsheet']).toBeGreaterThan(vars['--z-sheet'])
    expect(vars['--z-switcher']).toBeGreaterThan(vars['--z-subsheet'])
    expect(vars['--z-dialog']).toBeGreaterThan(vars['--z-switcher'])
    expect(vars['--z-toast']).toBeGreaterThan(vars['--z-dialog'])
  })

  it('renders ProjectDialog above NewSession so "New project..." is never hidden behind it', () => {
    const newSessionMax = Math.max(...zValuesFor(newSessionSrc, vars))
    const projectDialogMin = Math.min(...zValuesFor(projectDialogSrc, vars))
    expect(projectDialogMin).toBeGreaterThan(newSessionMax)
  })

  it('keeps all primary modal sheets above floating panels, PWA banner, and popovers', () => {
    const floatMax = Math.max(
      ...zValuesFor(teamAlertsFloatSrc, vars),
      ...zValuesFor(pwaPromptSrc, vars),
    )
    const popoverMax = Math.max(
      ...zValuesFor(budgetMeterSrc, vars),
      ...zValuesFor(contextMeterSrc, vars),
      ...zValuesFor(sessionRowSrc, vars),
    )
    const sheets: [string, string][] = [
      ['NewSession.svelte', newSessionSrc],
      ['AddAgent.svelte', addAgentSrc],
      ['Automation.svelte', automationSrc],
      ['CardDialog.svelte', cardDialogSrc],
      ['CreateSkillDialog.svelte', createSkillDialogSrc],
      ['ExtDialog.svelte', extDialogSrc],
      ['TransferDialog.svelte', transferDialogSrc],
    ]
    for (const [name, src] of sheets) {
      const minZ = Math.min(...zValuesFor(src, vars))
      expect(minZ, `${name} must sit above floating overlays`).toBeGreaterThan(floatMax)
      expect(minZ, `${name} must sit above popovers`).toBeGreaterThan(popoverMax)
    }
  })

  it('keeps QuickSwitcher, Dialog, and Toast stacked above every modal sheet', () => {
    const subsheetMax = Math.max(...zValuesFor(projectDialogSrc, vars))
    const switcherMin = Math.min(...zValuesFor(quickSwitcherSrc, vars))
    const switcherMax = Math.max(...zValuesFor(quickSwitcherSrc, vars))
    const dialogMin = Math.min(...zValuesFor(dialogSrc, vars))
    const dialogMax = Math.max(...zValuesFor(dialogSrc, vars))
    const toastMin = Math.min(...zValuesFor(toastSrc, vars))

    expect(switcherMin).toBeGreaterThan(subsheetMax)
    expect(dialogMin).toBeGreaterThan(switcherMax)
    expect(toastMin).toBeGreaterThan(dialogMax)
  })

  it('bounds ProjectDialog and AddAgent sheets with max-height and scrollable body on desktop', () => {
    for (const [name, src] of [
      ['ProjectDialog.svelte', projectDialogSrc],
      ['AddAgent.svelte', addAgentSrc],
    ] as const) {
      expect(src, `${name} needs scrollable body`).toContain('class="body scroll"')
      expect(src, `${name} needs desktop max-height`).toMatch(/\.sheet\s*\{[^}]*max-height:\s*\d+vh/s)
    }
  })
})
