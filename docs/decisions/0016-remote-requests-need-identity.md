# 0016: Remote requests need the owner's Tailscale identity

- **Status:** Accepted
- **Date:** 2026-12-15

## Context

S3 says every remote request must come from the owner. `OwnerOnly` compared the login only when `Tailscale-User-Login` was present and let
everything else through with the token alone. `tailscale serve` sets no identity headers for tagged devices, and Funnel requests (from the
internet) carry none either, so from those the token was enough. A security review of 0.12.1 found the gap.

## Decision

- **A request is remote when it came through a proxy:** it carries `Forwarded`, an `X-Forwarded-*` header or any `Tailscale-*` header. The
  daemon binds `127.0.0.1` (S1), so `tailscale serve` connects from loopback and the headers are what tell the two apart. `auth.Proxied` is the
  one place that decides this; `/internal/*` (S7) uses it too and additionally refuses `Origin`, which `/api/` must accept from local pages.
- **A remote request without `Tailscale-User-Login` is refused with 403**, before the token is looked at. One with another user's login is
  refused as before.
- **The owner without a token still gets 401**, in the daemon's own words: `GET /peers` (S16) asks other devices without a token and
  recognizes Tofu by that answer.
- File links (`/api/v1/open/`, S15) go through the same check.

## Consequences

- Tagged devices and Funnel can't reach the API or file links even with the token. That is intended: Tofu is for the owner's own devices.
- A local process could add a `Tailscale-*` header to its own request; that only makes the daemon stricter with it.

## Alternatives

- **Treat any non-loopback address as remote:** the daemon never sees one (S1), so the headers are the only signal.
- **Ask Tailscale's local API who is connecting (`whois`):** more exact, but needs the client's address, which serve hides behind loopback.
