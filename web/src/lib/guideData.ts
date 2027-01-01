import type { Mood } from './mood'

export type GuideLang = 'en' | 'es'
export type GuideRoute = 'home' | 'projects' | 'usage' | 'extensions' | 'settings'
export type GuideVisual = 'context-meter' | 'diff-review' | 'rewind' | 'orchestra-tree' | 'modes' | 'worktrees'

export interface GuideCard {
  title: string
  analogy?: string
  body: string
  /** Exact UI click trail showing the user where this lives in Tofu. */
  where?: string[]
  /** Optional direct navigation button straight to that screen in Tofu. */
  action?: { label: string; route: GuideRoute }
  /** Optional inline mini UI preview so beginners recognize the exact control. */
  visual?: GuideVisual
  /** Concrete Do / Don't prompt example when relevant. */
  doExample?: string
  dontExample?: string
  tip?: string
  code?: string
}

export interface ChatRule {
  id: string
  mode: 'button' | 'chat'
  situation: string
  avoid: string
  instead: string
  where: string[]
  action?: { label: string; route: GuideRoute }
  savesTokens?: boolean
}

export interface QuickGoal {
  label: string
  chapterId: string
  mood: Mood
}

export interface GuideChapter {
  id: string
  mood: Mood
  title: string
  subtitle: string
  intro: string
  cards: GuideCard[]
  checklist?: string[]
}

export interface GuideShortcut {
  keys: string
  what: string
}

export interface GuideCopy {
  pageTitle: string
  pageSubtitle: string
  searchPlaceholder: string
  clearSearch: string
  noMatches: string
  tocLabel: string
  goalsLabel: string
  analogyLabel: string
  whereLabel: string
  tipLabel: string
  doLabel: string
  dontLabel: string
  checklistLabel: string
  shortcutsTitle: string
  chatVsTitle: string
  chatVsSubtitle: string
  chatVsIntro: string
  filterAll: string
  filterButton: string
  filterChat: string
  badgeButton: string
  badgeChat: string
  avoidLabel: string
  insteadLabel: string
  quickGoals: QuickGoal[]
  quickActions: { label: string; route: GuideRoute }[]
  chatRules: ChatRule[]
  chapters: GuideChapter[]
  shortcuts: GuideShortcut[]
}

