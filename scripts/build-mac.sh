#!/bin/sh
# Builds build/bin/Shotcaller.app. macOS allows the microphone only for an app
# bundle. The default signature is ad hoc, so macOS may ask for the microphone
# again after a rebuild. Set SIGN_IDENTITY to use a certificate instead.
set -eu
cd "$(dirname "$0")/.."
app=build/bin/Shotcaller.app
rm -rf "$app"
mkdir -p "$app/Contents/MacOS"
cp build/darwin/Info.plist "$app/Contents/Info.plist"
# Match LSMinimumSystemVersion in Info.plist.
export MACOSX_DEPLOYMENT_TARGET=13.0 CGO_CFLAGS="-O2 -g -mmacosx-version-min=13.0" CGO_LDFLAGS="-mmacosx-version-min=13.0"
go build -tags production -o "$app/Contents/MacOS/Shotcaller" .
go build -o "$app/Contents/MacOS/shotcaller-runner" ./cmd/shotcaller-runner
codesign --force --sign "${SIGN_IDENTITY:--}" "$app/Contents/MacOS/shotcaller-runner"
codesign --force --sign "${SIGN_IDENTITY:--}" "$app"
echo "$app"
