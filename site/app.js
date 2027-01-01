(() => {
  const REPO = 'krilinxito/tofu'
  const FALLBACK_VERSION = '0.41.0'

  const ES = {
    'nav.protector': 'Cuotas',
    'nav.studio': 'Estudio',
    'nav.cats': 'Gatos',
    'nav.tutorial': 'Tutorial',
    'nav.faq': 'Preguntas',
    'nav.download': 'Descargar',
    'idx.pillars': '01 / PENSADO PARA PLANES REALES',
    'idx.quota': '02 / ESCUDO DE CUOTAS INTERACTIVO',
    'idx.studio': '03 / ESPACIO DE TRABAJO EN VIVO',
    'idx.cats': '04 / EXPRESIONES DE ESTADO EN VIVO',
    'idx.modes': '05 / MODOS DE DÍA Y NOCHE',
    'idx.tutorial': '06 / PUESTA EN MARCHA EN 5 MIN',
    'idx.faq': '07 / RESPUESTAS RÁPIDAS',
    'hero.eyebrow': 'Código abierto · Hecho para cuidar tus suscripciones de $20 y tus tokens',
    'hero.title': 'El orquestador de la gente.',
    'hero.lead':
      'Exprime tus propias suscripciones en vez de quemar facturas de API. Corre <strong>Claude Code</strong>, <strong>Antigravity (agy)</strong>, <strong>OpenCode</strong> y <strong>Codex</strong> en paralelo — con topes de cuota de 5h, checks de 0 tokens, comentarios inline en Diff, checkpoints por turno, guía integrada para principiantes y tu <strong>Tofu Cat Lounge</strong>.',
    'hero.dlWin': 'Descargar para Windows',
    'hero.trySim': 'Probar escudo de cuotas',
    'hero.readGuide': 'Guía rápida (5 min) →',
    'hero.moreCats': '¡Lanzar gatos!',
    'hero.dlNote':
      'Instalador firmado de Windows x64 (incluye daemon, auto-actualizador y Guía EN/ES integrada). En Android e iOS escanea tu QR desde Chrome o Safari para instalar la PWA a pantalla completa — sin APK ni ntfy.',
    'hero.allReleases': 'Notas de versión ↗',
    'lounge.dayHud': 'Árbol de 3 gatos · Haz click en cualquier gato',
    'lounge.nightHud': 'Factory nocturno · Sleep Safe activo',
    'lounge.catLead': 'Dirigiendo equipo…',
    'lounge.catCoder': '→ Programando en worktree…',
    'lounge.catRev': '✓ ¡Diff y checks verdes!',
    'lounge.nightLead': 'Guardia nocturna · ≤65%',
    'lounge.nightCoder': 'Avanzando cards · ≤80%',
    'lounge.nightRev': 'Gate: pnpm test ✓',
    'lounge.captionDay':
      'Cada agente vivo aparece como un gatito Tofu en tu estudio — haz click en cualquier gato en la app para saltar directo a su chat o terminal.',
    'lounge.captionNight':
      'Cambia a Factory para tandas nocturnas: worktrees aislados, verificación local de 0 tokens, silencio nocturno y failover automático.',
    'p1.t': 'CLIs oficiales, cero sobreprecio',
    'p1.d':
      'Tofu nunca lee, copia ni hace proxy de tus credenciales de Claude o Gemini. Usa las suscripciones que ya pagas — 100% código abierto, sin intermediarios.',
    'p2.t': 'Diff inline y Rewind por turno',
    'p2.d':
      'Deja comentarios directo en cualquier línea del diff (rangos con <code>Shift+click</code>) y envíalos a tu agente. Cada turno guarda un checkpoint invisible en Git para volver atrás en 1 click.',
    'p3.t': 'Pensado para planes de $20 + $20',
    'p3.d':
      'Medidores reales de 5h y semana, topes Sleep Safe, Context Rot Guard al 60%, contextos frescos, checks de 0 tokens y cadenas de Relevo para cuidar tus suscripciones.',
    'p4.t': 'Biblia integrada para principiantes',
    'p4.d':
      '¿Recién empiezas con agentes? Tofu incluye una guía EN/ES dentro de la app que explica ventanas de contexto, worktrees, diffs, MCPs y hasta una receta paso a paso para hacer juegos de Roblox.',
    'prot.title': 'Por qué Tofu es el orquestador de la gente',
    'prot.sub': 'Prueba cómo Tofu estira tus suscripciones reales en vez de fundir tu cuota de 5 horas en 20 minutos.',
    'prot.sSolo': 'Chat gigante sin control',
    'prot.sCopilot': 'Squad Co-Pilot en Tofu',
    'prot.sFactory': 'Factory nocturno',
    'prot.sRoblox': 'Estudio Roblox (sin saber código)',
    'prot.capLabel': 'Tope de seguridad Claude (5h)',
    'prot.freshLabel': 'Contextos frescos por worker + checks de 0 tokens en <code>.tofu/checks/</code>',
    'show.title': 'Mira Tofu en acción',
    'show.sub': 'Diseño japonés limpio y cálido sin ruido de tarjetas anidadas — pensado para foco de día y autonomía de noche.',
    'show.tDay': 'Co-Pilot (Día)',
    'show.tCanvas': 'Design Canvas',
    'show.tNight': 'Factory (Noche)',
    'show.tOrch': 'Orquesta y Memoria',
    'show.tDiff': 'Diff Review y Worktrees',
    'show.tMobile': 'Celular PWA',
    'show.cDay':
      'Tofu Cat Lounge en vivo desde Home con un compositor claro en dos ejes: elige Co-Pilot o Factory, y luego Solo, Squad Design + Code o tus Blueprints.',
    'show.cCanvas':
      'Editor visual tipo Figma integrado en sesiones Solo y Squad: previsualiza cualquier dev server local o HTML del proyecto, ajusta estilos y texto en vivo (0 tokens), deja pines numerados y envía diffs exactos en 1 click.',
    'show.cNight':
      'Pasa a Factory para correr lotes de noche: worktrees de git aislados, comando de verificación local (ej. pnpm test), Quiet Night y topes Sleep Safe de 5h.',
    'show.cOrch':
      'Dirige a tu equipo desde el Cat Lounge con click directo al chat, edita roles al vuelo con lápiz o click derecho, o invoca agentes con @menciones.',
    'show.cDiff':
      'Revisa diffs unificados por worktree, deja comentarios inline por línea/rango para tu agente, haz merge directo a main o rebobina a cualquier checkpoint.',
    'show.cMob1': 'PWA auto-instalable + notificaciones push VAPID cifradas en Android e iOS',
    'show.cMob2': 'Revisa diffs y guía a tus agentes desde el celular',
    'cats.title': 'Conoce al elenco de gatos Tofu',
    'cats.sub': 'Haz click en cualquier gato para ver qué te comunica de un vistazo — sin descifrar logs crípticos.',
    'feat.title': 'Dos modos. Un solo espacio tranquilo.',
    'feat.sub': 'Trabaja mano a mano con un squad pequeño de día, o deja tareas verificadas corriendo mientras duermes.',
    'feat.cpTitle': 'Acompañamiento interactivo con squads pequeños',
    'feat.cp1':
      '<strong>Comentarios inline en Diff y Checkpoints:</strong> comenta líneas o rangos exactos y mándalos a tu agente, o pulsa ↺ Rewind en cualquier turno anterior para ver el diff y restaurar archivos (con Undo en 1 click).',
    'feat.cp2':
      '<strong>Design Canvas, Split View y Cola de mensajes:</strong> edita webs locales visualmente (0 tokens), mira dos agentes lado a lado, encola ideas con <code>Alt+↑</code> y reenvía respuestas en 1 click.',
    'feat.cp3':
      '<strong>Memoria Engram v2, Specs y Context Rot Guard:</strong> guarda decisiones por clave (<code>tofu mem --key</code>), contratos cortos en <code>.tofu/specs/</code> y aviso calmado de <strong>Save &amp; /clear</strong> al pasar 60%.',
    'feat.cp4':
      '<strong>Guía integrada + paso en vivo a Factory:</strong> incluye la Biblia de Tofu en español e inglés dentro de la app, y puedes pasar cualquier sesión viva de Co-Pilot a Factory cuando quieras.',
    'feat.faTitle': 'Tandas nocturnas autónomas con barandillas',
    'feat.fa1':
      '<strong>Grafo de Tareas ejecutable (<code>tofu tasks</code>):</strong> cards en <code>.tofu/cards</code> con dependencias <code>depends_on</code>, worktrees paralelos y reclamo atómico.',
    'feat.fa2':
      '<strong>Checks determinísticos (<code>.tofu/checks/</code>) y Cola de Merge:</strong> corre scripts automáticamente en <code>task_done</code> y en cada merge combinado con main — gastando 0 tokens en verde.',
    'feat.fa3':
      '<strong>Sleep Safe y Quiet Night:</strong> topes automáticos de 5h (Claude ≤ 65%, Gemini ≤ 80%) y silencio nocturno sin spam de notificaciones.',
    'feat.fa4':
      '<strong>Agent Relay y cadenas de relevo:</strong> define reglas como <code>Opus → Neon → Helium</code> para que, si un agente llega a su tope de 5h, otro proveedor con cuota libre tome su worktree y contexto.',
    'tut.title': 'Tutorial rápido de 5 minutos',
    'tut.sub': 'De cero a agentes en paralelo en PC y celular — copia, pega y listo.',
    'tut.copy': 'Copiar',
    'tut.copied': '¡Copiado!',
    'tut.s1t': 'Instala requisitos previos y Tofu (Windows)',
    'tut.s1d':
      'Asegúrate de tener <a href="https://git-scm.com/download/win" target="_blank" rel="noopener">Git for Windows</a> y al menos un CLI de agente logueado (Claude Code, Antigravity <code>agy</code>, OpenCode o Codex). Luego instala <strong>psmux</strong> y ejecuta el instalador de Tofu:',
    'tut.s1tip':
      'Luego ejecuta <code class="win-exe-name">Tofu_0.41.0_x64-setup.exe</code> desde el botón de descarga. Abrir Tofu inicia el daemon automáticamente — y pulsa <strong>Guide</strong> en la barra lateral para leer la Biblia completa.',
    'tut.s2t': 'Conecta los hooks solo-lectura y el skill integrado',
    'tut.s2d':
      'Ejecuta <code>tofu integrate</code> una sola vez para que Claude Code y Antigravity reporten su estado en vivo, medidores de cuota y reciban el skill oficial <code>tofu</code>. Tus configs previos se respaldan en <code>*.tofu.bak</code>.',
    'tut.s3t': 'Arranca tu primer Squad en Co-Pilot (o equipo Roblox)',
    'tut.s3d':
      'Agrega una carpeta de proyecto en <strong>Projects → +</strong>. En <strong>Home</strong>, deja activo <strong>Co-Pilot</strong>, elige <strong>Squad · Design + Code</strong> (o escribe <code>@</code> para invocar roles), describe tu idea en palabras simples y pulsa <strong>Enter</strong>.',
    'tut.s3a':
      'Haz click en cualquier gato del <strong>Cat Lounge</strong> para abrir su chat, o pulsa el lápiz para cambiar su modelo o permisos en vivo.',
    'tut.s3b':
      'Abre <strong>Diff</strong> para dejar comentarios por línea a tu agente, o pulsa ↺ en cualquier mensaje para rebobinar archivos sin romper Git.',
    'tut.s4t': 'Deja corriendo una tanda nocturna en modo Factory',
    'tut.s4d':
      'Agrega tareas al Board del proyecto (o por terminal con <code>tofu tasks add</code>). En Home, cambia a <strong>Factory</strong>, escribe tu comando de verificación (ej. <code>pnpm test</code>), revisa los topes de 5h y pulsa Enter.',
    'tut.s4tip':
      'Si Claude alcanza su tope de 5h durante la noche, Tofu sigue avanzando con tus otros proveedores y te espera con el Morning Report y <strong>Review &amp; Merge</strong>.',
    'tut.s5t': 'Contrólalo desde el celular + MCP local opcional',
    'tut.s5d':
      'Expón Tofu en privado dentro de tu red Tailscale, abre <strong>Settings → Pair another device</strong> y escanea el QR con Chrome (Android) o Safari (iOS). Instala la <strong>PWA</strong> a pantalla completa con ícono adaptativo nítido, <strong>Web Push cifrado</strong> y <strong>PIN AES-256</strong> opcional — ¡cero APK y cero <code>ntfy</code>!',
    'tut.s5mcp':
      '<strong>Extra (opcional):</strong> registra el servidor MCP local de Tofu (cero dependencias) para que Claude use memoria, tareas y equipo nativamente:',
    'faq.title': 'Preguntas frecuentes',
    'faq.sub': 'Respuestas directas sobre seguridad, suscripciones, principiantes y plataformas.',
    'faq.q1': '¿Tofu lee o hace proxy de mis credenciales de Claude o Gemini?',
    'faq.a1':
      'Nunca. Tofu tiene una regla estricta ("una ventana, no un harness"): jamás toca <code>~/.claude/.credentials*</code> ni archivos de autenticación de <code>~/.gemini</code>, nunca llama APIs de Anthropic o Google directo y siempre lanza los CLIs oficiales sin modificar en terminales reales.',
    'faq.q2': '¿Es seguro usar Factory Mode con mis planes de $20/mes?',
    'faq.a2':
      'Sí. Factory Mode solo corre cuando tú lo activas explícitamente, aplica topes Sleep Safe de 5 horas (65% Claude / 80% Gemini por defecto), corta los reintentos tras 3 fallos y jamás hace loops automáticos 24/7 al resetear las 5h — reanudar es siempre un click tuyo en el Morning Report.',
    'faq.q5': '¿Puede usarlo alguien que no programa (por ejemplo para juegos de Roblox)?',
    'faq.a5':
      '¡Sí! Abre la sección <strong>Guide</strong> integrada dentro de Tofu (en español e inglés): explica con analogías simples qué son context windows, worktrees, diffs, checkpoints y MCPs, e incluye una receta paso a paso para armar un equipo de juegos en Roblox con Claude Code + Antigravity.',
    'faq.q3': '¿Cómo instalo Tofu en el celular? ¿Necesito un APK o ntfy?',
    'faq.a3':
      '¡Cero APK, cero tiendas y cero ntfy! Tofu en celular es 100% Full PWA: abre tu enlace de vinculación en Chrome (Android) o Safari (iOS) y Tofu te ofrece instalar la app en tu pantalla de inicio, activar Web Push VAPID cifrado directo desde tu PC y proteger tus llaves con un PIN opcional cifrado con AES-256-GCM.',
    'faq.q4': '¿Funciona Tofu en Linux o macOS?',
    'faq.a4':
      'Windows 10/11 (con Git Bash + psmux) es la plataforma principal con instaladores firmados, y el daemon en Go + UI en Svelte también funcionan en Linux y macOS usando <code>tmux</code> compilando desde el repo.',
    'foot.tag': 'El orquestador de la gente. Hecho con papel crema y tinta.',
    'foot.releases': 'Releases',
    'foot.install': 'Guía de instalación',
    'foot.manual': 'Manual',
    'foot.spec': 'Diseño',
  }

  const EN = {}
  document.querySelectorAll('[data-i18n]').forEach((el) => {
    EN[el.dataset.i18n] = el.innerHTML
  })

  let lang = localStorage.getItem('tofu.site.lang') || (/^es\b/i.test(navigator.language || '') ? 'es' : 'en')
  let loungeMode = 'day'
  let activeScenario = 'copilot'
  let activeCast = 'shield'

  const langBtn = document.getElementById('lang-toggle')
  const themeBtn = document.getElementById('theme-toggle')
  const lounge = document.getElementById('hero-lounge')
  const dayBtn = document.getElementById('lounge-day-btn')
  const nightBtn = document.getElementById('lounge-night-btn')
  const hudText = document.getElementById('hud-text')
  const stageCaption = document.getElementById('stage-caption')
  const mainEl = document.getElementById('top')
  const streamLayer = document.getElementById('cat-stream-layer')
  const burstTrigger = document.getElementById('burst-trigger')

  function t(key) {
    return (lang === 'es' ? ES[key] : EN[key]) || EN[key] || ES[key] || ''
  }

  // --- Left-Origin Cat Explosion & Scroll-Dispersing Alternating Margin Trail ---
  // Hero bursts densely from top-left; as you scroll down through alternating Right/Left bands,
  // cats weave into each section's open opposite lane, spreading wider apart & receding gently.
  const HERO_EXPLOSION = [
    // Dense erupting cluster right at the top-left corner (spaced so chips never collide)
    { cat: 'celebrate', fx: 0.04, fy: 0.02, sz: 78, rot: -14, alpha: 0.99, sx: -8, sy: 34 },
    { cat: 'shield', fx: 0.34, fy: 0.01, sz: 74, rot: 11, alpha: 0.98, sx: 4, sy: 44 },
    { cat: 'gamer', fx: 0.68, fy: 0.04, sz: 68, rot: -15, alpha: 0.96, sx: 8, sy: 58, chip: 0 },
    { cat: 'detective', fx: 0.08, fy: 0.16, sz: 72, rot: 9, alpha: 0.96, sx: -6, sy: 74, chip: 1 },
    { cat: 'conductor', fx: 0.42, fy: 0.17, sz: 68, rot: -10, alpha: 0.95, sx: 4, sy: 88 },
    { cat: 'teacher', fx: 0.78, fy: 0.19, sz: 64, rot: 13, alpha: 0.93, sx: 6, sy: 98 },
    { cat: 'coffee', fx: 0.05, fy: 0.31, sz: 66, rot: -11, alpha: 0.92, sx: -8, sy: 112 },
    { cat: 'coding', fx: 0.36, fy: 0.32, sz: 64, rot: 8, alpha: 0.9, sx: 2, sy: 124 },
    { cat: 'happy', fx: 0.72, fy: 0.35, sz: 60, rot: -16, alpha: 0.88, sx: 6, sy: 134 },
    // Fanning downward & beginning to spread apart along the Cat Lounge
    { cat: 'reading', fx: 0.14, fy: 0.47, sz: 62, rot: 10, alpha: 0.88, sx: -4, sy: 146, chip: 2 },
    { cat: 'wink', fx: 0.56, fy: 0.49, sz: 58, rot: -12, alpha: 0.85, sx: 4, sy: 158 },
    { cat: 'surprised', fx: 0.08, fy: 0.63, sz: 56, rot: -14, alpha: 0.83, sx: -6, sy: 168 },
    { cat: 'night', fx: 0.46, fy: 0.66, sz: 56, rot: 12, alpha: 0.8, sx: 4, sy: 174 },
    { cat: 'secret', fx: 0.78, fy: 0.64, sz: 52, rot: -9, alpha: 0.78, sx: 4, sy: 168 },
    // Trailing edge stretching toward the next section
    { cat: 'shield', fx: 0.2, fy: 0.81, sz: 54, rot: 11, alpha: 0.76, sx: -4, sy: 180 },
    { cat: 'gamer', fx: 0.6, fy: 0.86, sz: 50, rot: -12, alpha: 0.72, sx: 4, sy: 186 },
  ]

  // Trail choreography per subsequent band (thinning out, shrinking & drifting further apart down the scroll)
  const BAND_TRAILS = [
    // Band 1: Principles (pushed LEFT -> cats on RIGHT)
    [
      { cat: 'shield', fx: 0.18, fy: 0.18, sz: 64, rot: 10, alpha: 0.9, depth: 0.95, chip: 3 },
      { cat: 'coffee', fx: 0.64, fy: 0.38, sz: 58, rot: -12, alpha: 0.86, depth: 0.75 },
      { cat: 'detective', fx: 0.28, fy: 0.64, sz: 56, rot: 8, alpha: 0.84, depth: 0.85 },
      { cat: 'happy', fx: 0.68, fy: 0.82, sz: 52, rot: -14, alpha: 0.8, depth: 0.65 },
    ],
    // Band 2: Quota Shield (pushed RIGHT -> cats on LEFT)
    [
      { cat: 'shield', fx: 0.24, fy: 0.16, sz: 60, rot: -11, alpha: 0.86, depth: 0.9 },
      { cat: 'night', fx: 0.64, fy: 0.42, sz: 54, rot: 13, alpha: 0.82, depth: 0.7, chip: 0 },
      { cat: 'gamer', fx: 0.22, fy: 0.68, sz: 54, rot: -9, alpha: 0.78, depth: 0.82 },
      { cat: 'wink', fx: 0.58, fy: 0.86, sz: 48, rot: 14, alpha: 0.74, depth: 0.6 },
    ],
    // Band 3: Showcase (pushed LEFT -> cats on RIGHT)
    [
      { cat: 'conductor', fx: 0.3, fy: 0.2, sz: 56, rot: 11, alpha: 0.8, depth: 0.85 },
      { cat: 'coding', fx: 0.62, fy: 0.52, sz: 50, rot: -13, alpha: 0.74, depth: 0.68, chip: 4 },
      { cat: 'detective', fx: 0.26, fy: 0.8, sz: 48, rot: 9, alpha: 0.7, depth: 0.78 },
    ],
    // Band 4: Cat Cast (pushed RIGHT -> cats on LEFT)
    [
      { cat: 'celebrate', fx: 0.28, fy: 0.2, sz: 54, rot: -12, alpha: 0.76, depth: 0.84 },
      { cat: 'teacher', fx: 0.6, fy: 0.54, sz: 48, rot: 10, alpha: 0.7, depth: 0.64 },
      { cat: 'surprised', fx: 0.24, fy: 0.82, sz: 46, rot: -15, alpha: 0.66, depth: 0.74 },
    ],
    // Band 5: Two Modes (pushed LEFT -> cats on RIGHT)
    [
      { cat: 'coffee', fx: 0.34, fy: 0.22, sz: 50, rot: 12, alpha: 0.7, depth: 0.76 },
      { cat: 'night', fx: 0.64, fy: 0.56, sz: 46, rot: -10, alpha: 0.64, depth: 0.6 },
      { cat: 'reading', fx: 0.28, fy: 0.84, sz: 44, rot: 14, alpha: 0.6, depth: 0.72 },
    ],
    // Band 6: 5-Min Setup Tutorial (pushed RIGHT -> cats on LEFT, wide sparse dispersion)
    [
      { cat: 'teacher', fx: 0.32, fy: 0.16, sz: 48, rot: -10, alpha: 0.66, depth: 0.74 },
      { cat: 'coding', fx: 0.58, fy: 0.48, sz: 44, rot: 12, alpha: 0.6, depth: 0.58, chip: 5 },
      { cat: 'celebrate', fx: 0.24, fy: 0.82, sz: 42, rot: -14, alpha: 0.56, depth: 0.68 },
    ],
    // Band 7: FAQ (pushed LEFT -> final distant stragglers on RIGHT fading toward sleepy footer)
    [
      { cat: 'thinking', fx: 0.42, fy: 0.26, sz: 44, rot: 9, alpha: 0.58, depth: 0.62 },
      { cat: 'sleepy', fx: 0.62, fy: 0.74, sz: 42, rot: -8, alpha: 0.5, depth: 0.48 },
    ],
  ]

  const FLY_CATS = ['celebrate', 'shield', 'gamer', 'teacher', 'detective', 'coffee', 'coding', 'conductor', 'happy', 'wink', 'surprised', 'secret']
  const FLY_TAGS = {
    en: ['5h cap safe!', '0 tokens!', 'worktree clean!', 'saved my $20 sub!', 'checkpoint ✓', 'diff reviewed!'],
    es: ['¡cuota 5h segura!', '¡0 tokens!', '¡worktree limpio!', '¡cuidé tu plan $20!', 'checkpoint ✓', '¡diff revisado!'],
  }

  let streamItems = []
  let scrollRaf = 0

  function createStreamNode(spec, x, y, kind, laneSide, bounds) {
    const btn = document.createElement('button')
    btn.type = 'button'
    btn.className = 'stream-cat'
    btn.tabIndex = -1
    btn.setAttribute('aria-hidden', 'true')
    btn.style.setProperty('--sz', `${spec.sz}px`)
    btn.style.setProperty('--bob-dur', `${(3.8 + (spec.fx * 2.2)).toFixed(2)}s`)
    btn.style.setProperty('--bob-delay', `${(-(spec.fy * 3.5)).toFixed(2)}s`)

    const bob = document.createElement('span')
    bob.className = 'stream-cat-bob'

    const img = document.createElement('img')
    img.src = `assets/cats/${spec.cat}.webp`
    img.alt = ''
    img.width = spec.sz
    img.height = spec.sz
    if (kind === 'trail') img.loading = 'lazy'
    bob.appendChild(img)

    let chipEl = null
    if (typeof spec.chip === 'number') {
      chipEl = document.createElement('span')
      chipEl.className = 'stream-chip'
      chipEl.dataset.chipIdx = String(spec.chip)
      const tags = FLY_TAGS[lang] || FLY_TAGS.en
      chipEl.textContent = tags[spec.chip % tags.length]
      bob.appendChild(chipEl)
    }

    btn.appendChild(bob)

    btn.addEventListener('click', () => {
      btn.classList.remove('poked')
      void btn.offsetWidth
      btn.classList.add('poked')
      if (!chipEl) {
        chipEl = document.createElement('span')
        chipEl.className = 'stream-chip'
        bob.appendChild(chipEl)
      }
      const tags = FLY_TAGS[lang] || FLY_TAGS.en
      chipEl.textContent = tags[Math.floor(Math.random() * tags.length)]
    })

    streamLayer.appendChild(btn)
    return {
      el: btn,
      baseX: x,
      baseY: y,
      rot: spec.rot,
      alpha: spec.alpha,
      kind,
      laneSide,
      sx: spec.sx || 0,
      sy: spec.sy || 0,
      depth: spec.depth || 0.7,
      minX: bounds.minX,
      maxX: bounds.maxX,
      minY: bounds.minY,
      maxY: bounds.maxY,
    }
  }

  function buildCatStream() {
    if (!streamLayer || !mainEl) return
    streamLayer.innerHTML = ''
    streamItems = []

    const mainRect = mainEl.getBoundingClientRect()
    const W = mainEl.clientWidth
    lastMainW = W
    lastMainH = mainEl.scrollHeight
    const bands = Array.from(mainEl.querySelectorAll('.band'))
    if (!bands.length) return

    // On mobile/tablet (< 980px), keep a light non-overlapping peeking row along the top-right hero edge
    if (W < 980) {
      const mobileSpecs = [
        { cat: 'celebrate', fx: 0.56, fy: 0.08, sz: 42, rot: -10, alpha: 0.78, sx: 10, sy: 16 },
        { cat: 'shield', fx: 0.72, fy: 0.06, sz: 40, rot: 12, alpha: 0.72, sx: 14, sy: 22 },
        { cat: 'gamer', fx: 0.86, fy: 0.09, sz: 38, rot: -8, alpha: 0.66, sx: 16, sy: 26 },
      ]
      mobileSpecs.forEach((s) => {
        const x = Math.round(W * s.fx)
        const y = Math.round(10 + s.fy * 60)
        const bounds = { minX: 8, maxX: Math.max(8, W - s.sz - 8), minY: 6, maxY: 88 }
        streamItems.push(createStreamNode(s, x, y, 'hero', 'left', bounds))
      })
      updateScrollPositions()
      return
    }

    // Desktop (>= 980px): place cats strictly inside each band's open opposite margin
    bands.forEach((band, bandIdx) => {
      const box = band.querySelector('.band-box')
      if (!box) return
      const bandRect = band.getBoundingClientRect()
      const boxRect = box.getBoundingClientRect()
      const top = bandRect.top - mainRect.top
      const height = bandRect.height
      const side = band.dataset.side === 'left' ? 'left' : 'right'

      // Open margin opposite the content box
      const laneSide = side === 'right' ? 'left' : 'right'
      const laneStart = laneSide === 'left' ? 14 : Math.round(boxRect.right - mainRect.left + 22)
      const laneEnd = laneSide === 'left' ? Math.round(boxRect.left - mainRect.left - 24) : W - 16
      const laneW = Math.max(80, laneEnd - laneStart)

      if (bandIdx === 0) {
        // Dense top-left Hero Cat Explosion starting just below the "Launch cats!" button
        const usableTop = top + 64
        const usableBottom = top + height - 20
        const usableH = Math.max(420, usableBottom - usableTop)
        HERO_EXPLOSION.forEach((spec) => {
          const maxSpan = Math.max(0, laneW - spec.sz - 8)
          const x = Math.round(laneStart + spec.fx * maxSpan)
          const y = Math.round(usableTop + spec.fy * (usableH - spec.sz))
          const bounds = {
            minX: laneStart,
            maxX: Math.max(laneStart, laneEnd - spec.sz),
            minY: usableTop - 8,
            maxY: Math.max(usableTop, usableBottom - spec.sz),
          }
          streamItems.push(createStreamNode(spec, x, y, 'hero', 'left', bounds))
        })
      } else {
        const trailSpecs = BAND_TRAILS[bandIdx - 1]
        if (!trailSpecs) return
        const usableTop = top + 24
        const usableBottom = top + height - 24
        const usableH = Math.max(180, usableBottom - usableTop)
        trailSpecs.forEach((spec) => {
          const maxSpan = Math.max(0, laneW - spec.sz - 8)
          const x = Math.round(laneStart + spec.fx * maxSpan)
          const y = Math.round(usableTop + spec.fy * Math.max(40, usableH - spec.sz))
          const bounds = {
            minX: laneStart,
            maxX: Math.max(laneStart, laneEnd - spec.sz),
            minY: usableTop,
            maxY: Math.max(usableTop, usableBottom - spec.sz),
          }
          streamItems.push(createStreamNode(spec, x, y, 'trail', laneSide, bounds))
        })
      }
    })

    updateScrollPositions()
  }

  function clamp(v, lo, hi) {
    return v < lo ? lo : v > hi ? hi : v
  }

  function updateScrollPositions() {
    scrollRaf = 0
    if (!streamItems.length) return
    const reduced = window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches
    const scrollY = window.scrollY || window.pageYOffset || 0
    const vh = window.innerHeight || 820
    const heroProgress = reduced ? 0 : Math.min(1.4, Math.max(0, scrollY / 560))

    for (let i = 0; i < streamItems.length; i++) {
      const it = streamItems[i]
      if (it.kind === 'hero') {
        // Hero corner explosion stretches & disperses within its open left lane as you scroll away!
        const x = clamp(it.baseX + it.sx * heroProgress, it.minX, it.maxX)
        const y = clamp(it.baseY + it.sy * heroProgress, it.minY, it.maxY)
        const scale = 1 - heroProgress * 0.14
        const rot = it.rot + heroProgress * (it.rot > 0 ? 10 : -10)
        const alpha = Math.max(0.32, it.alpha - heroProgress * 0.2)
        it.el.style.transform = `translate3d(${x.toFixed(1)}px, ${y.toFixed(1)}px, 0) scale(${scale.toFixed(3)}) rotate(${rot.toFixed(1)}deg)`
        it.el.style.opacity = alpha.toFixed(2)
      } else {
        // Down-page trail cats drift & separate smoothly within their open lane with zero cross-band text overlap
        const rel = reduced ? 0 : Math.max(-1.4, Math.min(1.4, (it.baseY - (scrollY + vh * 0.48)) / vh))
        const outward = it.laneSide === 'left' ? -1 : 1
        const x = clamp(it.baseX + outward * Math.abs(rel) * (14 + it.depth * 12), it.minX, it.maxX)
        const y = clamp(it.baseY + rel * it.depth * 54, it.minY, it.maxY)
        const scale = Math.max(0.76, 1 - Math.abs(rel) * 0.12)
        const rot = it.rot + rel * 10 * outward
        const alpha = Math.max(0.28, it.alpha - Math.abs(rel) * 0.12)
        it.el.style.transform = `translate3d(${x.toFixed(1)}px, ${y.toFixed(1)}px, 0) scale(${scale.toFixed(3)}) rotate(${rot.toFixed(1)}deg)`
        it.el.style.opacity = alpha.toFixed(2)
      }
    }
  }

  function scheduleScrollUpdate() {
    if (!scrollRaf) scrollRaf = requestAnimationFrame(updateScrollPositions)
  }

  window.addEventListener('scroll', scheduleScrollUpdate, { passive: true })

  let resizeTimer = 0
  let lastMainH = 0
  let lastMainW = 0
  function scheduleRebuild() {
    clearTimeout(resizeTimer)
    resizeTimer = setTimeout(() => {
      if (!mainEl) return
      const w = mainEl.clientWidth
      const h = mainEl.scrollHeight
      if (w === lastMainW && h === lastMainH && streamItems.length) return
      lastMainW = w
      lastMainH = h
      buildCatStream()
    }, 80)
  }

  window.addEventListener('resize', scheduleRebuild)
  if (typeof ResizeObserver !== 'undefined' && mainEl) {
    const ro = new ResizeObserver(scheduleRebuild)
    ro.observe(mainEl)
  }

  function launchExtraBurst() {
    if (!streamLayer) return
    const reduced = window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches
    if (reduced) return
    const tags = FLY_TAGS[lang] || FLY_TAGS.en
    const count = 14
    for (let i = 0; i < count; i++) {
      const cat = FLY_CATS[(i + Math.floor(Math.random() * FLY_CATS.length)) % FLY_CATS.length]
      // Fan diagonally down-right from the top-left corner across the page!
      const angle = 0.08 + (i / (count - 1)) * (Math.PI * 0.42) + (Math.random() - 0.5) * 0.07
      const dist = 240 + Math.random() * 420
      const dx = Math.round(Math.cos(angle) * dist)
      const dy = Math.round(Math.sin(angle) * dist)
      const rot = Math.round((Math.random() - 0.5) * 44)
      const sz = 50 + Math.round(Math.random() * 24)
      const delay = (i * 0.035).toFixed(2)

      const node = document.createElement('div')
      node.className = 'burst-fly-cat'
      node.style.setProperty('--dx', `${dx}px`)
      node.style.setProperty('--dy', `${dy}px`)
      node.style.setProperty('--rot', `${rot}deg`)
      node.style.setProperty('--sz', `${sz}px`)
      node.style.setProperty('--delay', `${delay}s`)

      if (i % 3 === 0) {
        const chip = document.createElement('span')
        chip.className = 'stream-chip'
        chip.textContent = tags[(i + Math.floor(Math.random() * tags.length)) % tags.length]
        node.appendChild(chip)
      }
      const img = document.createElement('img')
      img.src = `assets/cats/${cat}.webp`
      img.alt = ''
      img.width = sz
      img.height = sz
      node.appendChild(img)
      streamLayer.appendChild(node)
      setTimeout(() => node.remove(), 2500)
    }
  }

  burstTrigger?.addEventListener('click', launchExtraBurst)

  // --- Interactive Quota Shield Playground ---
  const SCENARIOS = {
    solo: {
      cats: [
        { img: 'grumpy', role: { en: 'One giant chat', es: 'Un solo chat eterno' }, sub: { en: 'Opus on everything', es: 'Opus para todo' } },
      ],
      claudeBase: 92,
      otherBase: 0,
      verdict: {
        en: '<strong>Without guardrails:</strong> one 150k-token thread re-sends your whole history every turn and burns through a 5-hour Claude window before lunch — with zero automatic rewind or worktree safety.',
        es: '<strong>Sin barandillas:</strong> un hilo de 150k tokens reenvía todo el historial en cada mensaje y funde tu ventana de 5 horas antes de almuerzo — sin checkpoints ni aislamiento.',
      },
      guards: {
        en: [
          { label: '5h Sleep Safe cap', on: false },
          { label: 'Fresh worker contexts', on: false },
          { label: '0-token .tofu/checks/', on: false },
          { label: 'Isolated Git worktrees', on: false },
        ],
        es: [
          { label: 'Tope Sleep Safe 5h', on: false },
          { label: 'Contextos frescos', on: false },
          { label: 'Checks de 0 tokens', on: false },
          { label: 'Worktrees aislados', on: false },
        ],
      },
    },
    copilot: {
      cats: [
        { img: 'conductor', role: { en: 'Orchestrator', es: 'Orquestador' }, sub: { en: 'Claude Sonnet · plans', es: 'Claude Sonnet · planea' } },
        { img: 'coding', role: { en: 'Coder', es: 'Coder' }, sub: { en: 'Gemini Helium · worktree', es: 'Gemini Helium · worktree' } },
        { img: 'detective', role: { en: 'Reviewer', es: 'Revisor' }, sub: { en: 'OpenCode · fresh diff', es: 'OpenCode · diff limpio' } },
      ],
      claudeBase: 34,
      otherBase: 42,
      verdict: {
        en: '<strong>Co-Pilot sweet spot:</strong> Claude plans, reviews diffs, and approves merges while Gemini Helium &amp; OpenCode do heavy edits in isolated worktrees. Context Rot Guard nudges <strong>Save &amp; /clear</strong> at 60%.',
        es: '<strong>Punto dulce Co-Pilot:</strong> Claude planea, revisa diffs y hace merge mientras Gemini Helium y OpenCode pican código en worktrees aislados. Context Rot Guard te avisa al 60% para hacer <strong>Save &amp; /clear</strong>.',
      },
      guards: {
        en: [
          { label: '5h Sleep Safe cap', on: true },
          { label: 'Context Rot Guard @ 60%', on: true },
          { label: 'Inline Diff + Rewind', on: true },
          { label: 'Approval gate on Claude', on: true },
        ],
        es: [
          { label: 'Tope Sleep Safe 5h', on: true },
          { label: 'Context Rot Guard @ 60%', on: true },
          { label: 'Diff inline + Rewind', on: true },
          { label: 'Aprobación para Claude', on: true },
        ],
      },
    },
    factory: {
      cats: [
        { img: 'night', role: { en: 'Night Director', es: 'Director Nocturno' }, sub: { en: 'Gemini Neon · board', es: 'Gemini Neon · tablero' } },
        { img: 'shield', role: { en: 'Backend Worker', es: 'Worker Backend' }, sub: { en: 'Claude Haiku · capped', es: 'Claude Haiku · con tope' } },
        { img: 'coffee', role: { en: 'Morning Report', es: 'Morning Report' }, sub: { en: 'Ready to Review & Merge', es: 'Listo para Review & Merge' } },
      ],
      claudeBase: 48,
      otherBase: 61,
      verdict: {
        en: '<strong>Safe overnight Factory:</strong> workers claim board cards in parallel worktrees, every merge runs 0-token <code>.tofu/checks/</code> first, and if Claude hits your cap Tofu pauses it cleanly while Gemini keeps shipping.',
        es: '<strong>Factory nocturno seguro:</strong> los workers reclaman tarjetas en worktrees paralelos, cada merge corre <code>.tofu/checks/</code> con 0 tokens y, si Claude llega a tu tope, Tofu lo pausa limpio mientras Gemini sigue avanzando.',
      },
      guards: {
        en: [
          { label: 'Sleep Safe 5h cap', on: true },
          { label: '0-token Merge Queue', on: true },
          { label: 'Fallback Relay chain', on: true },
          { label: 'Quiet Night push filter', on: true },
        ],
        es: [
          { label: 'Tope Sleep Safe 5h', on: true },
          { label: 'Cola de merge 0 tokens', on: true },
          { label: 'Cadena de Relevo', on: true },
          { label: 'Silencio nocturno', on: true },
        ],
      },
    },
    roblox: {
      cats: [
        { img: 'teacher', role: { en: 'Game Director', es: 'Director del Juego' }, sub: { en: 'Claude · plain language', es: 'Claude · español simple' } },
        { img: 'gamer', role: { en: 'Luau Scripter', es: 'Scripter Luau' }, sub: { en: 'Antigravity · src/server', es: 'Antigravity · src/server' } },
        { img: 'celebrate', role: { en: 'UI & Polish', es: 'UI y Efectos' }, sub: { en: 'Antigravity · src/client', es: 'Antigravity · src/client' } },
      ],
      claudeBase: 28,
      otherBase: 46,
      verdict: {
        en: '<strong>Beginner-friendly Game Studio:</strong> describe features like a player ("50 Stars buys Double Jump"), pin rules in Shared Notes, test in Roblox Studio, and hit ↺ Rewind anytime an experiment feels off.',
        es: '<strong>Estudio de juegos para principiantes:</strong> pide funciones como jugador ("50 Estrellas compran Doble Salto"), fija reglas en Notes, prueba en Roblox Studio y usa ↺ Rewind si un experimento no te convence.',
      },
      guards: {
        en: [
          { label: 'Built-in EN/ES Bible', on: true },
          { label: 'Per-turn Checkpoints', on: true },
          { label: 'Owns paths (no collisions)', on: true },
          { label: '5h Claude cap active', on: true },
        ],
        es: [
          { label: 'Biblia EN/ES integrada', on: true },
          { label: 'Checkpoints por turno', on: true },
          { label: 'Carpetas separadas', on: true },
          { label: 'Tope Claude 5h activo', on: true },
        ],
      },
    },
  }

  const capInput = document.getElementById('prot-cap')
  const capVal = document.getElementById('prot-cap-val')
  const freshInput = document.getElementById('prot-fresh')

  function renderProtector() {
    const sc = SCENARIOS[activeScenario] || SCENARIOS.copilot
    const cap = Number(capInput?.value || 65)
    const fresh = freshInput ? freshInput.checked : true
    if (capVal) capVal.textContent = `${cap}%`

    const isSolo = activeScenario === 'solo'
    const claudeUsed = isSolo ? sc.claudeBase : Math.min(cap, Math.round(sc.claudeBase * (fresh ? 1 : 1.42)))
    const otherUsed = isSolo ? 0 : Math.min(82, Math.round(sc.otherBase * (fresh ? 1 : 1.28)))

    const catsEl = document.getElementById('prot-cats')
    if (catsEl) {
      catsEl.innerHTML = sc.cats
        .map(
          (c) => `<div class="prot-cat-card">
            <img src="assets/cats/${c.img}.webp" alt="" width="44" height="44" />
            <div class="prot-cat-info">
              <span class="prot-cat-role">${c.role[lang]}</span>
              <span class="prot-cat-sub">${c.sub[lang]}</span>
            </div>
          </div>`,
        )
        .join('')
    }

    const metersEl = document.getElementById('prot-meters')
    if (metersEl) {
      const cCls = claudeUsed >= 85 ? 'danger' : claudeUsed >= cap ? 'warn' : ''
      const oCls = otherUsed >= 80 ? 'warn' : ''
      const cLabel = lang === 'es' ? `Ventana 5h Claude (tope ${cap}%)` : `Claude 5h window (cap ${cap}%)`
      const oLabel = lang === 'es' ? 'Antigravity / OpenCode paralelo' : 'Parallel Antigravity / OpenCode'
      metersEl.innerHTML = `
        <div class="pm-row">
          <div class="pm-head"><span>${cLabel}</span><span class="mono">${claudeUsed}%</span></div>
          <div class="pm-track"><div class="pm-fill ${cCls}" style="width:${claudeUsed}%"></div></div>
        </div>
        <div class="pm-row">
          <div class="pm-head"><span>${oLabel}</span><span class="mono">${otherUsed}%</span></div>
          <div class="pm-track"><div class="pm-fill ${oCls}" style="width:${otherUsed}%"></div></div>
        </div>`
    }

    const guardsEl = document.getElementById('prot-guards')
    if (guardsEl) {
      const list = sc.guards[lang] || sc.guards.en
      guardsEl.innerHTML = list
        .map((g) => {
          const active = g.on && (fresh || !/0-token|0 tokens|Fresh|frescos/i.test(g.label))
          return `<span class="guard-pill ${active ? 'on' : 'off'}">${active ? '✓ ' : '× '}${g.label}</span>`
        })
        .join('')
    }

    const verdictEl = document.getElementById('prot-verdict')
    if (verdictEl) {
      verdictEl.innerHTML = sc.verdict[lang] || sc.verdict.en
    }
  }

  document.querySelectorAll('.prot-tab').forEach((btn) => {
    btn.addEventListener('click', () => {
      activeScenario = btn.dataset.scenario || 'copilot'
      document.querySelectorAll('.prot-tab').forEach((b) => {
        b.classList.toggle('on', b === btn)
        b.setAttribute('aria-selected', String(b === btn))
      })
      renderProtector()
    })
  })
  capInput?.addEventListener('input', renderProtector)
  freshInput?.addEventListener('change', renderProtector)

  // --- Interactive Cat Cast Expression Gallery ---
  const CAST = [
    {
      id: 'shield',
      name: { en: 'Quota Shield', es: 'Escudo de Cuotas' },
      desc: {
        en: 'Guards your 5-hour and weekly subscription limits, nudges Save & /clear at 60%, and hands off via Fallback Relay if a provider hits its cap.',
        es: 'Cuida tus límites de 5 horas y semanales, avisa Save & /clear al 60% y releva al proveedor de respaldo si llegas al tope.',
      },
    },
    {
      id: 'teacher',
      name: { en: 'Mentor Guide', es: 'Profe Guía' },
      desc: {
        en: 'Lives inside the built-in Tofu Guide (EN/ES): explains context windows, worktrees, diffs, MCPs, and team roles in plain human language.',
        es: 'Vive en la Biblia integrada de Tofu (EN/ES): explica context windows, worktrees, diffs, MCPs y roles en lenguaje simple.',
      },
    },
    {
      id: 'detective',
      name: { en: 'Diff Inspector', es: 'Inspector Diff' },
      desc: {
        en: 'Shows up on reviewer & QA roles inspecting unified diffs, verifying checks, and catching bugs before merging into main.',
        es: 'Aparece en roles de revisión y QA inspeccionando diffs, corriendo checks y atrapando errores antes del merge a main.',
      },
    },
    {
      id: 'gamer',
      name: { en: 'Game Builder', es: 'Creador de Juegos' },
      desc: {
        en: 'Built for creative builders (including non-coders making Roblox games with Claude + Antigravity) experimenting fearlessly with turn Checkpoints.',
        es: 'Pensado para creadores (incluso sin programar, haciendo juegos en Roblox con Claude + Antigravity) probando ideas con Checkpoints.',
      },
    },
    {
      id: 'coffee',
      name: { en: 'Morning Coffee', es: 'Café Matutino' },
      desc: {
        en: 'Greets you when an overnight Factory batch finishes cleanly — ready for a calm Morning Report and 1-click Review & Merge.',
        es: 'Te recibe cuando una tanda nocturna de Factory termina en verde — listo para el Morning Report y Review & Merge.',
      },
    },
    {
      id: 'celebrate',
      name: { en: 'Shipped!', es: '¡Desplegado!' },
      desc: {
        en: 'Appears when your orchestrator completes a multi-agent run, checks pass at 0 tokens, and the branch merges cleanly.',
        es: 'Celebrando cuando tu orquestador cierra una misión multi-agente, los checks pasan en 0 tokens y el merge queda limpio.',
      },
    },
    {
      id: 'conductor',
      name: { en: 'Orchestrator', es: 'Orquestador' },
      desc: {
        en: 'Leads your squad hierarchy: writes short specs, delegates tasks via team_ask, waits cleanly, and merges verified worktrees.',
        es: 'Dirige la jerarquía de tu equipo: escribe specs cortos, delega con team_ask, espera limpio y hace merge verificado.',
      },
    },
    {
      id: 'coding',
      name: { en: 'Deep Work', es: 'Picando Código' },
      desc: {
        en: 'Actively editing files or running tests inside an isolated Git worktree while you watch live or work in Split view.',
        es: 'Editando archivos o corriendo pruebas dentro de su propio worktree de Git mientras miras en vivo o en Split.',
      },
    },
    {
      id: 'night',
      name: { en: 'Factory Shift', es: 'Turno Nocturno' },
      desc: {
        en: 'Moonlit studio mode with Quiet Night notifications, deterministic verification gates, and Sleep Safe caps.',
        es: 'Estudio nocturno con silencio de notificaciones, checks determinísticos y topes Sleep Safe mientras duermes.',
      },
    },
    {
      id: 'thinking',
      name: { en: 'Background Wait', es: 'En Segundo Plano' },
      desc: {
        en: 'Quietly waiting on a long build, test suite, or sub-team handoff without burning extra turns.',
        es: 'Esperando tranquilamente un build largo, tests o el resultado de un sub-equipo sin quemar turnos extra.',
      },
    },
    {
      id: 'surprised',
      name: { en: 'Needs You!', es: '¡Te Necesita!' },
      desc: {
        en: 'Pops up immediately when a Claude approval gate or agent question needs your tap on desktop or phone.',
        es: 'Salta al instante cuando una aprobación de Claude o pregunta del agente necesita tu OK en PC o celular.',
      },
    },
    {
      id: 'reading',
      name: { en: 'Specs & Memory', es: 'Specs y Memoria' },
      desc: {
        en: 'Reading shared project notes, FTS5 memories, and short specs so every agent stays aligned across clears.',
        es: 'Leyendo notas compartidas, memoria FTS5 y specs cortos para mantenerse alineado incluso tras /clear.',
      },
    },
  ]

  function renderCast() {
    const grid = document.getElementById('cast-grid')
    const spot = document.getElementById('cast-spotlight')
    if (!grid || !spot) return
    grid.innerHTML = CAST.map(
      (c) => `<button type="button" class="cast-btn ${c.id === activeCast ? 'on' : ''}" data-cast="${c.id}">
        <img src="assets/cats/${c.id}.webp" alt="${c.name[lang]}" width="56" height="56" loading="lazy" />
        <span class="cast-name">${c.name[lang]}</span>
      </button>`,
    ).join('')

    grid.querySelectorAll('.cast-btn').forEach((btn) => {
      btn.addEventListener('click', () => {
        activeCast = btn.dataset.cast || 'shield'
        renderCast()
      })
    })

    const cur = CAST.find((c) => c.id === activeCast) || CAST[0]
    spot.innerHTML = `<img src="assets/cats/${cur.id}.webp" alt="${cur.name[lang]}" width="72" height="72" />
      <div><h3>${cur.name[lang]}</h3><p>${cur.desc[lang]}</p></div>`
  }

  function applyLang() {
    document.documentElement.lang = lang
    document.querySelectorAll('[data-i18n]').forEach((el) => {
      const val = t(el.dataset.i18n)
      if (val) el.innerHTML = val
    })
    langBtn.textContent = lang === 'es' ? 'EN' : 'ES'
    localStorage.setItem('tofu.site.lang', lang)
    renderLoungeMode(loungeMode)
    renderProtector()
    renderCast()
    const tags = FLY_TAGS[lang] || FLY_TAGS.en
    document.querySelectorAll('.stream-chip[data-chip-idx]').forEach((el) => {
      const idx = Number(el.dataset.chipIdx || 0)
      el.textContent = tags[idx % tags.length]
    })
    requestAnimationFrame(buildCatStream)
  }

  function setTheme(next) {
    document.documentElement.setAttribute('data-theme', next)
    localStorage.setItem('tofu.site.theme', next)
  }

  const savedTheme =
    localStorage.getItem('tofu.site.theme') ||
    (window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light')
  setTheme(savedTheme)

  themeBtn.addEventListener('click', () => {
    const cur = document.documentElement.getAttribute('data-theme')
    setTheme(cur === 'dark' ? 'light' : 'dark')
  })

  langBtn.addEventListener('click', () => {
    lang = lang === 'es' ? 'en' : 'es'
    applyLang()
  })

  function renderLoungeMode(mode) {
    loungeMode = mode
    lounge.dataset.mode = mode
    const isNight = mode === 'night'
    dayBtn.classList.toggle('on', !isNight)
    dayBtn.setAttribute('aria-selected', String(!isNight))
    nightBtn.classList.toggle('on', isNight)
    nightBtn.setAttribute('aria-selected', String(isNight))

    document.getElementById('img-lead').src = isNight ? 'assets/cats/night.webp' : 'assets/cats/conductor.webp'
    document.getElementById('img-coder').src = isNight ? 'assets/cats/shield.webp' : 'assets/cats/coding.webp'
    document.getElementById('img-rev').src = isNight ? 'assets/cats/coffee.webp' : 'assets/cats/detective.webp'

    document.getElementById('bub-lead').innerHTML = t(isNight ? 'lounge.nightLead' : 'lounge.catLead')
    document.getElementById('bub-coder').innerHTML = t(isNight ? 'lounge.nightCoder' : 'lounge.catCoder')
    document.getElementById('bub-rev').innerHTML = t(isNight ? 'lounge.nightRev' : 'lounge.catRev')
    hudText.innerHTML = t(isNight ? 'lounge.nightHud' : 'lounge.dayHud')
    stageCaption.innerHTML = t(isNight ? 'lounge.captionNight' : 'lounge.captionDay')
  }

  dayBtn.addEventListener('click', () => renderLoungeMode('day'))
  nightBtn.addEventListener('click', () => renderLoungeMode('night'))

  const QUIPS = {
    en: {
      lead: ['Delegating cleanly!', 'Check tofu mem!', 'Spec saved ✓'],
      coder: ['Shipping in worktree!', '0 type errors!', 'Checkpoint saved ✓'],
      reviewer: ['Inline diff clean!', 'All checks green!', 'Ready to merge!'],
    },
    es: {
      lead: ['¡Delegando tareas!', '¡Revisa tofu mem!', 'Spec lista ✓'],
      coder: ['¡Avanzando en worktree!', '¡0 errores!', 'Checkpoint listo ✓'],
      reviewer: ['¡Diff inline limpio!', '¡Checks en verde!', '¡Listo para merge!'],
    },
  }
  const quipIdx = { lead: 0, coder: 0, reviewer: 0 }

  document.querySelectorAll('.cat-actor').forEach((btn) => {
    btn.addEventListener('click', () => {
      const who = btn.dataset.cat
      btn.classList.remove('hop')
      void btn.offsetWidth
      btn.classList.add('hop')
      const bub = btn.querySelector('.cat-bubble')
      const list = (QUIPS[lang] || QUIPS.en)[who]
      if (bub && list) {
        bub.textContent = list[quipIdx[who] % list.length]
        quipIdx[who] += 1
      }
    })
  })

  document.querySelectorAll('.shot-tab').forEach((tab) => {
    tab.addEventListener('click', () => {
      const key = tab.dataset.shot
      document.querySelectorAll('.shot-tab').forEach((b) => {
        b.classList.toggle('on', b === tab)
        b.setAttribute('aria-selected', String(b === tab))
      })
      document.querySelectorAll('.shot-pane').forEach((p) => {
        p.classList.toggle('on', p.dataset.pane === key)
      })
      requestAnimationFrame(buildCatStream)
    })
  })

  document.querySelectorAll('.faq-list details').forEach((d) => {
    d.addEventListener('toggle', () => requestAnimationFrame(buildCatStream))
  })

  document.querySelectorAll('.copy-btn').forEach((btn) => {
    btn.addEventListener('click', async () => {
      const code = document.getElementById(btn.dataset.copy)
      if (!code) return
      try {
        await navigator.clipboard.writeText(code.textContent.trim())
        btn.classList.add('ok')
        btn.textContent = t('tut.copied')
        setTimeout(() => {
          btn.classList.remove('ok')
          btn.textContent = t('tut.copy')
        }, 1600)
      } catch {
        /* clipboard denied */
      }
    })
  })

  async function syncLatestRelease() {
    try {
      const res = await fetch(`https://api.github.com/repos/${REPO}/releases/latest`, {
        headers: { Accept: 'application/vnd.github+json' },
      })
      if (!res.ok) return
      const rel = await res.json()
      const tag = rel.tag_name || `v${FALLBACK_VERSION}`
      const assets = Array.isArray(rel.assets) ? rel.assets : []
      const win = assets.find((a) => /_x64-setup\.exe$/i.test(a.name))
      document.getElementById('nav-version').textContent = tag
      document.getElementById('dl-win-ver').textContent = tag
      if (win?.browser_download_url) {
        document.getElementById('dl-win').href = win.browser_download_url
        document.querySelectorAll('.win-exe-name').forEach((el) => (el.textContent = win.name))
      }
    } catch {
      /* offline / rate limited — fallback links still work */
    }
  }

  applyLang()
  window.addEventListener('load', buildCatStream)
  if (document.fonts && document.fonts.ready) {
    document.fonts.ready.then(buildCatStream)
  }
  syncLatestRelease()
})()
