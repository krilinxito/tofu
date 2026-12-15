#!/usr/bin/env bash
# Publishes the app's version (tauri.conf.json) as a GitHub release: the
# desktop installer, which installed desktop apps find and install from
# Settings (ADR 0015), and the Android APK, which the phone app offers to
# download (ADR 0020).
# Needs gh signed in, the signing key in ~/.tauri/tofu.key, and the Android
# build (scripts/build-apk.sh) signed through keystore.properties.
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
scripts/build-apk.sh

dir=app/src-tauri/target/release/bundle/nsis
exe="Tofu_${version}_x64-setup.exe"
[[ -f "$dir/$exe.sig" ]] || { echo "the build left no signature ($dir/$exe.sig)" >&2; exit 1; }

# The phone installs an update only if it is signed like the app it has, so
# an unsigned APK is never published.
built=app/src-tauri/gen/android/app/build/outputs/apk/universal/release/app-universal-release.apk
[[ -f "$built" ]] || { echo "no signed APK ($built): is keystore.properties there?" >&2; exit 1; }
tools="$(ls -d "${ANDROID_HOME:?set ANDROID_HOME}"/build-tools/* | sort -V | tail -1)"
apksigner="$tools/apksigner"; [[ -f "$apksigner" ]] || apksigner="$tools/apksigner.bat"
aapt="$tools/aapt"; [[ -f "$aapt" ]] || aapt="$tools/aapt.exe"
"$apksigner" verify "$built" || { echo "the APK isn't signed" >&2; exit 1; }
"$aapt" dump badging "$built" | grep -q "versionName='$version'" || { echo "the APK isn't version $version" >&2; exit 1; }
apk="Tofu_${version}_android.apk"
cp "$built" "$dir/$apk"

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
  "$dir/$exe" "$dir/$exe.sig" "$dir/latest.json" "$dir/$apk"
echo "released $tag"
