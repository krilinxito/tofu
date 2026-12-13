#!/usr/bin/env bash
# Builds the web app, embeds it in the daemon and builds bin/tofu(.exe).
set -euo pipefail
cd "$(dirname "$0")/.."

(cd web && pnpm install --frozen-lockfile && pnpm build)

ui=daemon/internal/api/ui
find "$ui" -mindepth 1 ! -name .gitkeep -exec rm -rf {} +
cp -r web/dist/. "$ui/"

ext=""
[[ "$(go env GOOS)" == windows ]] && ext=.exe
(cd daemon && go build -o "bin/tofu$ext" ./cmd/tofu)
echo "built daemon/bin/tofu$ext with the web app embedded"
