// Optional starter engineering skill (ADR 0033): strictly opt-in via user
// confirmation in Extensions. Never injected silently into agent sessions.

export const ANTI_SLOP_SKILL_SLUG = 'anti-slop'

export const ANTI_SLOP_SKILL_MD = `---
name: anti-slop
description: Opt-in engineering discipline for minimal diffs, spec-first contracts, real verification over prose, and zero AI slop. Trigger with /anti-slop or when reviewing/shipping non-trivial changes.
---

# Anti-Slop Engineering Discipline

Follow **Code over Prose**: ship the smallest correct diff that solves the exact requirement and prove it against real execution.

## 1. Check Context Before Scanning
- Read relevant project specs (\`tofu spec list\` / \`.tofu/specs/\`) and memory (\`tofu mem search "<topic>"\`) before grepping the whole repo.
- Never invent requirements outside the spec or user request. If a contract is ambiguous, ask one sharp question or update the spec first.

## 2. Minimal, Clean Diffs
- Touch only the files required for this task (strictly stay inside your role's \`owns\` paths in team sessions).
- **No speculative abstractions**: do not add wrapper layers, unused config knobs, dead fallback branches, or "just in case" interfaces.
- **No narrative comments**: do not write comments that narrate obvious code or apologize for changes. Comment only non-obvious invariants or external constraints.
- **Zero leftovers**: strip temporary debug logs (\`console.log\`, \`fmt.Println\`, \`dbg!\`), unused imports, and unresolved \`TODO\`/\`FIXME\` markers before finishing.

## 3. Verify Against Reality
- Never claim a fix works without running the real build, typecheck, or tests (or inspecting the rendered UI in Tofu Design Canvas for frontend edits).
- Do not write mock-only tests that merely assert mock return values; test real behavior and edge cases.
- When updating shared architecture decisions, upsert with a stable key (\`tofu mem add --key <topic-slug> ...\`) instead of creating duplicate entries.

## 4. Concise Handoffs
- End turns with: files changed, exact verification commands run + pass/fail outcome, and any concrete blocker. Skip filler recaps.
`

export function encodeUTF8Base64(s: string): string {
  const bytes = new TextEncoder().encode(s)
  let bin = ''
  for (const b of bytes) bin += String.fromCharCode(b)
  return btoa(bin)
}
