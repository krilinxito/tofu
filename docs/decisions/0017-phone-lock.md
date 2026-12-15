# 0017: The Android app keeps its tokens behind the fingerprint or PIN

- **Status:** Accepted
- **Date:** 2026-12-15

## Context

The Android app kept the paired devices, tokens included, in the WebView's `localStorage`, and opened without asking anything. Anyone holding
the unlocked phone controlled every paired computer. The manifest didn't set `allowBackup`, which defaults to `true`, so the tokens could also
end up in a cloud backup or on a new phone. A security review of 0.12.1 found both.

## Decision

- **The vault.** On Android the paired devices live in a file in `noBackupFilesDir`, encrypted (AES-GCM) with a fresh key on each save; that key is
  wrapped with an RSA key pair in Android Keystore whose private half needs the user's authentication (`Vault.kt`). Saving uses the public half,
  outside Keystore, so pairing or a device's new name never asks for anything; reading asks every time.
- **Fingerprint or PIN, by Android version.** Android 11+ (API 30): the key needs `AUTH_BIOMETRIC_STRONG | AUTH_DEVICE_CREDENTIAL` on every use,
  and BiometricPrompt carries the cipher (CryptoObject) with the same two. Before (API 24 to 29) a key can't take "fingerprint or PIN" per use,
  and androidx can't combine a CryptoObject with the PIN, so the key opens for 15 seconds after any unlock and the prompt allows any biometric
  or the PIN. If a weak biometric (most face unlocks) passes the prompt but doesn't open the key, Android's own PIN screen is shown.
- **Locked means empty.** At start, and when the app comes back after 2 minutes in the background, the page holds no device: the list is empty,
  every WebSocket is closed (`/events` by the store, `/pty` because nothing is mounted) and only the lock screen is shown. Agents are not touched.
  The tokens come back only from the vault, so the lock is not just a curtain. With nothing paired there is nothing to unlock and no prompt.
- **The pairing code** in Settings is shown, and its link copied, only after another fingerprint or PIN.
- **No screen lock:** nothing is stored; the app says to set one. **Key lost** (screen lock removed, or on Android 11+ a fingerprint added):
  the vault is deleted and the app asks to pair again, once; there is nothing left to unlock, so it can't loop.
- **Moving from `localStorage`.** Devices an older version left there are encrypted into the vault first (no prompt needed), then unlocked;
  they leave `localStorage` only once they were read back from the vault. Cancelling the prompt halfway loses nothing: next time it goes on.
- **No backups:** `allowBackup="false"`, plus `fullBackupContent` (Android 6 to 11) and `dataExtractionRules` (12+, cloud and device transfer)
  that exclude every domain. **`FLAG_SECURE`** on the window: no screenshots, recordings or Recents previews of Tofu.
- **Notifications** are shown by the app's own code (`Push.kt`) and need no token, so they arrive while locked. Tapping one unlocks first and
  then opens the session.
- Desktop and browsers are unchanged: they keep the devices in `localStorage` (S4).

## Consequences

- The user can't take screenshots inside Tofu on the phone.
- A new fingerprint (Android 11+) or removing the screen lock means pairing the phone again.
- The new `androidx.biometric` dependency adds the `USE_BIOMETRIC` and `USE_FINGERPRINT` permissions.

## Alternatives

- **EncryptedSharedPreferences (Jetpack Security):** deprecated, and its keys don't require authentication, so it wouldn't make the lock real.
- **An AES key with a time window on every version:** simpler, but on Android 11+ any recent unlock of the phone would open it without a prompt
  in Tofu. Per-use authentication is stricter where available.
- **Lock only the UI:** the tokens would stay readable in the page; rejected.
