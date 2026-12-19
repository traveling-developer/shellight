#!/usr/bin/env bash
# Build a shellight release inside the devcontainer image: run the checks,
# build the ad hoc signed app with the version and put the release assets
# and notes into build/release/. Called by .github/workflows/release.yml;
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
zip="shellight-$version-darwin-arm64.zip"
rm -rf -- "$out"
mkdir -p "$out"

echo "==> $out/$zip"
# -y keeps symlinks as links; the zip holds shellight.app at its top level
(cd build/bin && zip -qry "$root/$out/$zip" shellight.app)
(cd "$out" && sha256sum "$zip" > "$zip.sha256")

echo "==> $out/notes.md"
{
  cat "$notes"
  cat <<'EOF'

## Install

shellight needs macOS 27 on Apple silicon and an installed and configured
`openshell` CLI.

1. Download the zip below, unzip it and move `shellight.app` to
   `/Applications`.
2. shellight is not notarized by Apple yet, so macOS blocks the first start.
   Open it once, close the warning, then allow it under
   System Settings → Privacy & Security → "Open Anyway". Or run:

   ```sh
   xattr -d com.apple.quarantine /Applications/shellight.app
   ```
EOF
} > "$out/notes.md"

echo "==> done: $(cat "$out/$zip.sha256")"
