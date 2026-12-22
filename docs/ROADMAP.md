# Tofu vNext Roadmap — Fluidez, Orquesta Real y Presupuesto $20+$20

> **Objetivo:** Convertir a Tofu en un workspace de uso diario ultra-fluido (para uso personal y adopción pública), capaz de combinar **dos ejes independientes** sin burocracia y optimizado específicamente para **dos suscripciones de \$20/mes** (Claude Pro + Antigravity/Gemini Pro), no planes ilimitados de \$200+.
>
> **Regla innegociable:** Todo el roadmap cumple estrictamente con `DESIGN §20` y `AGENTS.md`: Tofu sigue siendo una **ventana**, nunca un harness (CLIs oficiales sin modificar, cero robo/proxy de credenciales, cero `-p`/Agent SDK, hooks observe-only, y el daemon nunca inventa ni reintenta prompts por su cuenta).

---

## 0. Modelo Mental (2 Ejes Ortogonales)

Tofu separa **quién trabaja** de **cuánta autonomía tiene**:

| | **Co-Pilot** (en vivo contigo) | **Factory** (nocturno / AFK) |
|---|---|---|
| **Solo** *(1 agente)* | Chat instantáneo del día a día (estilo T3 Code) | 1 agente atacando una lista de tareas del Board con verificación automática |
| **Squad / Orquesta** *(2+ roles)* | **Ej. tu juego:** Claude (Diseño) + Neon (Código) lado a lado, comunicados y compartiendo memoria mientras vos intervenís en ambos | Pool de 2–4 workers en git worktrees reclamando tareas del Task Graph en paralelo con Verification Gates y silencio nocturno |

---

## 1. Estrategia Técnica de Ahorro de Tokens (Presupuesto \$20 + \$20)

Con dos suscripciones de \$20/mes, el enemigo #1 no es la velocidad — es **quemar la ventana de 5 horas** en contexto inflado, briefs repetitivos y re-lecturas de archivos. Cada fase aplica 5 palancas técnicas concretas:

1. **Dieta de Briefs (−65% a −75% de overhead en el Turno 1):**
   `web/src/lib/team.ts` hoy pega ~40 líneas de manual de `tofu team` en cada primer mensaje, aunque todos los agentes ya tienen la skill `tofu` instalada (ADR 0030). El brief inicial baja a ~6–8 líneas limpias (roles, `owns` y objetivo).
2. **Memoria Persistente del Proyecto (`tofu mem`, SQLite + FTS5, inspirado en Engram):**
   En vez de que Neon re-lea 20 archivos al empezar una tarea o que Claude le pegue resúmenes gigantes de diseño, las decisiones, contratos, rutas de assets y convenciones viven en SQLite FTS5 (`tofu mem add/search`). Cada agente consulta solo lo que necesita (~100 tokens vs ~10,000).
3. **Higiene de Contexto + Cache-Friendly:**
   Un chat de 120k tokens quema ~6× más cuota por turno que uno de 20k.
   - Botón de 1 clic **"Guardar en memoria y `/clear`"** cuando el medidor pasa de 60%.
   - En modo Factory: **1 tarea = contexto fresco** (`--fresh`), nunca chats eternos pudriéndose toda la noche.
   - Salidas compactas por defecto en `tofu team wait` / `tofu tasks` (diffstat + archivos tocados + resultado de tests, tope default 2,500 chars en vez de 8k–30k).
4. **Tiering Asimétrico "Cerebro vs Músculo" (\$20 Claude + \$20 Gemini):**
   Claude Pro tiene la ventana de 5h más ajustada (especialmente Opus). Presets afinados para cuidar esa cuota:
   - **Claude (Sonnet por defecto, Opus bajo demanda):** Diseño, arquitectura, specs cortas y review puntual (*nunca* leer logs enormes ni picar boilerplate).
   - **Gemini Neon (Medium por defecto):** Exploración del repo, implementación, builds, tests y refactors pesados.
5. **Verificación Determinística Local (`tofu tasks done`):**
   El agente no quema 4 turnos corriendo comandos y leyendo 800 líneas de output: `tofu tasks done <id>` ejecuta el comando de verificación del proyecto localmente y, si falla, devuelve **solo las últimas ~40 líneas del error** + contador de intentos (`1/3`).

---

## 2. Fases del Roadmap

### Fase 1 — Fluidez Diaria y Co-Pilot Ultra-Rápido *(Impacto inmediato)*

**Meta:** Que abrir Tofu y empezar a trabajar con 1 agente o un Squad chico (ej. Claude Diseño + Neon Código) tome **menos de 3 segundos**, sin modales largos ni fricción al promptear.