const EN: GuideCopy = {
  pageTitle: 'The Tofu Guide',
  pageSubtitle: 'Where to click, when to chat vs. use a button, and how to squeeze every drop from your subscriptions.',
  searchPlaceholder: 'Search anything (when to chat, rewind, context, worktree, diff, MCP, Roblox…)',
  clearSearch: 'Clear',
  noMatches: 'Nothing in the guide matches that search yet. Try "chat", "rewind", "context", "worktree", "diff", "MCP", or "Roblox".',
  tocLabel: 'Chapters',
  goalsLabel: 'What do you want to do right now?',
  analogyLabel: 'In plain words',
  whereLabel: 'Where to click',
  tipLabel: 'Pro tip',
  doLabel: 'Say this in chat',
  dontLabel: 'Avoid typing this',
  checklistLabel: 'Quick habits',
  shortcutsTitle: 'Keyboard shortcuts',
  chatVsTitle: 'When to talk in chat vs. when NOT to',
  chatVsSubtitle: 'The #1 habit that saves half your tokens and stops agents from getting confused.',
  chatVsIntro:
    'Beginners try to solve everything by typing in the chat box. In Tofu, half of what you need is a 0-token button — faster, exact, and zero quota spent.',
  filterAll: 'All situations',
  filterButton: 'Use a button (0 tokens)',
  filterChat: 'Tell the agent in chat',
  badgeButton: 'Click a button · 0 tokens',
  badgeChat: 'Say it in chat',
  avoidLabel: 'Instead of',
  insteadLabel: 'Do this',
  quickGoals: [
    { label: 'First 5 minutes', chapterId: 'start', mood: 'teacher' },
    { label: 'Chat vs. Buttons', chapterId: 'chat-vs-ui', mood: 'shield' },
    { label: 'Core concepts', chapterId: 'concepts', mood: 'reading' },
    { label: 'Team & Roles', chapterId: 'orchestra', mood: 'conductor' },
    { label: 'Make a Roblox game', chapterId: 'roblox', mood: 'gamer' },
    { label: 'Undo or fix issues', chapterId: 'troubleshoot', mood: 'detective' },
  ],
  quickActions: [
    { label: 'Open Studio (Home)', route: 'home' },
    { label: 'Projects', route: 'projects' },
    { label: 'Usage & Limits', route: 'usage' },
    { label: 'Extensions & MCPs', route: 'extensions' },
    { label: 'Settings', route: 'settings' },
  ],
  chatRules: [
    {
      id: 'undo-mistake',
      mode: 'button',
      situation: 'Undo something an agent just broke',
      avoid: 'Typing "please revert everything back to how it was before"',
      instead: 'Click the rewind icon (↺) on your previous message, preview the exact file diff, and click Restore.',
      where: ['Chat message', '↺ Rewind icon', 'Preview diff', 'Restore'],
      savesTokens: true,
    },
    {
      id: 'fix-line',
      mode: 'button',
      situation: 'Ask for a change on a specific line of code',
      avoid: 'Writing a paragraph describing "the second function near the bottom"',
      instead: 'Open the Diff panel, click + on that exact line (or Shift+click a range), add a short note, and press Send to Agent.',
      where: ['Session top-right', 'Diff', '+ on line', 'Send to Agent'],
      savesTokens: true,
    },
    {
      id: 'tweak-ui',
      mode: 'button',
      situation: 'Adjust colors, spacing, or text on a local web page',
      avoid: 'Spending 6 back-and-forth chat turns saying "make it slightly darker"',
      instead: 'Open Design Canvas, tweak styles visually at 0 tokens, drop numbered pins if needed, and send one clean diff.',
      where: ['Session top-right', 'Canvas', 'Edit styles', 'Apply'],
      savesTokens: true,
    },
    {
      id: 'switch-model',
      mode: 'button',
      situation: 'Switch an agent’s model, effort, or permission mode',
      avoid: 'Asking the agent in chat to "switch to a smarter model"',
      instead: 'Click the model pill in the session strip (or the pencil icon on its cat in the Cat Lounge) to switch live.',
      where: ['Session bar', 'Model pill', 'or Cat Lounge → ✎'],
      savesTokens: true,
    },
    {
      id: 'pause-team',
      mode: 'button',
      situation: 'Pause your team so you can think or talk to one worker',
      avoid: 'Spamming "STOP DON’T DO ANYTHING" across chats',
      instead: 'Click Pause in the Team bar. Delegations freeze cleanly without killing any running agent.',
      where: ['Team bar', 'Pause'],
      savesTokens: true,
    },
    {
      id: 'full-context',
      mode: 'button',
      situation: 'Chat feels slow or hits 60% context',
      avoid: 'Pushing through a 150k-token chat that repeats mistakes',
      instead: 'Click Save & /clear on the Context Rot banner (or inside Notes → Memory) to wipe the desk and keep key facts.',
      where: ['60% banner', 'Save & /clear'],
      savesTokens: true,
    },
    {
      id: 'pin-rules',
      mode: 'button',
      situation: 'Keep a game rule, naming convention, or URL forever',
      avoid: 'Repeating "remember the currency is Stars" every 5 turns',
      instead: 'Pin it once in Notes → Shared Board (or save to Memory) so every cat reads it automatically.',
      where: ['Session top-right', 'Notes', 'Shared board'],
      savesTokens: true,
    },
    {
      id: 'describe-feature',
      mode: 'chat',
      situation: 'Describe a new feature, game mechanic, or user experience',
      avoid: 'Trying to dictate low-level code if you are not a coder',
      instead: 'Describe what the player/user sees, clicks, and expects — and turn on "Plan with me first" for big ideas.',
      where: ['Home composer', 'or Orchestrator chat'],
    },
    {
      id: 'report-bug',
      mode: 'chat',
      situation: 'Report a bug or weird behavior you just saw',
      avoid: 'Just writing "it doesn’t work"',
      instead: 'Paste the exact error or drop a screenshot (Ctrl+V) and say what you clicked vs. what happened.',
      where: ['Chat box', 'Attach / Ctrl+V screenshot'],
    },
    {
      id: 'plain-explain',
      mode: 'chat',
      situation: 'You do not understand what changed or how to test it',
      avoid: 'Guessing blindly or clicking random files',
      instead: 'Ask the Orchestrator directly: "Explain in plain words what changed and give me 3 steps to test it."',
      where: ['Orchestrator chat'],
    },
  ],
  shortcuts: [
    { keys: 'Ctrl + K', what: 'Quick switcher — jump to any session or project' },
    { keys: 'Alt + 1…9', what: 'Switch between agents inside a session' },
    { keys: 'Alt + ] / [', what: 'Jump to the next or previous session waiting for you' },
    { keys: 'Alt + ↑', what: 'Queue a follow-up message while an agent is busy' },
    { keys: 'Ctrl + Shift + P', what: 'Pin or unpin the current session in the sidebar' },
    { keys: 'Ctrl + Shift + E', what: 'Mark the current session done and jump to the next' },
  ],
  chapters: [
    {
      id: 'start',
      mood: 'teacher',
      title: 'Start here: your first 5 minutes',
      subtitle: 'Step-by-step map of where everything lives — zero guesswork.',
      intro:
        'Tofu is your desk and walkie-talkie, NOT another AI subscription. Your existing Claude Code and Antigravity accounts do the work while Tofu organizes them, keeps them from colliding, and protects your 5-hour limits.',
      cards: [
        {
          title: 'Step 1 — Register your project folder & turn on Git',
          analogy: 'Before inviting agents to your workbench, show Tofu which folder holds your game or app.',
          body: 'Add your folder once. If the folder is not a Git repository yet, click Initialize Git right on the project page — that single click unlocks Worktrees, Diff Review, and Time-Machine Checkpoints.',
          where: ['Left sidebar', 'Projects', '+ Add project', 'Initialize Git'],
          action: { label: 'Open Projects', route: 'projects' },
        },
        {
          title: 'Step 2 — Connect your installed agent CLIs (once)',
          body: 'Let Tofu connect observe-only status hooks and the built-in tofu skill so you get live working dots, quota meters, and team tools. Tofu backs up existing settings to *.tofu.bak and never touches your login tokens.',
          where: ['Left sidebar', 'Settings', 'Agents', 'Connect'],
          action: { label: 'Open Settings', route: 'settings' },
        },
        {
          title: 'Step 3 — Start a focused Session from Home',
          analogy: 'One Session = one goal (e.g. "Add coin shop"). Never mix 10 unrelated ideas in one eternal chat.',
          body: 'Pick Co-Pilot (interactive) or Factory (overnight), choose your project, pick Solo or a Squad (or type @ to mix roles), write what you want in plain words, and hit Start.',
          where: ['Left sidebar', 'tofu logo (Home)', 'Composer', 'Start'],
          action: { label: 'Open Studio (Home)', route: 'home' },
          tip: 'Click any cat in the Cat Lounge at any moment to jump straight into its chat.',
        },
      ],
    },
    {
      id: 'concepts',
      mood: 'reading',
      title: 'Core concepts (with visual previews)',
      subtitle: 'What every button, meter, and word in Tofu actually does.',
      intro:
        'You do not need a tech background. Here are the six controls you will see on screen, what they mean in plain words, and where to click them.',
      cards: [
        {
          title: '1. Context Window — the percentage meter in the top bar',
          analogy: 'Think of a physical desk. Every message, file read, and error stacks more paper on the desk. Past 60% full, the agent gets sloppy and burns way more quota re-reading the pile.',
          body: 'Watch the small percentage meter in your session strip. When it crosses 60%, Tofu shows a calm Context Rot banner — click Save & /clear so important facts move into Memory while the desk resets clean.',
          where: ['Session strip (top right)', 'Context % meter', 'Save & /clear'],
          visual: 'context-meter',
        },
        {
          title: '2. Git Worktrees — isolated copies for parallel cats',
          analogy: 'Two chefs on one cutting board bump elbows. Worktrees give each cat its own clean cutting board on branch tofu/<name>.',
          body: 'When a role has "Own worktree" enabled, Tofu creates an isolated copy inside .tofu/worktrees/. Multiple agents build at the same time without overwriting each other, commit cleanly, and wait to be reviewed and merged.',
          where: ['Team bar → Edit', 'Role settings', 'Own git worktree'],
          visual: 'worktrees',
        },
        {
          title: '3. Diff & Inline Review — comment straight on code lines',
          analogy: 'Just like Track Changes in Google Docs: green (+) was added, red (-) was removed.',
          body: 'Open the Diff drawer to inspect main or any worker worktree. Click + on a line (or Shift+click a range) to leave a crisp comment, then click Send to Agent — zero vague chat descriptions.',
          where: ['Session header (top right)', 'Diff', '+ on any line', 'Send to Agent'],
          visual: 'diff-review',
        },
        {
          title: '4. Checkpoints & Rewind — time-machine undo',
          analogy: 'Before every turn you send, Tofu quietly takes a snapshot of your files.',
          body: 'If an agent breaks your layout or scripts, click ↺ next to any earlier message (or … → Checkpoints). Preview the exact diff before restoring, and click Undo if you change your mind. Never touches .env or Git commits.',
          where: ['Any user message → ↺', 'or Header → … → Checkpoints'],
          visual: 'rewind',
        },
        {
          title: '5. Subscriptions, Quotas & Sleep Safe Caps',
          analogy: 'Your 5-hour and weekly quotas are a fuel tank. Tofu puts a real dashboard gauge and an automatic shutoff valve on it.',
          body: 'Open Usage to see real 5h/weekly windows per provider, set default warn/stop limits, and inspect the 0-token Efficiency Audit. In Settings, add Fallback Relay chains (e.g. Opus → Neon → Helium) so hitting a cap never stalls your work.',
          where: ['Left sidebar', 'Usage'],
          action: { label: 'Open Usage & Limits', route: 'usage' },
        },
        {
          title: '6. MCPs & Skills — extra hands and recipe cards',
          analogy: 'An MCP plugs real tools into an agent (Tofu team tools, Roblox Studio bridge, browser). A Skill is a reusable instruction card.',
          body: 'Install MCP servers and copy Skills between Claude Code and Antigravity in one click from Extensions — Tofu always runs each agent’s official CLI and backs up anything replaced.',
          where: ['Left sidebar', 'Extensions'],
          action: { label: 'Open Extensions', route: 'extensions' },
        },
      ],
    },
    {
      id: 'orchestra',
      mood: 'conductor',
      title: 'How agents talk & how to assign roles',
      subtitle: 'Put smart models in charge of decisions and fast models on heavy lifting.',
      intro:
        'In Orchestra mode, cats do not talk over each other. You talk to the Orchestrator; it writes a short Spec, delegates clean tasks to specialists, waits for results, and merges verified worktrees.',
      cards: [
        {
          title: 'The chain of command (how cats coordinate)',
          body: 'You speak only to the Orchestrator. It uses team_ask & team_wait to wake workers, shares fixed rules in Notes / Specs / Memory, and pauses Claude roles at "Approve task?" unless you turn on auto-approve.',
          where: ['Session top', 'Team bar → Cat Lounge', 'Click any cat to inspect'],
          visual: 'orchestra-tree',
        },
        {
          title: 'How to split models so $20 + $20 goes 4× further',
          body: '• Orchestrator / Architect (Claude Sonnet/Opus or Gemini Neon High): talks to you, plans, writes a short Spec, reviews diffs, merges.\n• Parallel Builders (Antigravity Gemini Helium/Neon Medium, Claude Haiku, or OpenCode): each owns separate folders (Owns) inside its own Worktree.\n• Independent Reviewer (different provider, Fresh context ON): reviews the diff with zero bias before merging.',
          where: ['Cat Lounge → hover cat → ✎ pencil', 'or Team bar → Edit'],
          tip: 'Right-click any cat in the Cat Lounge to edit its model, effort, owns paths, or permissions live without restarting the session.',
        },
        {
          title: 'Summon custom roles with @mentions on Home',
          body: 'Type @ in the Home prompt box to summon built-in roles or saved .tofu/roles/ files. Click any @pill that appears below the box to tweak its model, folder ownership, or worktree before clicking Start.',
          where: ['Home composer', 'Type @', 'Click any @role pill'],
          doExample: '@architect write a short spec for the coin shop, have @coder build it in a worktree, and @reviewer check edge cases',
          dontExample: 'Just build the whole coin shop and UI and saving system and shop NPC in one giant message',
        },
      ],
    },
    {
      id: 'modes',
      mood: 'coffee',
      title: 'Co-Pilot (Day) vs. Factory (Night)',
      subtitle: 'Hands-on collaboration while you are at the PC, guarded batch runs while you sleep.',
      intro:
        'You do not have to choose forever: start a session in Co-Pilot, plan everything interactively, then click Co-Pilot in the top header to hand that exact live session over to Factory before stepping away.',
      cards: [
        {
          title: 'Switching smoothly between Day & Night',
          body: 'Use Co-Pilot when exploring ideas, using Split view, tweaking UI in Design Canvas, or reviewing diffs line by line. Flip to Factory when you have clear Board cards (.tofu/cards/) and a check script (.tofu/checks/) — Tofu respects your 5h Sleep Safe caps, silences noisy pings (Quiet Night), and greets you with a Morning Report + Review & Merge.',
          where: ['Home → Co-Pilot | Factory switch', 'or Session header → Co-Pilot / Factory button'],
          visual: 'modes',
        },
        {
          title: 'Zero-token Verification Checks (.tofu/checks/)',
          analogy: 'An automatic homework checker that spends 0 AI tokens when everything passes.',
          body: 'Add a small test/lint/syntax script in .tofu/checks/ (Manage under Projects → Checks or Notes → Checks). Tofu runs it automatically before any worktree merges in the Merge Queue — only waking an agent with the short error tail if something fails.',
          where: ['Session header → Notes → Checks', 'or .tofu/checks/ in your repo'],
        },
      ],
    },
    {
      id: 'roblox',
      mood: 'gamer',
      title: 'Playbook: making a Roblox game (no coding needed)',
      subtitle: 'Exact step-by-step recipe with Claude Code + Antigravity.',
      intro:
        'Want to build a Roblox game without being a programmer? Set up your studio once like this, talk like a player, and let your 3-cat squad handle the Luau scripts safely.',
      cards: [
        {
          title: '1. Organize your game folder & turn on Git (Rojo-friendly)',
          body: 'Keep your scripts in clean subfolders: src/server (coins, saving, checkpoints), src/client (HUD, shop menus, effects), and src/shared (item stats). Register the folder in Projects and click Initialize Git so Checkpoints, Diffs, and Worktrees work. Use Rojo to sync live to Roblox Studio (and add a Roblox Studio MCP in Extensions if you use one).',
          where: ['Sidebar → Projects → + Add project', 'Initialize Git', 'Sidebar → Extensions (optional MCP)'],
          action: { label: 'Open Projects', route: 'projects' },
        },
        {
          title: '2. Your 3-cat Roblox Game Studio squad',
          body: '• Director (Orchestrator — Claude Sonnet/Opus): translates your game ideas into a short Spec, coordinates the other two cats, and tells you in plain language what to test in Studio.\n• Mechanics Scripter (Antigravity Gemini Helium/Neon, owns src/server/, src/shared/, Own worktree): builds Luau game logic.\n• UI & Feel Builder (Antigravity Helium or Claude Haiku, owns src/client/, Own worktree): builds HUD, menus, sounds, and polish.',
          where: ['Home → Who selector → Squad', 'or Team bar → Edit → Save as blueprint'],
          tip: 'Turn on "Plan with me first" on big features so the Director asks simple player-level questions before anyone edits scripts.',
        },
        {
          title: '3. How to ask — talk like a player, not a coder',
          body: 'Always describe what the player sees, presses, and hears — and pin permanent rules (currency names, prices, max jump height) inside Notes → Shared Board so no cat forgets them.',
          where: ['Orchestrator chat', 'Session header → Notes → Shared board'],
          doExample: 'Players collect glowing Stars across platforms. Touching a flag saves their checkpoint. Pressing E near the Shop NPC opens a menu where 50 Stars buys Double Jump. Tell me step by step what to test in Roblox Studio.',
          dontExample: 'Write a ModuleScript with RemoteEvents and ReplicatedStorage and fix everything',
        },
        {
          title: '4. Try wild ideas fearlessly with Checkpoints',
          body: 'Want to test low-gravity physics or overhaul the HUD? Go for it! If it feels bad in Roblox Studio, click ↺ Rewind on your previous message to snap all files back in 1 second — zero tokens, zero stress.',
          where: ['Your message before the experiment', '↺ Rewind', 'Restore'],
        },
      ],
      checklist: [
        'Pin your game rules & currency names once in Notes → Shared Board.',
        'Ask the Director for plain-language test steps after each feature.',
        'Test one mechanic at a time in Roblox Studio, then hit Save & /clear before the next mechanic.',
        'Save your 3-cat squad as a Blueprint (Team menu → Save as blueprint) to reuse in 1 click.',
      ],
    },
    {
      id: 'power',
      mood: 'celebrate',
      title: 'How to squeeze every drop out of Tofu',
      subtitle: 'Daily habits that multiply output while cutting quota burn in half.',
      intro:
        'Master these six habits and two $20 subscriptions will feel like an entire engineering department.',
      cards: [
        {
          title: 'Start big tasks with a 10-line Spec',
          body: 'Ask the Orchestrator to save a short contract in .tofu/specs/ before calling workers. Workers read 10 clear lines instead of burning tokens wandering through 30 files.',
          where: ['Session header → Notes → Specs'],
        },
        {
          title: 'Save & /clear at 60% — never drag a 95% chat',
          body: 'Refreshing the context window resets per-turn token cost back to baseline while keeping every decision searchable in Project Memory.',
          where: ['Context Rot banner → Save & /clear'],
        },
        {
          title: 'Use Fresh context on reviewers & parallel workers',
          body: 'A fresh reviewer cat has never seen the coder’s assumptions — it spots real bugs and missing edge cases in a fraction of the tokens.',
          where: ['Team bar → Edit → Role → Fresh context per task'],
        },
        {
          title: 'Pair your phone PWA over Tailscale',
          body: 'Approve Claude tasks, answer quick agent questions, and inspect Morning Reports or Diffs from your phone — with encrypted Web Push and optional AES-256 App PIN.',
          where: ['Sidebar → Settings → Pair another device', 'Scan QR in Chrome / Safari'],
          action: { label: 'Open Settings', route: 'settings' },
        },
      ],
    },
    {
      id: 'troubleshoot',
      mood: 'detective',
      title: 'Quick fixes & troubleshooting',
      subtitle: '5-second fixes for the most common hiccups.',
      intro: 'Something paused or refused? Here is exactly why and where to click.',
      cards: [
        {
          title: 'A Claude cat says "Approve task?" and waits',
          body: 'Tofu protects your Claude quota by asking before another agent delegates to Claude. Click the alert pill to approve/decline, or toggle Auto-approve Claude in Edit Team.',
          where: ['Team bar → "1 to approve" pill', 'or Team bar → Edit'],
        },
        {
          title: 'Merge says "worktree has uncommitted files"',
          body: 'Tofu blocks dirty merges so half-finished work never breaks main. Review changes in Diff and ask that worker to commit cleanly, then merge again.',
          where: ['Session header → Diff', 'Select worker worktree'],
        },
        {
          title: 'An agent broke files — how do I undo safely?',
          body: 'Never panic or ask the AI to guess what it changed. Click ↺ Rewind on your previous message, check the preview diff, and restore instantly (with 1-click Undo if needed).',
          where: ['Earlier user message → ↺', 'or … → Checkpoints'],
        },
        {
          title: 'Status dots or quota meters are not updating',
          body: 'Run Connect / tofu integrate once so observe-only hooks report live state and usage windows cleanly.',
          where: ['Sidebar → Settings → Agents', 'Connect'],
          action: { label: 'Open Settings', route: 'settings' },
        },
      ],
    },
  ],
}

