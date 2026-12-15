# 0018: Open connections follow the token, and the daemon's page has a CSP

- **Status:** Accepted
- **Date:** 2026-12-15

## Context

A security review of 0.12.1 found two gaps:

- The token was checked only when a connection opened. After `tofu token rotate`, a `/pty` or `/events` WebSocket that was already open
  stayed alive with the old token, so rotating didn't cut off a device that had it.
- The desktop app's page had a CSP (S9), but the same web app served by the daemon (to browsers and phones through `tailscale serve`) had none.

## Decision

- **Every WebSocket rechecks its token every 2 seconds** and, once it no longer works, closes with 1008 (policy violation) and ends its
  handler. `tofu token rotate` runs in another process and only changes the file; the token store notices because it reloads the file when its
  time changes, so the daemon needs no signal. A PTY bridge that ends stops only its attach client: the agent keeps running (rule 3).
- **The page the daemon serves has a CSP** like the desktop app's, without Tauri's own sources (`ipc:`, `http://ipc.localhost`) and with
  `frame-ancestors 'none'`, `form-action 'self'`. It may connect to this device's loopback, other daemons on the tailnet (`https://*.ts.net`,
  `wss://*.ts.net`) and `config.cors_origins`, whose entries are added only if they are plain http(s) origins, so a bad config can't add
  directives. It is set only on the page and its assets: file links and images keep their own `sandbox` policy (S13, S15).
- **Go** moves to the latest patch release (1.27.5 in `go.mod`, which also makes older toolchains fetch it). With 1.27.0, `govulncheck`
  found 17 standard-library vulnerabilities reachable from our code (`net/http`, HTTP/2, `crypto/tls`, `crypto/x509`, `encoding/json`,
  `net/textproto`, and `os.Root` following junctions on Windows); with 1.27.5 it finds none. `golang.org/x/crypto` goes to 0.62.0 (its known
  issues were not reachable).

## Alternatives

- **A signal from `tofu token rotate` to the daemon:** faster, but a token file changed any other way (by hand, a restore) would be missed.
- **One watcher for all connections instead of one per connection:** less work per socket, but a person has a handful of sockets open; the
  simpler form is enough. Phase 4 of the review (a token per device) can keep the same check.
