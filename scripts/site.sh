#!/usr/bin/env bash
# Assemble the landing page into build/site/: the files of site/ plus the
# app's screenshots and logo from docs/, so README and website share them.
# Used by `task site` and .github/workflows/pages.yml.
set -euo pipefail
cd "$(dirname "$0")/.."

out=build/site
rm -rf "$out"
mkdir -p "$out/screenshots"
cp -R site/. "$out/"
cp docs/screenshots/*.png "$out/screenshots/"
cp docs/logo.png "$out/logo.png"
echo "landing page in $out"
