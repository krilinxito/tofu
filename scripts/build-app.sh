#!/usr/bin/env bash
# Builds the desktop app and its installer, with the daemon inside.
# Needs Rust, and on Windows Visual Studio's C++ build tools.
set -euo pipefail
cd "$(dirname "$0")/.."

(cd web && pnpm install --frozen-lockfile && pnpm build)

ui=daemon/internal/api/ui
find "$ui" -mindepth 1 -maxdepth 1 ! -name .gitkeep -exec rm -rf {} +
cp -r web/dist/. "$ui/"

version="$(sed -n 's/^  "version": "\(.*\)",$/\1/p' app/src-tauri/tauri.conf.json)"
triple="$(rustc --print host-tuple)"
ext=""
[[ "$(go env GOOS)" == windows ]] && ext=.exe
(cd daemon && go build -trimpath -ldflags "-s -w -X main.Version=$version" \
  -o "../app/src-tauri/binaries/tofu-$triple$ext" ./cmd/tofu)

# Updates are signed with a key kept off the repo (ADR 0015). Without it the
# installer is built the same, just without the update files.
key="${TOFU_SIGNING_KEY:-$HOME/.tauri/tofu.key}"
if [[ -f "$key" ]]; then
  export TAURI_SIGNING_PRIVATE_KEY="$(cat "$key")"
  export TAURI_SIGNING_PRIVATE_KEY_PASSWORD="${TAURI_SIGNING_PRIVATE_KEY_PASSWORD:-}"
else
  set -- --config '{"bundle":{"createUpdaterArtifacts":false}}' "$@"
fi

(cd app && pnpm install --frozen-lockfile && pnpm tauri build "$@")
