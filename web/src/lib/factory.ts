import type { FactoryConfig } from './types'

/**
 * The first message of a Factory run: the user's goal and how to work through
 * the board alone. The tools come before the CLI: agents that run over ACP
 * can't use `tofu` in their shell (ADR 0047).
 */
export function factoryDirective(base: string, fc?: FactoryConfig): string {
  if (!fc?.enabled) return base
  const lines = [
    base.trim(),
    '',
    '[Factory mode: work autonomously through the tasks on the board until none is ready. Use the `tofu` MCP tools (`task_ready`, `task_claim`, `task_done`, `task_block`, `mem_save`), or `tofu tasks` / `tofu mem` in the shell if you have no such tools; never edit `.tofu/` files by hand. For each task: claim it, do it, commit it, mark it done, then look for the next. Save key decisions. If verification fails 3 times, block the task with the reason rather than looping.]',
  ]
  if (fc.verify_cmd) lines.push(`[Verification gate: \`${fc.verify_cmd}\`]`)
  return lines.filter((x, i) => i > 0 || x).join('\n')
}
