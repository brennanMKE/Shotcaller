#!/bin/sh
# Builds build/bin/Shotcaller-VERSION-x64-setup.exe on any system with Go and
# makensis (NSIS 3). The app needs no C compiler for Windows.
set -eu
cd "$(dirname "$0")/.."
version=$(cat internal/version/VERSION)
files=build/bin/windows
mkdir -p "$files"

# The icon, manifest and version go into the program through a .syso file that
# go build picks up.
trap 'rm -f rsrc_windows_amd64.syso' EXIT
go run github.com/tc-hib/go-winres@v0.3.3 make --arch amd64 --in build/windows/winres.json \
  --product-version "$version.0" --file-version "$version.0"
export GOOS=windows GOARCH=amd64 CGO_ENABLED=0
go build -trimpath -tags production -ldflags "-H windowsgui" -o "$files/shotcaller.exe" .
go build -trimpath -o "$files/shotcaller-runner.exe" ./cmd/shotcaller-runner

# Microsoft's installer for the WebView2 runtime comes with Wails, so go.sum
# pins it.
wails=$(go list -m -f '{{.Dir}}' github.com/wailsapp/wails/v3)
cp -f "$wails/internal/commands/webview2/MicrosoftEdgeWebview2Setup.exe" "$files/"

makensis -V2 "-DVERSION=$version" "-DFILES=$PWD/$files" "-DICON=$PWD/build/icon/shotcaller.ico" \
  "-DOUTPUT=$PWD/build/bin/Shotcaller-$version-x64-setup.exe" build/windows/installer.nsi
