#!/usr/bin/env python3
"""Makes the icon files in build/icon. They are committed, so run this only
after changing a drawing. Needs a Mac (iconutil) and Pillow.

icon.png is the drawing, with the margin that macOS wants. small-32.png and
small-16.png are simpler drawings for those sizes: whole squares, which get
their round corners here."""
import io
import struct
import subprocess
import tempfile
from pathlib import Path

from PIL import Image, ImageDraw

here = Path(__file__).parent.parent / "build/icon"
large = Image.open(here / "icon.png").convert("RGBA")


def small(size, margin):
    """A small drawing on its tile. margin is its part of 1024."""
    master = Image.open(here / ("small-16.png" if size <= 20 else "small-32.png")).convert("RGBA")
    side = 1024 - 2 * margin
    mask = Image.new("L", (1024, 1024))
    ImageDraw.Draw(mask).rounded_rectangle((margin, margin, 1023 - margin, 1023 - margin), side * 186 // 824, fill=255)
    tile = Image.new("RGBA", (1024, 1024))
    tile.paste(master.resize((side, side), Image.LANCZOS), (margin, margin))
    tile.putalpha(mask)
    return tile.resize((size, size), Image.LANCZOS)


def mac(size):
    return small(size, 100) if size <= 32 else large.resize((size, size), Image.LANCZOS)


def full(size):
    """Windows and Linux icons have no margin."""
    return small(size, 16) if size <= 32 else large.crop((84, 84, 940, 940)).resize((size, size), Image.LANCZOS)


with tempfile.TemporaryDirectory() as tmp:
    folder = Path(tmp) / "Shotcaller.iconset"
    folder.mkdir()
    for size in (16, 32, 128, 256, 512):
        mac(size).save(folder / f"icon_{size}x{size}.png")
        mac(size * 2).save(folder / f"icon_{size}x{size}@2x.png")
    subprocess.run(["iconutil", "--convert", "icns", folder, "--output", here / "Shotcaller.icns"], check=True)

full(256).save(here / "shotcaller.png")
full(512).save(here / "shotcaller-512.png")

# An .ico file is a table of sizes, followed by the PNG files.
sizes = (16, 24, 32, 48, 64, 256)
images = []
for size in sizes:
    data = io.BytesIO()
    full(size).save(data, "PNG")
    images.append(data.getvalue())
table, offset = struct.pack("<HHH", 0, 1, len(sizes)), 6 + 16 * len(sizes)
for size, image in zip(sizes, images):
    table += struct.pack("<BBBBHHII", size % 256, size % 256, 0, 0, 1, 32, len(image), offset)
    offset += len(image)
(here / "shotcaller.ico").write_bytes(table + b"".join(images))
