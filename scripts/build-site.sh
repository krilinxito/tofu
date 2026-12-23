#!/usr/bin/env bash
# Assembles the static Tofu landing & tutorial site into _site/ for GitHub Pages
# without duplicating binary assets in git.
set -euo pipefail
cd "$(dirname "$0")/.."

out="${1:-_site}"
rm -rf "$out"
mkdir -p "$out/assets/cats" "$out/assets/lounge" "$out/assets/screenshots"

cp -r site/. "$out/"
cp web/public/logo.png web/public/favicon.png "$out/assets/"
cp web/public/cats/*.webp "$out/assets/cats/"
cp web/public/lounge/*.webp "$out/assets/lounge/"
cp docs/screenshots/*.png "$out/assets/screenshots/"

touch "$out/.nojekyll"
echo "assembled site in $out/"
