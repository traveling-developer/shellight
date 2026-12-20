#!/usr/bin/env bash
# Build a shellight release inside the devcontainer image: run the checks,
# build the ad hoc signed app with the version, pack it into a DMG and put
# the release assets and notes into build/release/. Called by .github/workflows/release.yml;
# publishing is the workflow's job.
#
# Usage: scripts/release.sh X.Y.Z
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"

version="${1:-}"
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] ||
  { echo "usage: $0 X.Y.Z (got: '$version')" >&2; exit 1; }

notes="docs/releases/$version.md"
[[ -s "$notes" ]] || { echo "$notes missing or empty" >&2; exit 1; }

echo "==> task check"
task check

echo "==> task app (version $version)"
VERSION="$version" task app

out="build/release"
dmg="shellight-$version-darwin-arm64.dmg"
rm -rf -- "$out"
mkdir -p "$out"

scripts/dmg.sh "$out/$dmg"
(cd "$out" && sha256sum "$dmg" > "$dmg.sha256")

echo "==> $out/notes.md"
{
  cat "$notes"
  cat <<'EOF'

## Install

shellight needs macOS 27 on Apple silicon and an installed and configured
`openshell` CLI 0.1.12; it warns at start if another version is installed.
"Open shell" needs Ghostty 1.3 or later; the first time, macOS asks to let
shellight control Ghostty.

1. Download the DMG below, open it and drag `shellight.app` onto
   `Applications`.
2. shellight is not notarized by Apple yet, so macOS blocks the first start.
   Open it once, close the warning, then allow it under
   System Settings → Privacy & Security → "Open Anyway". Or run:

   ```sh
   xattr -d com.apple.quarantine /Applications/shellight.app
   ```
EOF
} > "$out/notes.md"

echo "==> done: $(cat "$out/$dmg.sha256")"