- [x] **1.1 Composer directo en Home y en Proyecto (estilo T3 Code):**
  - Reemplazar el botón solitario "New session" en `Home.svelte` por un composer listo para escribir.
  - Barra compacta debajo con 4 pills que recuerdan tu última elección: `Proyecto` · `Modo (Solo / Quick Squad)` · `Agente + Modelo/Effort` · `Worktree on/off`.
  - `Enter` crea la sesión y manda el primer mensaje. El modal completo (`NewSession.svelte`) queda accesible vía "Personalizar / Editor de equipo".
  - Incluir presets **Quick Squad** de 1 clic (ej. `Claude Diseño + Neon Código`, más tus Blueprints pineados) y **Role Presets** reutilizables (Designer, Coder, Reviewer, Game Designer, Debugger, Explorer + presets custom guardables en `TeamEditor`).
- [x] **1.2 Cola de mensajes (Message Queue) en `Reader.svelte`:**
  - Mientras el agente está `working`, permitir seguir escribiendo y encolar 1 o más mensajes (visibles como chips editables/reordenables/borrables encima del composer).
  - Al pasar a `idle`, el cliente/daemon envía el siguiente mensaje en cola (texto literal escrito por el usuario — 100% compatible con §20).
- [x] **1.3 Controles de 1 clic en el composer:**
  - Botón/pill visible de **Plan Mode** (envía el toggle/comando nativo del CLI).
  - Atajo `Alt+Up` en composer vacío para editar el último mensaje.
  - En `+ Create skill`, añadir pestaña **"Quick prompt"** (nombre + 2–5 líneas → guarda `SKILL.md` directo sin abrir sesión de entrevista).
- [x] **1.4 Split View en Desktop (estilo Herdr / Gentle Shell):**
  - Botón para dividir la vista de sesión en **2 paneles lado a lado** (ej. Claude Diseño a la izquierda + Neon Código a la derecha, o Chat + Terminal/Diff), con cabecera independiente por panel.
- [x] **1.5 Dieta de Briefs y Handoff Ligero (`@rol` / "Pasar a…"):**
  - Recortar `web/src/lib/team.ts` eliminando el manual duplicado de `tofu team` (delegado a la skill `tofu`) y reduciendo el tope default de `tofu team wait` a 2,500 chars (`--full` sigue disponible).
  - Botón **"Send to `<rol>`"** en cualquier mensaje del chat (para enviar una decisión de diseño de Claude directo al panel de Neon sin copy-paste).
- [x] **1.6 Resumen de Diff por Turno en el Chat:**
  - Al terminar un turno con ediciones, mostrar chips clickeables de los archivos editados directo bajo el bloque de trabajo para abrirlos en `Files`.

**Criterio de aceptación Fase 1:** Abrir Tofu → escribir prompt con `Claude + Neon` en 1 clic → verlos lado a lado → encolar mensajes mientras trabajan → pasar una spec de Claude a Neon con 1 clic → consumo inicial de brief reducido >60%.

---

### Fase 2 — Memoria Compartida + Comunicación Real sin Bloqueo *(Ahorro de tokens y paralelismo real)*

**Meta:** Que los agentes dejen de "pasarse prompts por turno" y compartan un cerebro común liviano, trabajando al mismo tiempo con mínima pérdida de tokens.

- [x] **2.1 Memoria Persistente por Proyecto (`tofu mem`, SQLite + FTS5):**
  - Nueva tabla `memories` + índice virtual `memories_fts` (`FTS5`, soportado nativamente por `modernc.org/sqlite`) en `daemon/internal/store/`.
  - Campos: `id`, `project_id`, `topic` (ej. `design`, `arch`, `contract`, `asset`, `bug`), `title`, `body` (compacto, ≤ 2000 chars), `author`, `created_at`, `updated_at`.
  - CLI: `tofu mem add --topic <t> "<título>" "<contenido>"`, `tofu mem search "<query>"`, `tofu mem list [--topic <t>]`, `tofu mem rm <id>`.
  - Panel "Memory" en `SessionView` para ver, buscar, agregar o borrar decisiones a mano, más botón **"Save & `/clear`"**!
- [x] **2.2 Mailbox Asíncrono entre Roles (`tofu team msg` / `tofu team inbox`):**
  - Nueva tabla `team_messages` (scoped por sesión): cualquier rol puede dejar un aviso corto a otro rol o a `all` sin quedar bloqueado en `wait`.
  - Cuando un agente corre `tofu team inbox` (o `team_msg` vía `tofu mcp`), lee y marca como leídos sus mensajes pendientes.
  - En Co-Pilot, pestaña **Mailbox** dentro del panel de Memoria para ver y enviar mensajes desde la UI.
- [x] **2.3 Task Graph Ejecutable sobre `.tofu/cards` (`tofu tasks` + `tofu mcp`):**
  - Extender el front matter de las tarjetas de `daemon/internal/board/board.go` (retrocompatible) con: `depends_on`, `role`, `owner`, `verify_cmd`, `attempts`, `max_attempts`, `blocked_reason` + estado `blocked`.
  - CLI atómico para agentes: `tofu tasks ready`, `list`, `add`, `claim`, `done` (con Verification Gate local y tail de ~40 líneas), `block`.
  - Servidor MCP local sobre stdio (`tofu mcp`) con 6 tools ultra-compactos (`mem_search`, `mem_save`, `task_ready`, `task_claim`, `task_done`, `team_msg`).
  - Actualizar la skill `tofu` (`daemon/internal/integrate/tofu-skill/SKILL.md` v2).

