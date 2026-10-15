"""Regenerate feather's desktop icon from the in-app brand mark.

Source of truth is the brand SVG in internal/gui/assets/index.html
(a feather vane plus shaft on a dark tile). This script redraws that
geometry with Pillow so the exe, taskbar, Task Manager and window
chrome all share one icon without a toolchain dependency.

Outputs (repository-relative, run from the repo root):
  internal/gui/assets/icon.png   256px PNG, also used for the Wails
                                 window icon and the page favicon
  cmd/feather/icon.ico           multi-size ICO for the exe resource

The exe resource itself is compiled separately:
  windres -i feather.rc -o resource.syso -O coff   (from cmd/feather)
"""
from __future__ import annotations

import os
import sys

try:
    from PIL import Image, ImageDraw
except ImportError:
    sys.exit("Pillow is required: py -m pip install pillow")

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
PNG_PATH = os.path.join(ROOT, "internal", "gui", "assets", "icon.png")
ICO_PATH = os.path.join(ROOT, "cmd", "feather", "icon.ico")

SIZE = 1024
UNITS = 24.0
SCALE = SIZE / UNITS

TILE = (22, 23, 24, 255)      # --bg #161718
INK = (229, 231, 232, 255)    # --text #e5e7e8


def cubic(p0, c1, c2, p1, n=64):
    pts = []
    for i in range(n + 1):
        t = i / n
        mt = 1.0 - t
        x = mt**3 * p0[0] + 3 * mt * mt * t * c1[0] + 3 * mt * t * t * c2[0] + t**3 * p1[0]
        y = mt**3 * p0[1] + 3 * mt * mt * t * c1[1] + 3 * mt * t * t * c2[1] + t**3 * p1[1]
        pts.append((x * SCALE, y * SCALE))
    return pts


def cap(draw, center, width, fill):
    r = width / 2.0
    draw.ellipse([center[0] - r, center[1] - r, center[0] + r, center[1] + r], fill=fill)


def build(size=SIZE):
    img = Image.new("RGBA", (size, size), (0, 0, 0, 0))
    draw = ImageDraw.Draw(img)
    s = size / SIZE  # keep stroke weights proportional if resized directly

    # Dark tile so the glyph reads on light and dark taskbars alike.
    margin = 64 * s
    draw.rounded_rectangle(
        [margin, margin, size - margin, size - margin], radius=220 * s, fill=TILE
    )

    def unit(points):
        return [(x * s, y * s) for x, y in points]

    # Vane: outer curve out, stem corner, inner curve back, matching the
    # header brand path M20.6 3.3 C13.5 3.5 6.9 6.8 5.7 13.5 ...
    vane = (
        cubic((20.6, 3.3), (13.5, 3.5), (6.9, 6.8), (5.7, 13.5))
        + [(5.3 * SCALE, 16.7 * SCALE), (8.5 * SCALE, 16.3 * SCALE)]
        + cubic((8.5, 16.3), (15.2, 15.1), (18.5, 8.5), (20.6, 3.3))
    )
    draw.polygon(unit(vane), fill=INK)

    # Shaft m4 20 10-10, round caps.
    shaft = [((4 * SCALE), (20 * SCALE)), ((14 * SCALE), (10 * SCALE))]
    shaft_w = 1.5 * SCALE * s
    draw.line(unit(shaft), fill=INK, width=int(shaft_w))
    for end in unit(shaft):
        cap(draw, end, shaft_w, INK)

    # Slit m7.5 15.8 6.7-6.7 punched in tile colour, round caps.
    slit = [((7.5 * SCALE), (15.8 * SCALE)), ((14.2 * SCALE), (9.1 * SCALE))]
    slit_w = 1.2 * SCALE * s
    draw.line(unit(slit), fill=TILE, width=int(slit_w))
    for end in unit(slit):
        cap(draw, end, slit_w, TILE)

    return img


def main():
    full = build(SIZE)
    png = full.resize((256, 256), Image.LANCZOS)
    png.save(PNG_PATH, "PNG")
    png.save(
        ICO_PATH,
        "ICO",
        sizes=[(16, 16), (24, 24), (32, 32), (48, 48), (64, 64), (128, 128), (256, 256)],
    )
    print("wrote", os.path.relpath(PNG_PATH, ROOT))
    print("wrote", os.path.relpath(ICO_PATH, ROOT))


if __name__ == "__main__":
    main()
