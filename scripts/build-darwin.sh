#!/usr/bin/env bash
# Cross build shellight for darwin/arm64 inside the devcontainer and assemble
# build/bin/shellight.app.
#
# Env:
#   MACOS_SDK_PATH     SDK root (default /opt/macos-sdk)
#   MACOS_MIN_VERSION  minimum macOS version (default 27.0)
#   BUILD_ID           shown in the menu of a dev build (default: UTC timestamp)
#   VERSION            release version X.Y.Z, in the menu and Info.plist
#                      (default: dev; a dev build keeps 0.0.0 in Info.plist)
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"

export MACOS_SDK_PATH="${MACOS_SDK_PATH:-/opt/macos-sdk}"
export MACOS_MIN_VERSION="${MACOS_MIN_VERSION:-27.0}"

[[ -d "$MACOS_SDK_PATH/System/Library/Frameworks/AppKit.framework" ]] ||
  { echo "macOS SDK not found at $MACOS_SDK_PATH" >&2; exit 1; }

out="build/bin"
app="$out/shellight.app"
bin="$out/shellight-darwin-arm64"
mkdir -p "$out"

build_id="${BUILD_ID:-$(date -u +%Y%m%d-%H%M%S)}"
version="${VERSION:-dev}"
[[ "$version" == dev || "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] ||
  { echo "VERSION must be dev or X.Y.Z, got: $version" >&2; exit 1; }

echo "==> go build darwin/arm64 (min macOS $MACOS_MIN_VERSION, version $version, build $build_id)"
GOOS=darwin GOARCH=arm64 CGO_ENABLED=1 \
CC="$root/scripts/zcc-darwin-arm64" \
CGO_CFLAGS="-w" \
MACOSX_DEPLOYMENT_TARGET="$MACOS_MIN_VERSION" \
  go build -tags production -trimpath -buildvcs=false -ldflags="-s -w -X main.buildID=$build_id -X main.version=$version" \
    -o "$bin" ./cmd/shellight

echo "==> app icon"
go run ./cmd/appicon "$out/appicon.png"
wails3 generate icons -input "$out/appicon.png" -macfilename "$out/icon.icns" -windowsfilename "" >/dev/null

echo "==> bundle $app"
rm -rf -- "$app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
cp "$bin" "$app/Contents/MacOS/shellight"
cp build/darwin/Info.plist "$app/Contents/Info.plist"
if [[ "$version" != dev ]]; then
  # the <string> after each version key; the template keeps 0.0.0
  sed -i -E '/<key>(CFBundleVersion|CFBundleShortVersionString)<\/key>/{n;s|<string>[^<]*</string>|<string>'"$version"'</string>|}' \
    "$app/Contents/Info.plist"
  chmod 0644 "$app/Contents/Info.plist" # sed -i may leave 0600
  [[ "$(grep -c "<string>$version</string>" "$app/Contents/Info.plist")" == 2 ]] ||
    { echo "version not set in Info.plist" >&2; exit 1; }
fi
cp "$out/icon.icns" "$app/Contents/Resources/icon.icns"
printf 'APPL????' > "$app/Contents/PkgInfo"

echo "==> done: $app"
