#!/bin/sh
# Builds build/bin/shotcaller_VERSION_ARCH.deb on Ubuntu 24.04, for the same
# release. Needs Go, dpkg-dev, libgtk-4-dev and libwebkitgtk-6.0-dev.
set -eu
umask 022
cd "$(dirname "$0")/.."
version=$(cat internal/version/VERSION)
arch=$(dpkg --print-architecture)
deb=build/bin/shotcaller_${version}_$arch.deb
root=$(mktemp -d)
trap 'rm -rf "$root"' EXIT
pkg=$root/pkg
lib=$pkg/usr/lib/shotcaller

# The app looks for the runner beside itself, and follows links to find itself.
mkdir -p "$lib" "$pkg/usr/bin" "$pkg/DEBIAN" "$pkg/etc/apparmor.d" \
  "$pkg/usr/share/applications" "$pkg/usr/share/icons/hicolor/256x256/apps" \
  "$pkg/usr/share/icons/hicolor/512x512/apps" build/bin
go build -trimpath -tags production -o "$lib/shotcaller" .
go build -trimpath -o "$lib/shotcaller-runner" ./cmd/shotcaller-runner
ln -s ../lib/shotcaller/shotcaller ../lib/shotcaller/shotcaller-runner "$pkg/usr/bin/"
install -m 644 build/linux/shotcaller.desktop "$pkg/usr/share/applications/shotcaller.desktop"
install -m 644 build/icon/shotcaller.png "$pkg/usr/share/icons/hicolor/256x256/apps/shotcaller.png"
install -m 644 build/icon/shotcaller-512.png "$pkg/usr/share/icons/hicolor/512x512/apps/shotcaller.png"
install -m 644 build/linux/apparmor "$pkg/etc/apparmor.d/shotcaller"
install -m 755 build/linux/postinst build/linux/prerm "$pkg/DEBIAN/"
echo /etc/apparmor.d/shotcaller > "$pkg/DEBIAN/conffiles"

# Libraries the programs are linked with, at the versions they need.
# dpkg-shlibdeps insists on a source package around it.
mkdir "$root/debian"
printf 'Source: shotcaller\n\nPackage: shotcaller\nArchitecture: any\n' > "$root/debian/control"
libraries=$(cd "$root" && dpkg-shlibdeps -O -e"$lib/shotcaller" -e"$lib/shotcaller-runner" |
  sed -n 's/^shlibs:Depends=//p')
[ -n "$libraries" ]

# GStreamer's plugins are loaded by WebKit, so they are not found above.
cat > "$pkg/DEBIAN/control" <<CONTROL
Package: shotcaller
Version: $version
Architecture: $arch
Maintainer: Brennan Stehling <brennanMKE@users.noreply.github.com>
Section: utils
Priority: optional
Homepage: https://github.com/brennanMKE/Shotcaller
Installed-Size: $(du -sk "$pkg/usr" | cut -f1)
Depends: $libraries, bubblewrap, gstreamer1.0-plugins-base, gstreamer1.0-plugins-good, gstreamer1.0-plugins-bad, gstreamer1.0-pulseaudio
Recommends: pipewire-pulse | pulseaudio
Description: Talk to your agents
 Shotcaller listens, sends your request to an agent on one of your computers,
 and speaks the answer. This package has the app and the runner.
CONTROL
dpkg-deb --root-owner-group --build "$pkg" "$deb"