const ES: GuideCopy = {
  pageTitle: 'La Biblia de Tofu',
  pageSubtitle: 'Dónde hacer click, cuándo hablar por chat (y cuándo NO) y cómo exprimir al máximo tus suscripciones.',
  searchPlaceholder: 'Busca lo que necesites (cuándo chatear, rewind, contexto, worktree, diff, MCP, Roblox…)',
  clearSearch: 'Limpiar',
  noMatches: 'No encontramos nada con esa búsqueda. Prueba con "chat", "rewind", "contexto", "worktree", "diff", "MCP" o "Roblox".',
  tocLabel: 'Capítulos',
  goalsLabel: '¿Qué quieres hacer ahora mismo?',
  analogyLabel: 'En palabras simples',
  whereLabel: 'Dónde hacer click',
  tipLabel: 'Tip pro',
  doLabel: 'Escribe esto en el chat',
  dontLabel: 'Evita escribir esto',
  checklistLabel: 'Hábitos clave',
  shortcutsTitle: 'Atajos de teclado',
  chatVsTitle: 'Cuándo hablarle al agente por chat y cuándo NO',
  chatVsSubtitle: 'El hábito #1 que ahorra la mitad de tus tokens y evita que los agentes se confundan.',
  chatVsIntro:
    'El error más común al empezar es intentar resolver todo escribiendo en el chat. En Tofu, la mitad de las cosas son un botón de 0 tokens: instantáneo, exacto y sin gastar cuota.',
  filterAll: 'Todas las situaciones',
  filterButton: 'Usa un botón (0 tokens)',
  filterChat: 'Díselo por chat',
  badgeButton: 'Usa el botón · 0 tokens',
  badgeChat: 'Díselo por chat',
  avoidLabel: 'En vez de',
  insteadLabel: 'Haz esto',
  quickGoals: [
    { label: 'Primeros 5 minutos', chapterId: 'start', mood: 'teacher' },
    { label: 'Chat vs. Botones', chapterId: 'chat-vs-ui', mood: 'shield' },
    { label: 'Conceptos básicos', chapterId: 'concepts', mood: 'reading' },
    { label: 'Equipo y Roles', chapterId: 'orchestra', mood: 'conductor' },
    { label: 'Hacer juego en Roblox', chapterId: 'roblox', mood: 'gamer' },
    { label: 'Deshacer o arreglar', chapterId: 'troubleshoot', mood: 'detective' },
  ],
  quickActions: [
    { label: 'Ir al Estudio (Home)', route: 'home' },
    { label: 'Proyectos', route: 'projects' },
    { label: 'Uso y Límites', route: 'usage' },
    { label: 'Extensiones y MCPs', route: 'extensions' },
    { label: 'Ajustes', route: 'settings' },
  ],
  chatRules: [
    {
      id: 'undo-mistake',
      mode: 'button',
      situation: 'Deshacer algo que un agente acaba de romper',
      avoid: 'Escribir "por favor vuelve todo atrás como estaba antes"',
      instead: 'Pulsa la flecha de rebobinar (↺) en tu mensaje anterior, revisa el diff exacto y pulsa Restore.',
      where: ['Tu mensaje anterior', 'Icono ↺ Rewind', 'Ver diff', 'Restore'],
      savesTokens: true,
    },
    {
      id: 'fix-line',
      mode: 'button',
      situation: 'Pedir un cambio en una línea específica de código',
      avoid: 'Escribir un párrafo explicando "la segunda función más abajo"',
      instead: 'Abre el panel Diff, pulsa + en esa línea exacta (o Shift+click en un rango), escribe una nota corta y pulsa Send to Agent.',
      where: ['Arriba a la derecha', 'Diff', '+ en la línea', 'Send to Agent'],
      savesTokens: true,
    },
    {
      id: 'tweak-ui',
      mode: 'button',
      situation: 'Ajustar colores, espacios o textos de una web local',
      avoid: 'Gastar 6 turnos de chat diciendo "hazlo un poco más oscuro"',
      instead: 'Abre Design Canvas, mueve estilos visualmente con 0 tokens, deja pines numerados si quieres y manda 1 solo diff exacto.',
      where: ['Arriba a la derecha', 'Canvas', 'Editar estilos', 'Apply'],
      savesTokens: true,
    },
    {
      id: 'switch-model',
      mode: 'button',
      situation: 'Cambiar el modelo, esfuerzo o permisos de un agente',
      avoid: 'Pedirle al agente en el chat "cámbiate a un modelo más inteligente"',
      instead: 'Haz click en la píldora del modelo en la barra de sesión (o en el lápiz ✎ de su gato en el Cat Lounge) para cambiarlo en vivo.',
      where: ['Barra de sesión', 'Píldora del modelo', 'o Cat Lounge → ✎'],
      savesTokens: true,
    },
    {
      id: 'pause-team',
      mode: 'button',
      situation: 'Frenar al equipo un momento para pensar o hablar con un gato',
      avoid: 'Gritar "¡PARA NO HAGAS NADA!" en varios chats',
      instead: 'Pulsa Pause en la barra Team. Las delegaciones se congelan en calma sin matar a ningún agente.',
      where: ['Barra Team', 'Pause'],
      savesTokens: true,
    },
    {
      id: 'full-context',
      mode: 'button',
      situation: 'El chat se siente lento o llega al 60% de contexto',
      avoid: 'Seguir empujando un chat de 150k tokens que repite errores',
      instead: 'Pulsa Save & /clear en el aviso de Context Rot (o en Notes → Memory) para limpiar el escritorio guardando lo clave.',
      where: ['Aviso del 60%', 'Save & /clear'],
      savesTokens: true,
    },
    {
      id: 'pin-rules',
      mode: 'button',
      situation: 'Fijar una regla del juego, nombre o contrato para siempre',
      avoid: 'Repetir "recuerda que la moneda se llama Estrellas" cada 5 mensajes',
      instead: 'Fíjala una vez en Notes → Shared Board (o guárdala en Memoria) para que todos los gatos la lean solos.',
      where: ['Arriba a la derecha', 'Notes', 'Shared board'],
      savesTokens: true,
    },
    {
      id: 'describe-feature',
      mode: 'chat',
      situation: 'Describir una función nueva, mecánica de juego o idea',
      avoid: 'Intentar dictar código técnico si no programas',
      instead: 'Cuenta qué ve el jugador/usuario, qué botón toca y qué espera — y activa "Plan with me first" para cosas grandes.',
      where: ['Compositor de Home', 'o chat del Orquestador'],
    },
    {
      id: 'report-bug',
      mode: 'chat',
      situation: 'Reportar un error o algo raro que acabas de ver',
      avoid: 'Solo escribir "no funciona"',
      instead: 'Pega el error exacto o una captura de pantalla (Ctrl+V) y di qué hiciste vs. qué pasó.',
      where: ['Caja de chat', 'Adjuntar / Ctrl+V captura'],
    },
    {
      id: 'plain-explain',
      mode: 'chat',
      situation: 'No entiendes qué cambió o cómo probarlo',
      avoid: 'Adivinar a ciegas o tocar archivos al azar',
      instead: 'Pídele directo al Orquestador: "Explícame en español simple qué cambió y dame 3 pasos para probarlo."',
      where: ['Chat del Orquestador'],
    },
  ],
  shortcuts: [
    { keys: 'Ctrl + K', what: 'Buscador rápido — salta a cualquier sesión o proyecto' },
    { keys: 'Alt + 1…9', what: 'Cambiar entre agentes dentro de una sesión' },
    { keys: 'Alt + ] / [', what: 'Saltar a la siguiente o anterior sesión que te espera' },
    { keys: 'Alt + ↑', what: 'Encolar un mensaje mientras el agente está ocupado' },
    { keys: 'Ctrl + Shift + P', what: 'Fijar o desfijar la sesión actual en la barra lateral' },
    { keys: 'Ctrl + Shift + E', what: 'Marcar la sesión como lista y pasar a la siguiente' },
  ],
  chapters: [
    {
      id: 'start',
      mood: 'teacher',
      title: 'Empieza aquí: tus primeros 5 minutos',
      subtitle: 'Mapa paso a paso de dónde está cada cosa — sin adivinar.',
      intro:
        'Tofu es tu escritorio y walkie-talkie, NO otra suscripción de IA. Tus cuentas reales de Claude Code y Antigravity hacen el trabajo mientras Tofu los coordina, evita que se pisen y cuida tus límites de 5 horas.',
      cards: [
        {
          title: 'Paso 1 — Agrega tu carpeta y activa Git',
          analogy: 'Antes de invitar agentes a tu mesa, muéstrale a Tofu qué carpeta tiene tu juego o proyecto.',
          body: 'Agrega tu carpeta una sola vez. Si todavía no tiene Git, pulsa Initialize Git ahí mismo — ese único click desbloquea Worktrees, comentarios en Diff y Checkpoints para volver atrás en el tiempo.',
          where: ['Barra izquierda', 'Projects', '+ Add project', 'Initialize Git'],
          action: { label: 'Abrir Projects', route: 'projects' },
        },
        {
          title: 'Paso 2 — Conecta tus CLIs instalados (una sola vez)',
          body: 'Conecta los hooks solo-lectura y el skill oficial tofu para ver estados en vivo, medidores de cuota y herramientas de equipo. Tofu respalda tus configs previos en *.tofu.bak y nunca toca tus tokens de sesión.',
          where: ['Barra izquierda', 'Settings', 'Agents', 'Connect'],
          action: { label: 'Abrir Settings', route: 'settings' },
        },
        {
          title: 'Paso 3 — Abre una Sesión enfocada desde Home',
          analogy: 'Una Sesión = un objetivo concreto (ej. "Crear tienda de monedas"). Nunca mezcles 10 ideas distintas en un chat eterno.',
          body: 'Elige Co-Pilot (interactivo) o Factory (nocturno), selecciona tu proyecto, elige Solo o Squad (o escribe @ para mezclar roles), cuenta tu objetivo en español normal y pulsa Start.',
          where: ['Barra izquierda', 'Logo tofu (Home)', 'Compositor', 'Start'],
          action: { label: 'Ir al Estudio (Home)', route: 'home' },
          tip: 'Haz click en cualquier gato del Cat Lounge en cualquier momento para saltar directo a su chat.',
        },
      ],
    },
    {
      id: 'concepts',
      mood: 'reading',
      title: 'Conceptos básicos (con vista visual)',
      subtitle: 'Qué significa cada botón, medidor y palabra técnica que verás en pantalla.',
      intro:
        'No necesitas haber programado nunca. Aquí tienes los seis controles clave, qué hacen en palabras simples y exactamente dónde encontrarlos.',
      cards: [
        {
          title: '1. Context Window — el porcentaje en la barra superior',
          analogy: 'Piensa en un escritorio físico. Cada mensaje, archivo leído o error apila más papeles. Al pasar ~60%, el agente se vuelve torpe y quema mucha más cuota releyendo toda la pila.',
          body: 'Mira el porcentaje pequeño en la barra de tu sesión. Cuando pasa del 60%, Tofu te muestra un aviso tranquilo: pulsa Save & /clear para guardar lo importante en Memoria y dejar el escritorio limpio.',
          where: ['Barra de sesión (arriba derecha)', 'Medidor % contexto', 'Save & /clear'],
          visual: 'context-meter',
        },
        {
          title: '2. Git Worktrees — copias aisladas para gatos en paralelo',
          analogy: 'Dos cocineros picando en la misma tabla se chocan. Un Worktree le da a cada gato su propia tabla limpia en la rama tofu/<nombre>.',
          body: 'Cuando un rol tiene "Own worktree", Tofu crea una copia aislada dentro de .tofu/worktrees/. Varios agentes programan a la vez sin pisarse, hacen commit limpio y esperan a que revises y hagas merge.',
          where: ['Barra Team → Edit', 'Ajustes del rol', 'Own git worktree'],
          visual: 'worktrees',
        },
        {
          title: '3. Diff y comentarios inline — comenta directo sobre el código',
          analogy: 'Igual que el control de cambios en Google Docs: verde (+) fue agregado, rojo (-) fue borrado.',
          body: 'Abre el panel Diff para ver cambios en main o en cada worktree. Pulsa + en cualquier línea (o Shift+click en un rango) para dejar una nota exacta y pulsa Send to Agent.',
          where: ['Header de sesión (arriba derecha)', 'Diff', '+ en una línea', 'Send to Agent'],
          visual: 'diff-review',
        },
        {
          title: '4. Checkpoints y Rewind — máquina del tiempo Ctrl+Z',
          analogy: 'Antes de cada mensaje que envías, Tofu saca una foto invisible de tus archivos.',
          body: 'Si un agente rompe tu interfaz o scripts, pulsa ↺ junto a cualquier mensaje anterior (o … → Checkpoints). Verás el diff exacto antes de restaurar y tendrás botón Undo por si te arrepientes. Nunca borra .env ni commits de Git.',
          where: ['Cualquier mensaje tuyo → ↺', 'o Header → … → Checkpoints'],
          visual: 'rewind',
        },
        {
          title: '5. Suscripciones, Cuotas y topes Sleep Safe',
          analogy: 'Tus ventanas de 5 horas y semanales son un tanque de gasolina. Tofu te da el tablero real y una válvula de corte automático.',
          body: 'Abre Usage para ver tus cuotas reales de 5h/semana, fijar límites de aviso/parada y revisar el Efficiency Audit (0 tokens). En Settings configura cadenas Fallback Relay (ej. Opus → Neon → Helium) para nunca quedarte frenado.',
          where: ['Barra izquierda', 'Usage'],
          action: { label: 'Abrir Usage y Límites', route: 'usage' },
        },
        {
          title: '6. MCPs y Skills — manos extra y tarjetas de receta',
          analogy: 'Un MCP enchufa herramientas reales al agente (equipo de Tofu, puente con Roblox Studio, navegador). Un Skill es una tarjeta con tus reglas o estilo.',
          body: 'Instala servidores MCP y copia Skills entre Claude Code y Antigravity en 1 click desde Extensions — Tofu siempre usa el CLI oficial y respalda lo que reemplaza.',
          where: ['Barra izquierda', 'Extensions'],
          action: { label: 'Abrir Extensions', route: 'extensions' },
        },
      ],
    },
    {
      id: 'orchestra',
      mood: 'conductor',
      title: 'Cómo se comunican y cómo asignar roles',
      subtitle: 'Modelos inteligentes para decidir; modelos rápidos para picar código.',
      intro:
        'En modo Orquesta los gatos no se interrumpen en un caos. Tú hablas con el Orquestador; él escribe un Spec corto, reparte tareas limpias a especialistas, espera respuestas y hace merge verificado.',
      cards: [
        {
          title: 'Cadena de mando (cómo se coordinan)',
          body: 'Tú hablas solo con el Orquestador. Él usa team_ask y team_wait para despertar workers, comparte reglas en Notes / Specs / Memory y pausa roles de Claude en "Approve task?" salvo que actives auto-aprobación.',
          where: ['Arriba de la sesión', 'Barra Team → Cat Lounge', 'Click en cualquier gato'],
          visual: 'orchestra-tree',
        },
        {
          title: 'Cómo repartir modelos para que $20 + $20 rindan 4×',
          body: '• Orquestador / Arquitecto (Claude Sonnet/Opus o Gemini Neon High): habla contigo, planea, escribe un Spec corto, revisa diffs y hace merge.\n• Constructores en paralelo (Antigravity Gemini Helium/Neon Medium, Claude Haiku u OpenCode): cada uno con carpetas propias (Owns) en su Worktree.\n• Revisor independiente (otro proveedor, contexto Fresh activo): revisa el diff sin sesgos antes del merge.',
          where: ['Cat Lounge → pasa sobre un gato → ✎ lápiz', 'o Barra Team → Edit'],
          tip: 'Click derecho en cualquier gato del Cat Lounge para cambiar su modelo, esfuerzo, carpetas Owns o permisos en vivo sin reiniciar.',
        },
        {
          title: 'Invoca roles al vuelo con @menciones en Home',
          body: 'Escribe @ en el compositor de Home para llamar presets o roles guardados en .tofu/roles/. Haz click en cada chip @rol debajo de la caja para ajustar modelo, carpetas o worktree antes de darle Start.',
          where: ['Compositor de Home', 'Escribe @', 'Click en el chip @rol'],
          doExample: '@architect escribe un spec corto para la tienda de monedas, que @coder lo implemente en worktree y @reviewer revise casos borde',
          dontExample: 'Haz toda la tienda de monedas, la UI, el guardado y el NPC en un solo mensaje gigante',
        },
      ],
    },
    {
      id: 'modes',
      mood: 'coffee',
      title: 'Co-Pilot (Día) vs. Factory (Noche)',
      subtitle: 'Colaboración mano a mano frente a la PC; autonomía con barandillas mientras duermes.',
      intro:
        'No tienes que elegir para siempre: arranca en Co-Pilot, alinea todo hablando con tu agente, y luego pulsa el botón Co-Pilot en el header superior para pasar esa misma sesión viva a Factory antes de irte.',
      cards: [
        {
          title: 'Cambiar con calma entre Día y Noche',
          body: 'Usa Co-Pilot para explorar ideas, mirar dos gatos en Split, editar webs en Design Canvas o comentar líneas en Diff. Cambia a Factory cuando ya tienes tarjetas en el Board (.tofu/cards/) y checks (.tofu/checks/) — Tofu respeta tus topes Sleep Safe de 5h, silencia alertas (Quiet Night) y te espera con el Morning Report + Review & Merge.',
          where: ['Home → switch Co-Pilot | Factory', 'o Header de sesión → botón Co-Pilot / Factory'],
          visual: 'modes',
        },
        {
          title: 'Checks determinísticos de 0 tokens (.tofu/checks/)',
          analogy: 'Un corrector automático de tareas que gasta 0 tokens de IA cuando todo está bien.',
          body: 'Agrega un script corto de sintaxis, linter o tests en .tofu/checks/ (visible en Projects → Checks o Notes → Checks). Tofu lo ejecuta solo antes de mezclar cada worktree — y únicamente despierta al agente con el error corto si falla.',
          where: ['Header de sesión → Notes → Checks', 'o carpeta .tofu/checks/'],
        },
      ],
    },
    {
      id: 'roblox',
      mood: 'gamer',
      title: 'Receta práctica: hacer un juego de Roblox (sin saber programar)',
      subtitle: 'Paso a paso con Claude Code + Antigravity.',
      intro:
        '¿Quieres crear tu juego de Roblox sin saber código? Arma tu estudio una sola vez así, pide cosas como jugador y deja que tus 3 gatos manejen los scripts en Luau sin romper nada.',
      cards: [
        {
          title: '1. Ordena tu carpeta y activa Git (compatible con Rojo)',
          body: 'Separa tus scripts en subcarpetas claras: src/server (monedas, guardado, checkpoints), src/client (HUD, menús, efectos) y src/shared (ítems y configuración). Registra la carpeta en Projects y pulsa Initialize Git para tener Checkpoints, Diffs y Worktrees. Con Rojo sincronizas en vivo con Roblox Studio (y puedes conectar un MCP de Roblox Studio en Extensions).',
          where: ['Sidebar → Projects → + Add project', 'Initialize Git', 'Sidebar → Extensions (MCP opcional)'],
          action: { label: 'Abrir Projects', route: 'projects' },
        },
        {
          title: '2. Tu mini estudio Roblox de 3 gatos',
          body: '• Director del juego (Orquestador — Claude Sonnet/Opus): convierte tus ideas en un Spec corto, coordina a los otros dos gatos y te dice en español simple qué probar en Studio.\n• Scripter de mecánicas (Antigravity Gemini Helium/Neon, owns src/server/, src/shared/, worktree propio): escribe la lógica Luau.\n• Constructor de UI y efectos (Antigravity Helium o Claude Haiku, owns src/client/, worktree propio): crea HUD, menús, sonidos y animaciones.',
          where: ['Home → selector Who → Squad', 'o Barra Team → Edit → Save as blueprint'],
          tip: 'Activa "Plan with me first" en sistemas grandes para que el Director te haga preguntas simples antes de tocar ningún archivo.',
        },
        {
          title: '3. Cómo pedir cosas — habla como jugador, no como programador',
          body: 'Cuenta qué ve el jugador, qué botón aprieta y qué escucha — y fija reglas permanentes (nombre de moneda, precios, altura máxima) en Notes → Shared Board para que ningún gato las cambie.',
          where: ['Chat del Orquestador', 'Header de sesión → Notes → Shared board'],
          doExample: 'Los jugadores juntan Estrellas brillantes por el mapa. Al tocar una bandera se guarda su checkpoint. Al pulsar E cerca del vendedor se abre un menú donde 50 Estrellas compran Doble Salto. Dime paso a paso qué probar en Roblox Studio.',
          dontExample: 'Crea un ModuleScript con RemoteEvents en ReplicatedStorage y arregla todo',
        },
        {
          title: '4. Experimenta sin miedo usando Checkpoints',
          body: '¿Quieres probar gravedad lunar o rehacer todo el menú? Dale con confianza. Si en Roblox Studio se siente raro, pulsa ↺ Rewind en tu mensaje anterior y todos los archivos vuelven exactamente a como estaban en 1 segundo.',
          where: ['Tu mensaje previo al experimento', '↺ Rewind', 'Restore'],
        },
      ],
      checklist: [
        'Fija las reglas y nombres de tu juego una sola vez en Notes → Shared Board.',
        'Pídele al Director pasos simples de prueba en Roblox Studio tras cada cambio.',
        'Prueba una mecánica a la vez y luego haz Save & /clear antes de pasar a la siguiente.',
        'Guarda tu equipo de 3 gatos como Blueprint (Menú Team → Save as blueprint) para reutilizarlo en 1 click.',
      ],
    },
    {
      id: 'power',
      mood: 'celebrate',
      title: 'Cómo sacarle el jugo al máximo',
      subtitle: 'Hábitos diarios para multiplicar resultados gastando la mitad de cuota.',
      intro:
        'Domina estos cuatro hábitos y dos planes de $20 se sentirán como un estudio completo.',
      cards: [
        {
          title: 'Arranca tareas grandes con un Spec de 10 líneas',
          body: 'Pide al Orquestador guardar un contrato breve en .tofu/specs/ antes de mandar workers. Así leen 10 líneas exactas en vez de gastar tokens recorriendo 30 archivos.',
          where: ['Header de sesión → Notes → Specs'],
        },
        {
          title: 'Haz Save & /clear al 60% — nunca estires un chat al 95%',
          body: 'Limpiar el escritorio devuelve el gasto por turno al mínimo mientras todas tus decisiones siguen buscables en Project Memory.',
          where: ['Aviso de Context Rot → Save & /clear'],
        },
        {
          title: 'Activa contexto Fresh en revisores y workers paralelos',
          body: 'Un gato revisor con contexto limpio no carga con las suposiciones del que programó y encuentra bugs reales con una fracción de tokens.',
          where: ['Barra Team → Edit → Rol → Fresh context per task'],
        },
        {
          title: 'Vincula la PWA en tu celular por Tailscale',
          body: 'Aprueba tareas de Claude, contesta preguntas rápidas y revisa Morning Reports o Diffs desde tu celular — con Web Push cifrado y PIN AES-256 opcional.',
          where: ['Sidebar → Settings → Pair another device', 'Escanea QR en Chrome / Safari'],
          action: { label: 'Abrir Settings', route: 'settings' },
        },
      ],
    },
    {
      id: 'troubleshoot',
      mood: 'detective',
      title: 'Soluciones rápidas y dudas comunes',
      subtitle: 'Respuestas de 5 segundos para los tropiezos más típicos.',
      intro: '¿Algo se pausó o mostró un aviso? Aquí tienes exactamente por qué y dónde hacer click.',
      cards: [
        {
          title: 'Un gato de Claude dice "Approve task?" y espera',
          body: 'Tofu cuida tu cuota de Claude pidiendo tu OK antes de que otro agente le delegue trabajo. Pulsa la alerta para aprobar/rechazar o activa Auto-approve Claude en Edit Team.',
          where: ['Barra Team → píldora "1 to approve"', 'o Barra Team → Edit'],
        },
        {
          title: 'Merge dice "worktree has uncommitted files"',
          body: 'Tofu bloquea merges sucios para no dañar main. Revisa los cambios en Diff, pídele al worker que haga commit limpio y vuelve a hacer merge.',
          where: ['Header de sesión → Diff', 'Selecciona el worktree del worker'],
        },
        {
          title: 'Un agente rompió archivos — ¿cómo vuelvo atrás?',
          body: 'No entres en pánico ni le pidas a la IA que adivine qué cambió. Pulsa ↺ Rewind en tu mensaje anterior, mira el diff de vista previa y restaura en 1 click (con Undo disponible).',
          where: ['Mensaje anterior → ↺', 'o … → Checkpoints'],
        },
        {
          title: 'Los puntos de estado o medidores de cuota no se actualizan',
          body: 'Ejecuta Connect / tofu integrate una sola vez para activar los hooks de solo lectura y leer tus ventanas de cuota.',
          where: ['Sidebar → Settings → Agents', 'Connect'],
          action: { label: 'Abrir Settings', route: 'settings' },
        },
      ],
    },
  ],
}

