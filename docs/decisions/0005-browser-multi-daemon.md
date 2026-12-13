# 0005: Browser talks to every daemon directly

- **Status:** Accepted
- **Date:** 2026-12-13

## Context

The user wants to choose which device a session runs on (PC, laptop, …) from any client, including the phone's browser,
already in Phase 2. Each device runs its own daemon (§5.1 peer model), and v0.4 only planned a multi-daemon client
for the Tauri app (Phase 7).

Options:
1. **The browser calls each daemon directly** (`https://<device>.<tailnet>.ts.net`). This needs CORS on the daemon.
2. **The serving daemon proxies to the others.** No CORS, but daemons would hold each other's tokens and the proxy
   would be a single point of failure. That goes against "no device is always on" (A5).

## Decision

Option 1.
- The web app keeps `{name, url, token}` per paired daemon in local storage. The daemon that served the page is added
  automatically (same origin); others are added by pairing link.
- Daemons answer CORS for their own origin, `https://*.ts.net`, loopback (dev server), and `config.cors_origins`.
  Preflights are answered before auth. No cookies, so `Access-Control-Allow-Credentials` is never sent.
- WebSocket upgrades accept the same origins (`OriginPatterns`).
- The pairing link puts the token in the URL **fragment** (`#pair=`), which browsers never send to servers.

## Consequences

- Every daemon stays independent: if the PC is off, the laptop's sessions still work from the phone.
- A malicious page on another `*.ts.net` host could call the API only if it also had the token. That's the same trust
  boundary as before.
- Remote requests still pass S3 (Tailscale login must match `owner_login`).
