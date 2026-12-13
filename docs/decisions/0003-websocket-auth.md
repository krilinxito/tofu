# 0003: Bearer token on WebSocket upgrades

- **Status:** Accepted
- **Date:** 2026-12-13

## Context

DESIGN §12 S2 requires the bearer token on every non-internal request, including WebSocket endpoints
(`/sessions/{s}/pty`, later `/events`). Browsers can't set `Authorization` on a `new WebSocket(...)` request.

Options:
- query string `?token=`: leaks into logs, history and `Referer`;
- cookie: needs a login flow, and cookies make CSRF a concern;
- a short-lived ticket from a REST call: an extra round trip and more server state;
- the `Sec-WebSocket-Protocol` header: browsers *can* set it.

## Decision

Clients offer two subprotocols: `tofu` and `tofu.token.<token>`. The auth middleware reads the token from the second
one, and only on requests with `Upgrade: websocket`. The server always selects `tofu`, so the token is never echoed
back. Non-browser clients may send `Authorization: Bearer` instead.

`websocket.Accept` keeps its default same-origin check, so a page on another origin can't open the PTY even if it got
hold of a token. The Tauri app (Phase 7) will need its origin added to `OriginPatterns`.

## Consequences

- No token in URLs or logs. One code path for REST and WS auth.
- Tests cover a wrong token (401), a cross-origin request (403) and the server never echoing the token subprotocol.