export const GUIDE_COPY: Record<GuideLang, GuideCopy> = { en: EN, es: ES }

export function defaultGuideLang(navLang?: string): GuideLang {
  const raw = (navLang ?? '').toLowerCase()
  return raw.startsWith('es') ? 'es' : 'en'
}

export function filterChatRules(rules: ChatRule[], query: string, mode: 'all' | 'button' | 'chat' = 'all'): ChatRule[] {
  const byMode = mode === 'all' ? rules : rules.filter((r) => r.mode === mode)
  const q = query.trim().toLowerCase()
  if (!q) return byMode
  const terms = q.split(/\s+/).filter(Boolean)
  return byMode.filter((r) => {
    const text = [r.situation, r.avoid, r.instead, ...r.where].join(' ').toLowerCase()
    return terms.every((t) => text.includes(t))
  })
}

export function filterGuideChapters(chapters: GuideChapter[], query: string): GuideChapter[] {
  const q = query.trim().toLowerCase()
  if (!q) return chapters
  const terms = q.split(/\s+/).filter(Boolean)
  const matchesText = (text: string) => {
    const low = text.toLowerCase()
    return terms.every((t) => low.includes(t))
  }
  const out: GuideChapter[] = []
  for (const ch of chapters) {
    const chWhole = [ch.title, ch.subtitle, ch.intro, ...(ch.checklist ?? [])].join(' ')
    if (matchesText(chWhole)) {
      out.push(ch)
      continue
    }
    const matchingCards = ch.cards.filter((c) =>
      matchesText(
        [
          ch.title,
          c.title,
          c.analogy ?? '',
          c.body,
          ...(c.where ?? []),
          c.doExample ?? '',
          c.dontExample ?? '',
          c.tip ?? '',
          c.code ?? '',
        ].join(' '),
      ),
    )
    if (matchingCards.length) {
      out.push({ ...ch, cards: matchingCards })
    }
  }
  return out
}
