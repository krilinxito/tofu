#!/usr/bin/env bash
# Builds the Android app (ADR 0014): one APK for 64-bit and 32-bit ARM phones.
# Needs Rust with the Android targets, the Android SDK and NDK, and JDK 17.
# Signed when app/src-tauri/gen/android/keystore.properties says with what.
set -euo pipefail
cd "$(dirname "$0")/.."

if [[ -z "${NDK_HOME:-}" && -n "${ANDROID_HOME:-}" ]]; then
  NDK_HOME="$(ls -d "$ANDROID_HOME"/ndk/* | sort -V | tail -1)"
  export NDK_HOME
fi

(cd web && pnpm install --frozen-lockfile && pnpm build)
(cd app && pnpm install --frozen-lockfile && pnpm tauri android build --apk --target aarch64 --target armv7 "$@")
ls -1 app/src-tauri/gen/android/app/build/outputs/apk/*/release/*.apk
