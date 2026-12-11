#!/usr/bin/env python3
"""Makes every Gotong icon from the drawing in docs/icon-gen.py.

    python3 scripts/make-icons.py     # needs Pillow and rsvg-convert (librsvg)

Writes:
  build/appicon.png                  Mac app icon (1024 px)
  build/darwin/icons.icns            Mac icon file
  build/windows/icon.ico             Windows icon file
  build/appicon.icon/Assets/…        macOS 26 layered icon (the hands alone)
  build/tray-template.png            menu-bar icon (black shape, 44 px)
  frontend/public/icon-192.png, icon-512.png, apple-touch-icon.png  phone/web
"""
import os
import subprocess
import sys
import tempfile

from PIL import Image

ROOT = os.path.abspath(os.path.join(os.path.dirname(os.path.abspath(__file__)), ".."))


def p(*parts):
    return os.path.join(ROOT, *parts)


def render(svg, size, out):
    subprocess.run(["rsvg-convert", "-w", str(size), "-h", str(size), svg, "-o", out], check=True)


def main():
    tmp = tempfile.mkdtemp()
    subprocess.run([sys.executable, p("docs", "icon-gen.py"), tmp], check=True)
    app, hands, phone = (os.path.join(tmp, n) for n in ("appicon.svg", "hands.svg", "phone-icon.svg"))

    render(app, 1024, p("build", "appicon.png"))
    icon = Image.open(p("build", "appicon.png")).convert("RGBA")
    icon.save(p("build", "darwin", "icons.icns"))
    icon.save(p("build", "windows", "icon.ico"), sizes=[(16, 16), (24, 24), (32, 32), (48, 48), (64, 64), (128, 128), (256, 256)])

    # macOS 26 draws the rounded square and its glass itself; it gets the
    # hands as a layer (build/appicon.icon/icon.json names the file).
    # (a PNG: the drawing uses clipping, which Icon Composer may not read)
    os.makedirs(p("build", "appicon.icon", "Assets"), exist_ok=True)
    render(hands, 1024, p("build", "appicon.icon", "Assets", "gotong_hands.png"))

    for name, size in [("icon-512.png", 512), ("icon-192.png", 192), ("apple-touch-icon.png", 180)]:
        out = p("frontend", "public", name)
        render(phone, size, out)
        Image.open(out).convert("RGB").save(out)  # no clear pixels on phones

    # Menu-bar icon: macOS colours a black shape by its opacity. The hands
    # are solid and the arms half, so the hands still show at 22 pt.
    big = os.path.join(tmp, "tray.png")
    render(hands, 176, big)
    im = Image.open(big).convert("RGBA")
    px = im.load()
    shape = Image.new("L", im.size, 0)
    sp = shape.load()
    for y in range(im.size[1]):
        for x in range(im.size[0]):
            r, g, b, a = px[x, y]
            sp[x, y] = a if (b > 150 and b - r > 60) else round(a * 0.42)
    tray = Image.new("RGBA", (44, 44), (0, 0, 0, 0))
    tray.putalpha(shape.resize((44, 44), Image.LANCZOS))
    tray.save(p("build", "tray-template.png"))
    print("icons written")


if __name__ == "__main__":
    main()
