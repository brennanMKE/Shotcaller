#!/bin/sh
# Makes the icon files in build/icon from icon.svg. They are committed, so run
# this only after changing the drawing. Needs a Mac with rsvg-convert (librsvg).
set -eu
cd "$(dirname "$0")/../build/icon"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

mkdir "$tmp/Shotcaller.iconset"
for size in 16 32 128 256 512; do
  rsvg-convert -w "$size" icon.svg -o "$tmp/Shotcaller.iconset/icon_${size}x${size}.png"
  rsvg-convert -w "$((size * 2))" icon.svg -o "$tmp/Shotcaller.iconset/icon_${size}x${size}@2x.png"
done
iconutil --convert icns "$tmp/Shotcaller.iconset" --output Shotcaller.icns

# Windows and Linux icons have no margin.
sed 's/viewBox="0 0 1024 1024"/viewBox="84 84 856 856"/' icon.svg > "$tmp/full.svg"
rsvg-convert -w 256 "$tmp/full.svg" -o shotcaller.png
sizes="16 24 32 48 64 256"
for size in $sizes; do rsvg-convert -w "$size" "$tmp/full.svg" -o "$tmp/$size.png"; done
# shellcheck disable=SC2086 # one argument for each size
# An .ico file is a table of sizes, followed by the PNG files.
python3 - "$tmp" $sizes > shotcaller.ico <<'PY'
import struct, sys
folder, sizes = sys.argv[1], [int(s) for s in sys.argv[2:]]
images = [open(f"{folder}/{s}.png", "rb").read() for s in sizes]
head, offset = struct.pack("<HHH", 0, 1, len(sizes)), 6 + 16 * len(sizes)
for size, image in zip(sizes, images):
    head += struct.pack("<BBBBHHII", size % 256, size % 256, 0, 0, 1, 32, len(image), offset)
    offset += len(image)
sys.stdout.buffer.write(head + b"".join(images))
PY
