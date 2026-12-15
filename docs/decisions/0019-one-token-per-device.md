# 0019: One token per paired device, from a one-time code

- **Status:** Accepted
- **Date:** 2026-12-15

## Context

Until 0.13, every client had the same token: the one in the daemon's token file. Pairing showed it in the link and QR code
(`#pair=<token>`), so every phone, browser and computer paired with a daemon held its master key. A lost phone could be cut off only by
rotating that token, which cut off every other device too. A copied link stayed valid for as long as the token did.

## Decision

- **Each paired device gets its own token.** It is 256 random bits; the daemon keeps only its SHA-256 hash, in a `devices` table
  (`id, name, token_hash, created, last_used`), and looks requests up in memory. `last_used` is written at most once a minute. Tokens don't
  expire: the user revokes them.
- **Pairing uses a one-time code.** Settings → Pair another device and `tofu pair` ask the daemon for a code (`POST /pair/codes`, any paired
  client may). The link is `https://pc.<tailnet>.ts.net/#code=<code>&name=<device>`, still in the fragment. A code is 128 random bits, kept
  hashed in memory only (a restart ends it), works for 5 minutes and is gone on its first use, right or wrong. The new device sends it to
  `POST /pair/redeem {code, name}`, which takes no token and answers `{token, device, name}` with `Cache-Control: no-store`. Redeeming runs
  behind S3: from afar only the owner's Tailscale login; from this computer too, so a browser here can be paired. After 10 wrong codes in a
  minute it answers 429 for the rest of that minute, and it refuses pages from origins that CORS doesn't allow, so another site can't use
  the attempts up.
- **The token file is this computer's own.** The CLI and the desktop app (`tofu start --json`) use it, and it works only for requests that
  did not come through a proxy. From afar it gets 401 with code `pair_again`, so a device paired the old way knows to pair again.
- **Revoking a device** (`DELETE /devices/{id}`, `self` for the asking device, `tofu devices revoke <id>`) ends its token at once; its open
  WebSockets close within the 2 s recheck (ADR 0018), its file links stop working, and the phones it registered for notifications are
  forgotten (`phones.paired_device`). No other device is affected. Forgetting a computer in Settings revokes this device's token there.
  `GET /devices` lists `{id, name, created, last_used, current}`, never a token or hash; `PATCH /devices/{id} {name}` renames.
- **File links** remember the token that made them and check it again, the same way, on every use: one made with the token file works
  only on this computer.

## Migration

None automatic: every device pairs again. Exchanging the old shared token for a device token would let anyone who copied it get one of their
own. Devices paired the old way see "Paired the old way: pair this device again" on their computers' rows; `#pair=` links still parse, for a
browser on the same computer.

## Alternatives

- **Codes that last longer, or a code typed by hand:** shorter codes need stricter rate limits, and a longer life is a longer window for a
  copied screenshot. The QR code and link make 128 bits as easy as 32.
- **Expiring device tokens:** the user chose not to; revoking from any paired device covers a lost one, and a token that expired would leave a
  phone locked out while away from the computer.
- **Only the computer itself may make codes:** every paired device is the owner's, on the owner's tailnet, and a phone that pairs a laptop is
  a normal case.
