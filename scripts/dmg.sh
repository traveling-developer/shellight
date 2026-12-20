#!/usr/bin/env bash
# Pack build/bin/shellight.app into a compressed DMG (volume "shellight"
# with the app and a link to /Applications to drag it onto). Built without
# a Mac by the tools from the Dockerfile's dmg-tools stage: newfs_hfs
# formats an empty HFS+ image, hfsplus fills it, dmg compresses it (zlib).
#
# Usage: scripts/dmg.sh OUT.dmg
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
app="$root/build/bin/shellight.app"

out="${1:-}"
[[ -n "$out" ]] || { echo "usage: $0 OUT.dmg" >&2; exit 1; }
[[ -d "$app" ]] || { echo "$app missing, run: task app" >&2; exit 1; }

work="$(mktemp -d)"
trap 'rm -rf -- "$work"' EXIT

mkdir "$work/stage"
cp -a "$app" "$work/stage/"
# as Firefox's DMGs: readable for all, writable only for the owner
chmod -R a+rX,go-w "$work/stage"

# The image needs room for the app plus HFS+ metadata: a fifth more and
# 4 MiB; the free space compresses away. Apparent size: allocated blocks
# undercount on a compressing filesystem.
kib="$(du -sk --apparent-size "$work/stage" | cut -f1)"
mib=$((kib * 12 / 10 / 1024 + 4))
hfs="$work/shellight.hfs"
dd if=/dev/zero of="$hfs" bs=1M count="$mib" status=none
newfs_hfs -v shellight "$hfs" >/dev/null
hfsplus "$hfs" addall "$work/stage" >/dev/null
hfsplus "$hfs" symlink /Applications /Applications >/dev/null

# The binary must arrive whole and executable: hfsplus does not stop with
# an error on every failed write.
bin="$work/stage/shellight.app/Contents/MacOS/shellight"
want="100755 $(stat -c %s "$bin")"
got="$(hfsplus "$hfs" ls /shellight.app/Contents/MacOS |
  awk '$NF == "shellight" { print $1, $4 }')"
[[ "$got" == "$want" ]] || {
  echo "shellight in the image is '${got:-missing}', want '$want'" >&2
  exit 1
}

mkdir -p "$(dirname "$out")"
rm -f -- "$out"
dmg -c zlib build "$hfs" "$out" >/dev/null
echo "==> $out ($(du -h "$out" | cut -f1))"
