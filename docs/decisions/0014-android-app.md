# 0014: The Android app pairs by QR code and gets notifications by UnifiedPush, encrypted for the phone

- **Status:** Accepted (Phase 10; tried on the user's Redmi Note 8, Android 11, MIUI, over Tailscale)
- **Date:** 2026-12-15

## Context

Phase 10 puts the web client in a Tauri Android app, and replaces the ntfy app's notifications (its name, its icon, the text ntfy.sh can
read) with Tofu's own (ADR 0009 said so). A phone app can't keep a connection to each daemon open: Android, and MIUI more so, stops
background work, and a permanent "Tofu is connected" notification was the alternative. The user already had ntfy on the phone, and it
delivered reliably.

Checked on the phone and in the libraries (2026-12-15):

- UnifiedPush: an app asks a *distributor* (here the ntfy app) for an endpoint, `https://ntfy.sh/up…?up=1`. A server POSTs to it; the
  distributor wakes the app with the body. Android connector 3.3.6 (Maven Central) makes keys and decrypts RFC 8291 messages
  (`aes128gcm`) itself; `PushMessage.decrypted` says whether it was encrypted for the app. ntfy.sh asks for no VAPID key.
- MIUI blocks a closed app from being woken (`process is not permitted to auto start`): ntfy, Tofu and Tailscale need *Autostart* and no
  battery restrictions. Android's *Private DNS* stops MagicDNS names (`*.ts.net`) from resolving; it must be off.
- The Android WebView's origin is `http://tauri.localhost`, already allowed by CORS (S10). Tauri blocks plugin events unless the plugin
  allows `register_listener`.

## Decision (the user chose UnifiedPush through the ntfy app)

- **One app for desktop and phone:** `app/src-tauri/src/lib.rs` is shared; `desktop.rs` (tray, own daemon, Windows notifications,
  autostart) only on the desktop; `phone.rs` registers a small Kotlin plugin, `TofuPlugin.kt`, only on Android. The Android project lives
  in `app/src-tauri/gen/android` and is kept in the repo. `scripts/build-apk.sh` builds one APK for 64- and 32-bit ARM.
- **Pairing:** the phone scans the QR code from Settings → Pair another device with the camera (Tauri's barcode scanner plugin), or the link
  is pasted. The `tofu://pair` link of S4 isn't needed and isn't made.
- **Notifications:** turned on per phone in Settings → This phone. The app registers with the distributor and gives every paired daemon its
  endpoint and keys (`POST /phones`); each daemon keeps them in a `phones` table. The same decisions as ADR 0009 (who, when, at most one a
  minute, quiet while the user is there) now also go to each phone, **encrypted for it** (RFC 8291, Go standard library, checked against
  the RFC's example). Because only the phone can read them, they name the session, its project and device. The phone shows them as Tofu,
  with the cat's face for what happened; a tap opens the session; they are taken away like ntfy's.
- An endpoint that answers 404 or 410 is forgotten. Daemons list phones by an id made from the endpoint, never the endpoint itself (a secret,
  like a topic).
- **R8 is off** in release builds: it broke ML Kit inside the barcode scanner (the app closed when reading the code). The APK is 24 MB.
- **Release key:** `%USERPROFILE%\.android\tofu-release.jks`, outside the repo; `keystore.properties` (git-ignored) points to it. Losing it
  means uninstalling the app to update it.

## Alternatives

- The app's own connection to each daemon over Tailscale: nothing leaves the tailnet, but it needs a permanent notification and MIUI kills it.
- Firebase Cloud Messaging: needs Google's servers, a Firebase project, and Google Play services.
- Keep the ntfy app's notifications: works today, but ntfy.sh reads them, and they look like ntfy's.

## Consequences

- The ntfy app stays installed and shows its own "Listening for incoming notifications"; the user can hide that one category.
- ntfy.sh sees when a phone is told something, not what.
- The barcode scanner uses Google's ML Kit, which sends anonymous usage statistics to Google (`firebaselogging.googleapis.com`), not the
  code's content.
- The ntfy topic notifications (ADR 0009) still exist for phones without the app or for a browser; on the phone the app says they aren't needed.
