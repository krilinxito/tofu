# 0020: The Android app offers its updates from the GitHub releases

- **Status:** Accepted
- **Date:** 2026-12-15

## Context

The desktop app updates itself from the GitHub releases (ADR 0015). The Android app had no way to learn of a new version: each one was installed
by hand over USB, and releases didn't even carry the APK. Tauri's updater exists only for desktop.

## Decision

- **Releases carry the APK.** `scripts/release.sh` also runs `scripts/build-apk.sh` and uploads `Tofu_<version>_android.apk`, only if `apksigner`
  says it is signed and `aapt` says it is that version.
- **The phone looks and the user downloads.** 15 s after the app opens and every 6 hours (and on **Check now** in Settings → This phone), the
  Android plugin reads one fixed address, `https://api.github.com/repos/krilinxito/tofu/releases/latest` (no redirects, at most 1 MB, no
  data about the user sent). The page decides (`web/src/lib/update.ts`): a newer plain `x.y.z` version, not a draft or pre-release, with an asset
  named exactly `Tofu_<version>_android.apk` among this repository's release downloads. A toast says so once per version, and **Download** opens
  it in the browser, which hands it to Android's installer.
- **Android checks the signature.** An APK installs over the app only if it is signed with the same key, so a release that someone else uploaded
  can't replace the app, and the update keeps its data (the paired devices and the vault's key).
- **No new permission.** The browser asks, once, to be allowed to install apps; Tofu never installs anything itself. The plugin opens only URLs
  under `https://github.com/krilinxito/tofu/releases/download/` ending in `.apk`.
- The fetch happens in the plugin, not in the page, so the app's CSP (shared with the desktop) doesn't widen.

## Alternatives

- **Installing from inside the app** (download, then `PackageInstaller`): one tap less, but it needs `REQUEST_INSTALL_PACKAGES`, a sensitive
  permission the security review asked not to add.
- **Obtainium or another store:** no code, but one more app to install and trust; it still needs the APK in the releases, which this adds.