**Criterio de aceptación Fase 2:** En una sesión con Claude (Diseño) + Neon (Código), Claude guarda 3 decisiones en `tofu mem` y crea 3 cards con dependencias en `tofu tasks`; 2 workers de Neon reclaman las 2 independientes en paralelo, consultan `tofu mem` sin re-leer todo el repo, y pasan el Verification Gate al cerrar cada card.

---

### Fase 3 — Modo Factory (Full Auto Nocturno Seguro)

**Meta:** Poder dejar a Tofu trabajando **mientras dormís** (en Solo o en Squad), con cero spam de notificaciones, aislamiento total de `main` y protección estricta de tus suscripciones de \$20.

- [x] **3.1 Switch explícito `Co-Pilot` ↔ `Factory` por sesión:**
  - Switch `Co-Pilot` / `Factory (Night)` en `Home.svelte`, persistido en SQLite (`sessions.factory`), compatible tanto con Solo como con Squad.
- [x] **3.2 Verification Gate por sesión / card:**
  - `verify_cmd` y `max_attempts` (default 3) ejecutados determinísticamente por `tofu tasks done <id>` con salida compacta de últimas ~40 líneas.
- [x] **3.3 Silencio Nocturno ("Quiet Night") + Morning Report:**
  - Filtro `QuietNight` en `daemon/internal/notify/watcher.go` que suprime alertas intermedias mientras algún agente sigue trabajando y dispara 1 solo aviso terminal.
  - Banner **Morning Report** en `SessionView.svelte` con estado de cards (`done / doing / todo / blocked`), consumo 5h y acceso directo a **Review & Merge**.
- [x] **3.4 Tope de Cuota "Sleep Safe":**
  - Topes configurables por proveedor (`Claude ≤ 65%`, `Neon ≤ 80%`) aplicados automáticamente como `StopPct` al arrancar sesiones Factory.

**Criterio de aceptación Fase 3:** Lanzar una Factory nocturna con 4 cards en el Board → se ejecutan en worktree aislado con Verification Gate → 0 notificaciones durante la noche → al terminar llega 1 resumen con diff listo para revisar y mergear.

---

### Fase 4 — Móvil 100% Vanilla (PWA + Web Push Estándar, Adiós `ntfy` Obligatorio)

**Meta:** Que cualquier persona (y vos hoy mismo sin pelear con APKs rotos por USB) pueda abrir Tofu en Android o iPhone en 30 segundos, instalarlo en su pantalla de inicio y recibir notificaciones nativas **sin instalar `ntfy` ni configurar UnifiedPush**.

- [x] **4.1 VAPID estándar (RFC 8292) en `daemon/internal/notify/vapid.go` y `webpush.go`:**
  - Par de llaves VAPID P-256 persistido en SQLite (`settings`), firma ES256 pura en stdlib de Go y endpoint `GET /api/v1/push/vapid`.
- [x] **4.2 PWA Instalable en `web/`:**
  - `web/public/manifest.json`, `web/public/sw.js` (push + `notificationclick` directo a la sesión) y componente `BrowserPush.svelte` en `Settings` (1 tap, sin `ntfy`, compatible con Android Chrome e iOS Safari 16.4+).
- [x] **4.3 Limpieza del flujo Android nativo (opcional):**
  - Script `scripts/install-phone.ps1` para instalación USB firmada consistente con `adb install -r` (con `-CleanUninstall` si hubo conflicto de firma).

**Criterio de aceptación Fase 4:** Abrir el link de pairing en Chrome Android (sin instalar APK ni `ntfy`) → "Instalar app" → activar notificaciones en 1 tap → recibir push real con la pantalla bloqueada y abrir la sesión al tocarla.

---

## 3. Orden Recomendado de Ejecución

1. **Empezar por Fase 1 (1.1 + 1.4 + 1.5 primero):** Te da **fluidez diaria inmediata** + **Split View para tu juego (Claude Diseño + Neon Código)** + **ahorro de tokens desde el minuto uno** (dieta de briefs).
2. **Seguido de Fase 4 (PWA + Web Push)** *(o en paralelo si querés arreglar ya el celular)*: Es súper acotada (~200 líneas entre Go y `sw.js`) y te devuelve el control desde el teléfono sin `ntfy` ni USB.
3. **Luego Fase 2 (`tofu mem` + Mailbox + `tofu tasks`):** El salto cualitativo de arquitectura que realmente ahorra tokens y logra paralelismo real.
4. **Finalmente Fase 3 (Modo Factory Nocturno):** Se apoya directo sobre Fase 2 (`tofu tasks` + Verification Gate) y te desbloquea el modo "mientras duermo" seguro.
