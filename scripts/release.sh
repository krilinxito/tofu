#!/usr/bin/env bash
# Publishes the desktop app's version (tauri.conf.json) as a GitHub release,
# which installed apps find and install from Settings (ADR 0015).
# Needs gh signed in, and the signing key in ~/.tauri/tofu.key.
# Usage: scripts/release.sh ["what changed"]
set -euo pipefail
cd "$(dirname "$0")/.."

repo=krilinxito/tofu
version="$(sed -n 's/^  "version": "\(.*\)",$/\1/p' app/src-tauri/tauri.conf.json)"
tag="v$version"
notes="${1:-$(git log -1 --format=%s)}"

[[ -z "$(git status --porcelain)" ]] || { echo "commit your changes first" >&2; exit 1; }
[[ "$(git branch --show-current)" == main ]] || { echo "release from main" >&2; exit 1; }
[[ -f "${TOFU_SIGNING_KEY:-$HOME/.tauri/tofu.key}" ]] || { echo "no signing key (~/.tauri/tofu.key)" >&2; exit 1; }
if gh release view "$tag" --repo "$repo" >/dev/null 2>&1; then
  echo "$tag is already released: raise the version in tauri.conf.json, Cargo.toml" >&2
  exit 1
fi

scripts/build-app.sh

dir=app/src-tauri/target/release/bundle/nsis
exe="Tofu_${version}_x64-setup.exe"
[[ -f "$dir/$exe.sig" ]] || { echo "the build left no signature ($dir/$exe.sig)" >&2; exit 1; }

# What the updater reads: the newest version and where its signed installer is.
python -I - "$version" "$notes" "$(cat "$dir/$exe.sig")" \
  "https://github.com/$repo/releases/download/$tag/$exe" >"$dir/latest.json" <<'PY'
import json, sys, datetime
version, notes, sig, url = sys.argv[1:5]
print(json.dumps({
    "version": version,
    "notes": notes,
    "pub_date": datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
    "platforms": {"windows-x86_64": {"signature": sig, "url": url}},
}, indent=2))
PY

git push origin main
gh release create "$tag" --repo "$repo" --target main --title "Tofu $version" --notes "$notes" --latest \
  "$dir/$exe" "$dir/$exe.sig" "$dir/latest.json"
echo "released $tag"
