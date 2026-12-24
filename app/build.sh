#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"
export GOTOOLCHAIN=local
export CGO_CFLAGS="-mmacosx-version-min=14.0"
export CGO_LDFLAGS="-mmacosx-version-min=14.0"
mkdir -p build dist
echo "· compiling…"
go build -trimpath -ldflags="-s -w" -o build/BarkMac .
APP=dist/BarkMac.app
rm -rf "$APP"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"
cp build/BarkMac "$APP/Contents/MacOS/BarkMac"
cp Info.plist "$APP/Contents/Info.plist"
if [ -f build/AppIcon.icns ]; then cp build/AppIcon.icns "$APP/Contents/Resources/AppIcon.icns"; fi
if [ -f AppIcon.png ]; then cp AppIcon.png "$APP/Contents/Resources/AppIcon.png"; fi
codesign --force --deep --sign - "$APP" >/dev/null 2>&1 || true
echo "· built $APP"
