# ADR 0034: Full Mobile PWA + AES-256-GCM App PIN Vault Lock

- **Status:** Accepted (v0.27.1)
- **Date:** 2026-12-23
- **Related:** ADR 0017 (Android biometric vault), ADR 0031 (Vanilla PWA & VAPID Web Push)

## Context

Since Tofu added automatic Vanilla Mobile PWA installation and RFC 8292 encrypted VAPID Web Push (ADR 0031), phones no longer need `ntfy` or APK sideloading — they run the latest Tofu UI straight from Chrome (Android) or Safari (iOS) over Tailscale.

Two gaps remained before making Tofu **Full PWA** on phones:
1. Advertising an **Android APK** download button prominently in the landing hero confused users into thinking sideloading was required, and building the Android APK added ~3 minutes to every desktop release.
2. Browser/PWA storage kept paired bearer tokens in plaintext `localStorage` (`tofu.devices`) without an app-level lock screen, whereas the legacy Android APK encrypted tokens behind Android Keystore + biometric/PIN (ADR 0017).

## Decision

1. **AES-256-GCM + PBKDF2 App PIN Vault for Browsers & Mobile PWAs (`web/src/lib/pinVault.ts`):**
   - Users can set a **4–8 digit numeric App PIN** in **Settings → App PIN lock** (and phones receive a gentle 1-tap banner after pairing via `PwaPrompt.svelte`).
   - Derives a non-extractable 256-bit `AES-GCM` key via Web Crypto `PBKDF2` (`SHA-256`, `210,000` iterations, random 16-byte salt + fresh 12-byte IV per save), encrypts the `Paired[]` device list into `tofu.pin_vault`, and **deletes plaintext `tofu.devices` from `localStorage`**.
   - While locked (`app.locked = { reason: 'pin', message: '' }`), zero tokens are held in memory, no sockets open, and only `<Lock />` mounts with a touch-friendly Hobonichi numeric keypad, progressive failure cooldown (after 5 wrong tries), and a confirmed *"Forgot PIN? Reset & pair again"* escape hatch.
   - Reuses `Relock` (`RELOCK_MS = 2 min`) on `visibilitychange` to automatically wipe the in-memory `CryptoKey`, close streams, and re-lock after 2 minutes in the background, plus a 1-tap manual Lock button in `Settings` and `Sidebar`.
   - Requires a secure context (`crypto.subtle` — always available on Tailscale Serve `https://*.ts.net` and `http://127.0.0.1`).
2. **Full-PWA Landing & Fast Releases:**
   - Remove the Android APK button from the landing hero (`site/index.html`) so mobile onboarding clearly routes through QR → Full PWA + VAPID Push + App PIN lock.
   - Default `scripts/release.sh` to fast Windows desktop + updater releases (`--with-apk` remains available as an explicit opt-in flag).

## Consequences
- **Positive:** Real at-rest encryption and auto-relock on both Android and iOS PWAs with zero APK sideloading; cleaner onboarding; ~75% faster release builds.
- **Trade-off:** Unlike hardware-backed OS biometric keystores, PIN strength depends on user PIN choice and PBKDF2 stretching + browser origin isolation (mitigated by 210k PBKDF2 iterations, Tailscale owner auth, and per-device revocable tokens).
