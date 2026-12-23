# ADR 0032: Visual Design Canvas & Live Co-Pilot ⇄ Factory Mode Switching

**Status:** Accepted  
**Date:** 2026-12-22

## Context
1. **Visual Web Design Inside Tofu (Solo & Squad):** Developers often pair coding agents (Claude Code, Antigravity `agy`, OpenCode, Codex) with local web dev servers (`localhost:5173`, `localhost:3000`, static HTML). Explaining visual layout/CSS changes in text burns tokens and forces slow back-and-forth screenshots. Existing open-source tools like Onlook tie tightly to React/Next AST rewriting, while lighter overlays (Agentation, React Grab, Stagewise) show that inspecting the live DOM + extracting dev-mode component locations (`__svelte_meta`, `__reactFiber._debugSource`, `__vueParentComponent`, `data-astro-source-file`) works across frameworks and slashes token spend.
2. **Mid-Session Co-Pilot ⇄ Factory Handoff:** Users commonly start interactively in Co-Pilot mode — sketching architecture, visually refining UI, and queuing tasks — and then want to hand that exact running session over to overnight Factory mode (with Sleep Safe 5h caps, Quiet Night, and Verify Gates) without terminating running agents or losing context, and return to Co-Pilot the next morning.

## Decision

### 1. Tofu Design Canvas (Local Preview Proxy + Sandboxed Visual Inspector)
- **Local-only preview proxy (`daemon/internal/api/preview.go`):**
  - `GET /api/v1/preview/targets?project=<id>` probes common local dev ports on `127.0.0.1` (120 ms timeout, skipping Tofu's own port) and discovers servable `.html` entry points inside the registered project root.
  - `POST /api/v1/preview/sessions` mints a short-lived (2 h, idle-extended) preview session bound to the caller's live bearer token (`auth.Presented(r)`), accepting strictly:
    - `mode: "port"` (`1..65535`, target hardcoded to `127.0.0.1:<port>` — never user-supplied host/IP, zero SSRF surface; self-loop blocked via `X-Tofu-Preview-Hop`).
    - `mode: "project"` (static HTML & sibling assets strictly resolved via `files.Resolve(root, rel)` + `!files.IsSecret`, complying with AGENTS.md Rule 5).
  - `/api/v1/p/{id}/{rest...}` reverse-proxies HTTP + WebSocket (HMR) to `127.0.0.1:<port>` (or serves project static assets), rewrites root-relative HTML/CSS/JS/Location paths under `/api/v1/p/{id}`, strips upstream framing headers (`X-Frame-Options` / `frame-ancestors`), applies Tofu's own `frame-ancestors` allowlist, and injects a tiny head shim + embedded vanilla JS visual inspector (`daemon/internal/api/inspector.js`, zero project dependencies).
- **Strict sandbox isolation (no token exposure):**
  - `DesignCanvas.svelte` mounts the preview inside `<iframe sandbox="allow-scripts allow-forms allow-modals allow-popups allow-downloads">` **without** `allow-same-origin`, so previewed pages run with an opaque `null` origin and can never access Tofu's `localStorage`, auth token, or `window.parent` DOM.
  - Parent ↔ iframe messaging uses `postMessage` authenticated with a per-session random `nonce` and `e.source === iframe.contentWindow`.
  - Tofu's UI CSP (`daemon/internal/api/cors.go` and `app/src-tauri/tauri.conf.json`) updates `frame-src` to allow only `'self'`, loopback daemons, `https://*.ts.net`, and configured `cors_origins`.
- **Zero-token Figma-style live tweaking & surgical agent handoff (`web/src/lib/components/DesignCanvas.svelte`, `designDiff.ts`):**
  - Available in **both Solo and Squad** sessions via the session header toolbar (and usable remotely over Tailscale!).
  - Responsive viewport presets (`Fill`, `1280px` Desktop, `768px` Tablet, `390px` Phone) with automatic Figma-style zoom-to-fit.
  - Modes: **Select** (hover/click with Figma handles, padding/margin guides, live inline double-click text editing, and Hobonichi Style/Layout property inspector), **Pin** (numbered *hanko* notes), and **Browse** (normal interaction).
  - **1-click `"Apply with <Agent>"`** generates a compact markdown diff (CSS selector + dev component `file:line` + changed CSS properties `before → after` + text diffs + user notes) and sends/queues it as an explicit user-initiated message — preserving Tofu's *"window, not a harness"* guarantee.

### 2. Live Co-Pilot ⇄ Factory Mode Switching
- `PATCH /api/v1/sessions/{s}` accepts an optional `factory` object alongside `title`, calling `Registry.SetFactory(ctx, ref, fc)`.
- Switching **Co-Pilot → Factory** updates `session.Factory` in place, tightens Sleep Safe 5h `StopPct` caps on all live non-shell agents and team blueprint members, activates Quiet Night notifications and Verify Gates immediately, and optionally lets the user send an editable handoff prompt (plus enable `claude_auto` on squads).
- Switching **Factory → Co-Pilot** (`{"factory": {"enabled": false}}`) clears `session.Factory` cleanly in place, restoring interactive notifications and removing the Factory banner while keeping every running agent, worktree, and transcript intact.

## Consequences
- Users can visually design and refine any web stack (React, Next.js, Svelte, Vue, Astro, Tailwind, or static HTML) right beside any Solo or Squad coding agent — locally or over Tailscale — without installing project plugins or burning tokens on visual exploration.
- Users can seamlessly transition a live session from interactive Co-Pilot setup to overnight Factory execution and back to Co-Pilot in the morning with zero context loss.
