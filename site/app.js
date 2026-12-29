(() => {
  const REPO = 'krilinxito/tofu'
  const FALLBACK_VERSION = '0.31.1'

  // Bilingual copy (English + Spanish) so both global users and Spanish speakers feel at home.
  const ES = {
    'nav.studio': 'Estudio',
    'nav.features': 'Funciones',
    'nav.tutorial': 'Tutorial',
    'nav.faq': 'Preguntas',
    'nav.download': 'Descargar',
    'hero.eyebrow': 'Código abierto · Windows, Laptop y Celular por Tailscale',
    'hero.title': 'Una ventana hacia tus agentes de código — nunca un harness.',
    'hero.lead':
      'Corre <strong>Claude Code</strong>, <strong>Antigravity (agy)</strong>, <strong>OpenCode</strong> y <strong>Codex</strong> en paralelo dentro de terminales reales. Míralos trabajar en tu <strong>Tofu Cat Lounge</strong>, exprime dos planes de $20 y contrólalo todo desde tu PC o celular.',
    'hero.dlWin': 'Descargar para Windows',
    'hero.readGuide': 'Guía rápida (5 min) →',
    'hero.dlNote':
      'Instalador firmado de Windows x64 (incluye daemon y auto-actualizador). En Android e iOS solo escanea tu QR desde Chrome o Safari para instalar la PWA a pantalla completa — con Web Push VAPID cifrado y bloqueo por PIN AES-256, sin APK ni ntfy.',
    'hero.allReleases': 'Notas de versión ↗',
    'lounge.dayHud': 'Árbol de 3 gatos · Haz click para saludar',
    'lounge.nightHud': 'Factory nocturno · Sleep Safe activo',
    'lounge.catLead': 'Dirigiendo equipo…',
    'lounge.catCoder': '→ Programando shaders…',
    'lounge.catRev': '✓ ¡Tests verdes!',
    'lounge.nightLead': 'Guardia nocturna · ≤65%',
    'lounge.nightCoder': 'Avanzando cards · ≤80%',
    'lounge.nightRev': 'Gate: pnpm test ✓',
    'lounge.captionDay':
      'Cada agente vivo aparece como un gatito Tofu en tu estudio — haz click en cualquier gato en la app para saltar directo a su chat o terminal.',
    'lounge.captionNight':
      'Cambia a Factory para tandas nocturnas: worktree aislado, verificación local, silencio nocturno y failover automático entre proveedores.',
    'p1.t': 'CLIs oficiales intactos',
    'p1.d':
      'Tofu nunca lee, copia ni hace proxy de tus credenciales de Claude o Gemini. Los agentes corren sin modificar en terminales reales con hooks solo-lectura.',
    'p2.t': 'Las sesiones sobreviven a todo',
    'p2.d':
      'Claude Code corre en terminales inmortales <code>psmux</code>/<code>tmux</code>, mientras Antigravity, OpenCode y Codex corren por <strong>ACP multiplexado</strong> (~50 ms por worker, cambio en vivo de modelo/modo y fallback automático a terminal).',
    'p3.t': 'Pensado para planes de $20 + $20',
    'p3.d':
      'Memoria upsert FTS5 (<code>tofu mem --key</code> + índice compacto), contratos en <code>.tofu/specs/</code>, Context Rot Guard, topes Sleep Safe de 5h y cadenas de relevo configurables (ej. Opus → Carbon → Neon) para cuidar tus tokens.',
    'p4.t': 'Privado sobre Tailscale',
    'p4.d':
      'El daemon solo escucha en <code>127.0.0.1</code> con tokens por dispositivo, validación de dueño y Web Push VAPID cifrado directo — sin nube de terceros.',
    'show.title': 'Mira Tofu en acción',
    'show.sub': 'Diseño japonés limpio y cálido sin ruido de tarjetas anidadas — pensado para foco de día y autonomía de noche.',
    'show.tDay': 'Co-Pilot (Día)',
    'show.tCanvas': 'Design Canvas',
    'show.tNight': 'Factory (Noche)',
    'show.tOrch': 'Orquesta y Memoria',
    'show.tDiff': 'Diff Oscuro y Worktrees',
    'show.tMobile': 'Celular PWA',
    'show.cDay':
      'Tofu Cat Lounge en vivo desde Home con un compositor claro en dos ejes: elige Co-Pilot o Factory, y luego Solo, Squad Design + Code o tus Blueprints.',
    'show.cCanvas':
      'Editor visual tipo Figma integrado en sesiones Solo y Squad: previsualiza cualquier dev server local o HTML del proyecto, ajusta estilos y texto en vivo (0 tokens), deja pines numerados y envía diffs exactos con archivo:línea en 1 click.',
    'show.cNight':
      'Pasa a Factory para correr lotes de noche: worktrees de git aislados, comando de verificación local (ej. pnpm test), Quiet Night y topes Sleep Safe de 5h.',
    'show.cOrch':
      'Dirige a tu equipo desde el Cat Lounge con click directo al chat, edita roles al vuelo con lápiz o click derecho, o invoca agentes con @menciones.',
    'show.cDiff':
      'Revisa diffs unificados por worktree en modo oscuro o claro, haz merge directo a main, navega archivos o edita secretos .env enmascarados.',
    'show.cMob1': 'PWA auto-instalable + notificaciones push VAPID cifradas en Android e iOS',
    'show.cMob2': 'Revisa diffs y guía a tus agentes desde el celular',
    'feat.title': 'Dos modos. Un solo espacio tranquilo.',
    'feat.sub': 'Trabaja mano a mano con un squad pequeño de día, o deja tareas verificadas corriendo mientras duermes.',
    'feat.cpTitle': 'Acompañamiento interactivo con squads pequeños',
    'feat.cp1':
      '<strong>Design Canvas (editor web tipo Figma):</strong> inspecciona cualquier dev server local o HTML en Solo o Squad, edita tipografía/espaciado/colores en vivo (0 tokens) y manda diffs quirúrgicos a tu agente.',
    'feat.cp2':
      '<strong>Split View, Cola de mensajes y handoff:</strong> mira a Claude diseñar a la izquierda mientras Gemini Neon programa a la derecha, encola ideas con <code>Alt+↑</code> y pásale respuestas en 1 click.',
    'feat.cp3':
      '<strong>Memoria Engram v2, Specs y Context Rot Guard:</strong> actualiza decisiones por clave (<code>tofu mem --key</code>), guarda contratos cortos en <code>.tofu/specs/</code> y recibe aviso calmado de <strong>Save &amp; /clear</strong> al pasar 60% de contexto.',
    'feat.cp4':
      '<strong>Cambio en vivo Co-Pilot ⇄ Factory:</strong> configura todo en Co-Pilot y pasa esa misma sesión viva a modo Factory (y de vuelta a Co-Pilot en la mañana) sin perder agentes ni contexto.',
    'feat.faTitle': 'Tandas nocturnas autónomas con barandillas',
    'feat.fa1':
      '<strong>Grafo de Tareas ejecutable (<code>tofu tasks</code>):</strong> cards en <code>.tofu/cards</code> con dependencias <code>depends_on</code> y bloqueo atómico.',
    'feat.fa2':
      '<strong>Checks determinísticos (<code>.tofu/checks/</code>) y Crons Wake-Gate (0 tokens):</strong> corre tus scripts automáticamente en <code>task_done</code>, <code>team merge</code> y crons — gastando 0 tokens en verde y despertando a la IA con el error pre-digerido solo si falla.',
    'feat.fa3':
      '<strong>Sleep Safe y Quiet Night:</strong> topes automáticos de 5h (Claude ≤ 65%, Neon ≤ 80%) y silencio nocturno sin spam de notificaciones.',
    'feat.fa4':
      '<strong>Agent Relay y cadenas de relevo configurables:</strong> define reglas como <code>Opus → Carbon → Neon</code> (globales o por rol) para que, si un agente llega a su tope de 5h o falla, otro proveedor con cuota libre tome su worktree, rol y contexto — en Factory y Co-Pilot.',
    'tut.title': 'Tutorial rápido de 5 minutos',
    'tut.sub': 'De cero a agentes en paralelo en PC y celular — copia, pega y listo.',
    'tut.copy': 'Copiar',
    'tut.copied': '¡Copiado!',
    'tut.s1t': 'Instala requisitos previos y Tofu (Windows)',
    'tut.s1d':
      'Asegúrate de tener <a href="https://git-scm.com/download/win" target="_blank" rel="noopener">Git for Windows</a> y al menos un CLI de agente logueado (Claude Code, Antigravity <code>agy</code>, OpenCode o Codex). Luego instala <strong>psmux</strong> (el multiplexor que mantiene vivas tus sesiones) y ejecuta el instalador de Tofu:',
    'tut.s1tip':
      'Luego ejecuta <code class="win-exe-name">Tofu_0.31.1_x64-setup.exe</code> desde el botón de descarga de arriba. Abrir Tofu inicia el daemon automáticamente.',
    'tut.s2t': 'Conecta los hooks solo-lectura y el skill integrado',
    'tut.s2d':
      'Ejecuta <code>tofu integrate</code> una sola vez para que Claude Code y Antigravity reporten su estado en vivo, medidores de cuota y reciban el skill oficial <code>tofu</code>. Tus configs previos se respaldan en <code>*.tofu.bak</code>.',
    'tut.s3t': 'Arranca tu primer Squad en Co-Pilot',
    'tut.s3d':
      'Agrega una carpeta de proyecto en <strong>Projects → +</strong>. En <strong>Home</strong>, deja activo <strong>Co-Pilot</strong>, elige <strong>Squad · Design + Code</strong> (Claude Sonnet + Gemini Neon Medium), escribe tu objetivo y pulsa <strong>Enter</strong>.',
    'tut.s3a':
      'Haz click en cualquier gato del <strong>Cat Lounge</strong> para saltar a su chat (o lápiz / click derecho para editar su rol al vuelo), o escribe <code>@opus</code> / <code>@neon</code> directo en el compositor.',
    'tut.s3b':
      'Usa el botón <strong>Split</strong> en escritorio para ver dos agentes lado a lado, y pulsa <strong>Save &amp; /clear</strong> en el panel <strong>Memory</strong> cuando crezca el contexto.',
    'tut.s4t': 'Deja corriendo una tanda nocturna en modo Factory',
    'tut.s4d':
      'Agrega tareas al Board del proyecto (o por terminal con <code>tofu tasks add</code>). En Home, cambia el switch a <strong>Factory</strong> (¡verás el estudio cambiar a noche con luna y lámpara!), escribe tu comando de verificación (ej. <code>pnpm test</code>), revisa los topes de 5h y pulsa Enter.',
    'tut.s4tip':
      'Si Claude alcanza su tope de 5h durante la noche, Tofu avisa automáticamente a tus otros proveedores (ej. Neon) para que sigan con tareas independientes y te muestra un botón <strong>Resume</strong> en el Morning Report al volver tu cuota.',
    'tut.s5t': 'Contrólalo desde el celular + MCP local opcional',
    'tut.s5d':
      'Expón Tofu en privado dentro de tu red Tailscale, abre <strong>Settings → Pair another device</strong> en Tofu y escanea el QR con Chrome (Android) o Safari (iOS). Tofu te ofrece instalar la <strong>PWA</strong> a pantalla completa, activar <strong>notificaciones push cifradas</strong> y proteger tus llaves con un <strong>PIN AES-256</strong> que se bloquea tras 2 minutos — ¡cero APK y cero <code>ntfy</code>!',
    'tut.s5mcp':
      '<strong>Extra (opcional):</strong> registra el servidor MCP local de Tofu (cero dependencias) para que Claude use memoria, tareas y mailbox sin peleas con comillas en Bash:',
    'faq.title': 'Preguntas frecuentes',
    'faq.sub': 'Respuestas directas sobre seguridad, suscripciones y plataformas.',
    'faq.q1': '¿Tofu lee o hace proxy de mis credenciales de Claude o Gemini?',
    'faq.a1':
      'Nunca. Tofu tiene una regla estricta ("una ventana, no un harness"): jamás toca <code>~/.claude/.credentials*</code> ni archivos de autenticación de <code>~/.gemini</code>, nunca llama APIs de Anthropic o Google directo y siempre lanza los CLIs oficiales sin modificar en terminales reales.',
    'faq.q2': '¿Es seguro usar Factory Mode con mis planes de $20/mes?',
    'faq.a2':
      'Sí. Factory Mode solo corre cuando tú lo activas explícitamente, aplica topes Sleep Safe de 5 horas (65% Claude / 80% Neon por defecto), corta los reintentos tras 3 fallos y jamás hace loops automáticos 24/7 al resetear las 5h — reanudar tras el reset es siempre un click tuyo en el Morning Report.',
    'faq.q3': '¿Cómo instalo Tofu en el celular? ¿Necesito un APK o ntfy?',
    'faq.a3':
      '¡Cero APK, cero tiendas y cero ntfy! Tofu en celular es 100% Full PWA: abre tu enlace de vinculación en Chrome (Android) o Safari (iOS) y Tofu te ofrece instalar la app en tu pantalla de inicio, activar Web Push VAPID cifrado directo desde tu PC y proteger tus llaves con un PIN opcional cifrado con AES-256-GCM (se bloquea automáticamente tras 2 minutos en segundo plano).',
    'faq.q4': '¿Funciona Tofu en Linux o macOS?',
    'faq.a4':
      'Windows 10/11 (con Git Bash + psmux) es la plataforma principal con instaladores firmados, y el daemon en Go + UI en Svelte también funcionan en Linux y macOS usando <code>tmux</code> compilando desde el repo.',
    'foot.tag': 'Una ventana personal hacia tus agentes de código. Hecho con papel crema y tinta.',
    'foot.releases': 'Releases',
    'foot.install': 'Guía de instalación',
    'foot.manual': 'Manual',
    'foot.spec': 'Diseño',
  }

  // Save original English HTML strings before any translation swap.
  const EN = {}
  document.querySelectorAll('[data-i18n]').forEach((el) => {
    EN[el.dataset.i18n] = el.innerHTML
  })

  let lang = localStorage.getItem('tofu.site.lang') || (/^es\b/i.test(navigator.language || '') ? 'es' : 'en')
  let loungeMode = 'day'

  const langBtn = document.getElementById('lang-toggle')
  const themeBtn = document.getElementById('theme-toggle')
  const lounge = document.getElementById('hero-lounge')
  const dayBtn = document.getElementById('lounge-day-btn')
  const nightBtn = document.getElementById('lounge-night-btn')
  const hudText = document.getElementById('hud-text')
  const stageCaption = document.getElementById('stage-caption')

  function t(key) {
    return (lang === 'es' ? ES[key] : EN[key]) || EN[key] || ES[key] || ''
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

  // Interactive Hero Cat Lounge Day (Co-Pilot) / Night (Factory) switcher
  function renderLoungeMode(mode) {
    loungeMode = mode
    lounge.dataset.mode = mode
    const isNight = mode === 'night'
    dayBtn.classList.toggle('on', !isNight)
    dayBtn.setAttribute('aria-selected', String(!isNight))
    nightBtn.classList.toggle('on', isNight)
    nightBtn.setAttribute('aria-selected', String(isNight))

    document.getElementById('img-lead').src = isNight ? 'assets/cats/night.webp' : 'assets/cats/conductor.webp'
    document.getElementById('img-coder').src = isNight ? 'assets/cats/coding.webp' : 'assets/cats/coding.webp'
    document.getElementById('img-rev').src = isNight ? 'assets/cats/thinking.webp' : 'assets/cats/happy.webp'

    document.getElementById('bub-lead').textContent = t(isNight ? 'lounge.nightLead' : 'lounge.catLead')
    document.getElementById('bub-coder').textContent = t(isNight ? 'lounge.nightCoder' : 'lounge.catCoder')
    document.getElementById('bub-rev').textContent = t(isNight ? 'lounge.nightRev' : 'lounge.catRev')
    hudText.textContent = t(isNight ? 'lounge.nightHud' : 'lounge.dayHud')
    stageCaption.textContent = t(isNight ? 'lounge.captionNight' : 'lounge.captionDay')
  }

  dayBtn.addEventListener('click', () => renderLoungeMode('day'))
  nightBtn.addEventListener('click', () => renderLoungeMode('night'))

  // Fun interactive hop + greeting when clicking a cat in the hero lounge!
  const QUIPS = {
    en: {
      lead: ['Delegating cleanly!', 'Check tofu mem!', 'Plan aligned ✓'],
      coder: ['Shipping in worktree!', '0 type errors!', 'Running tests…'],
      reviewer: ['All 170 tests green!', 'Ready to merge!', 'Zero slop diff ✓'],
    },
    es: {
      lead: ['¡Delegando tareas!', '¡Revisa tofu mem!', 'Spec lista ✓'],
      coder: ['¡Avanzando en worktree!', '¡0 errores!', 'Corriendo tests…'],
      reviewer: ['¡170 tests en verde!', '¡Listo para merge!', 'Diff sin slop ✓'],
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

  // Screenshot tabs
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
    })
  })

  // Copy buttons in tutorial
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

  // Live GitHub Latest Release lookup so download links NEVER go stale.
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
      /* offline / rate limited — fallback v0.25.0 links still work */
    }
  }

  applyLang()
  syncLatestRelease()
})()
