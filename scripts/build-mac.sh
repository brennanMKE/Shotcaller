#!/bin/sh
# Builds build/bin/Shotcaller.app, for Apple Silicon. macOS allows the
# microphone only for an app bundle.
#
#   scripts/build-mac.sh       the app, for this Mac
#   scripts/build-mac.sh dmg   the app and a disk image, for other Macs
#
# SIGN_IDENTITY   certificate to sign with. The app alone is signed ad hoc (-)
#                 by default, so macOS may ask for the microphone again after a
#                 rebuild. A disk image uses "Developer ID Application".
# NOTARY_KEY, NOTARY_KEY_ID and NOTARY_ISSUER
#                 an App Store Connect key file and its two IDs. Only with
#                 these, or a profile, does the script send the disk image to
#                 Apple and staple the tickets.
# NOTARY_PROFILE  a notarytool keychain profile instead. It can't be read while
#                 the screen is locked.
#
# EARSHOT_PROGRAM and MOUTHPIECE_PROGRAM
#                 the servers' own programs for Apple Silicon, with which the app
#                 installs the speech servers on the Mac where it runs. A disk
#                 image gets the pinned releases (build/darwin/servers.txt) by
#                 default, and the app alone gets none.
set -eu
cd "$(dirname "$0")/.."
target=${1:-app}
# notarytool <command> <arguments>, with the login
notarytool() {
  if [ -n "${NOTARY_PROFILE:-}" ]; then
    xcrun notarytool "$@" --keychain-profile "$NOTARY_PROFILE"
  else
    xcrun notarytool "$@" --key "$NOTARY_KEY" --key-id "$NOTARY_KEY_ID" --issuer "$NOTARY_ISSUER"
  fi
}
notary=${NOTARY_PROFILE:-}${NOTARY_KEY:-}
case $target in
  app) identity=${SIGN_IDENTITY:--} ;;
  dmg) identity=${SIGN_IDENTITY:-Developer ID Application} ;;
  *) echo "usage: scripts/build-mac.sh [dmg]" >&2; exit 2 ;;
esac
if [ -n "$notary" ]; then
  if [ "$target" != dmg ] || [ "$identity" = - ]; then
    echo "notarizing needs \"dmg\" and a Developer ID certificate" >&2
    exit 2
  fi
  if [ -z "${NOTARY_PROFILE:-}" ] && { [ ! -r "$NOTARY_KEY" ] || [ -z "${NOTARY_KEY_ID:-}" ] || [ -z "${NOTARY_ISSUER:-}" ]; }; then
    echo "NOTARY_KEY must be a file that can be read, with NOTARY_KEY_ID and NOTARY_ISSUER" >&2
    exit 2
  fi
  notarytool history >/dev/null # fail before the build
fi

if [ "$target" = dmg ] && [ -z "${EARSHOT_PROGRAM:-}${MOUTHPIECE_PROGRAM:-}" ]; then
  rm -rf build/servers/earshot build/servers/mouthpiece # an earlier version's
  scripts/servers.sh build/servers
  if [ -e build/servers/earshot ] && [ -e build/servers/mouthpiece ]; then
    EARSHOT_PROGRAM=build/servers/earshot MOUTHPIECE_PROGRAM=build/servers/mouthpiece
  elif [ -n "$notary" ]; then
    echo "build/darwin/servers.txt must name both servers for a release" >&2
    exit 2
  fi
fi
version=$(cat internal/version/VERSION)
app=build/bin/Shotcaller.app
dmg=build/bin/Shotcaller-$version-arm64.dmg
rm -rf "$app"
[ "$target" = app ] || rm -f "$dmg" # so that a failure leaves no older one
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
cp build/darwin/Info.plist "$app/Contents/Info.plist"
plutil -insert CFBundleShortVersionString -string "$version" "$app/Contents/Info.plist"
plutil -insert CFBundleVersion -string "$version" "$app/Contents/Info.plist"
cp build/icon/Shotcaller.icns "$app/Contents/Resources/"
# Match LSMinimumSystemVersion in Info.plist.
export MACOSX_DEPLOYMENT_TARGET=13.0 CGO_CFLAGS="-O2 -g -mmacosx-version-min=13.0" CGO_LDFLAGS="-mmacosx-version-min=13.0"
export GOOS=darwin GOARCH=arm64 CGO_ENABLED=1
go build -trimpath -tags production -o "$app/Contents/MacOS/Shotcaller" .
go build -trimpath -o "$app/Contents/MacOS/shotcaller-runner" ./cmd/shotcaller-runner
if [ -n "${EARSHOT_PROGRAM:-}" ] && [ -n "${MOUTHPIECE_PROGRAM:-}" ]; then
  for file in "$EARSHOT_PROGRAM" "$MOUTHPIECE_PROGRAM"; do
    [ "$(lipo -archs "$file")" = arm64 ] || { echo "$file is not a program for Apple Silicon" >&2; exit 2; }
  done
  install -m 755 "$EARSHOT_PROGRAM" "$app/Contents/MacOS/earshot"
  install -m 755 "$MOUTHPIECE_PROGRAM" "$app/Contents/MacOS/mouthpiece"
else
  echo "Without the speech servers' programs, so this app can't install them."
fi
chmod -R u=rwX,go=rX "$app" # for every account on the Mac, whatever the umask here

# Always the hardened runtime, so that a build for this Mac behaves like a
# release. The runner needs no entitlements: the agent CLIs it starts have
# their own signatures, and Seatbelt needs none.
sign() {
  if [ "$identity" = - ]; then
    codesign --force --sign - "$@"
  else
    codesign --force --timestamp --sign "$identity" "$@"
  fi
}
sign --options runtime --identifier co.sstools.Shotcaller.runner "$app/Contents/MacOS/shotcaller-runner"
for server in earshot mouthpiece; do
  [ ! -e "$app/Contents/MacOS/$server" ] || sign --options runtime --identifier "co.sstools.Shotcaller.$server" "$app/Contents/MacOS/$server"
done
sign --options runtime --entitlements build/darwin/app.entitlements "$app"
codesign --verify --deep --strict "$app"
echo "$app"
[ "$target" = dmg ] || exit 0

# notarize <file to send> <what gets the ticket>
notarize() {
  result=$(mktemp)
  notarytool submit "$1" --wait --timeout 30m --output-format json > "$result" ||
    { cat "$result" >&2; exit 1; }
  if [ "$(plutil -extract status raw "$result")" != Accepted ]; then
    cat "$result" >&2
    notarytool log "$(plutil -extract id raw "$result")" >&2
    exit 1
  fi
  rm "$result"
  xcrun stapler staple "$2"
}

# The app gets its own ticket, so that it also opens without a network after it
# is copied out of the disk image.
if [ -n "$notary" ]; then
  ditto -c -k --keepParent "$app" build/bin/Shotcaller.zip
  notarize build/bin/Shotcaller.zip "$app"
  rm build/bin/Shotcaller.zip
fi

staging=$(mktemp -d)
trap 'rm -rf "$staging"' EXIT
chmod 755 "$staging"
ditto "$app" "$staging/Shotcaller.app"
ln -s /Applications "$staging/Applications"
hdiutil create -quiet -volname Shotcaller -srcfolder "$staging" -fs HFS+ -format UDZO -ov "$dmg"
sign "$dmg"
if [ -n "$notary" ]; then
  notarize "$dmg" "$dmg"
  spctl --assess --type execute --verbose "$app"
  spctl --assess --type open --context context:primary-signature --verbose "$dmg"
else
  echo "Not notarized: other Macs will block it."
fi
echo "$dmg"
