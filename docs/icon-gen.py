# Generates the Gotong app icon: five robot arms in a loop, each hand
# gripping the next arm ("gotong royong": many hands working together).
# Usage: python3 docs/icon-gen.py [sides] [radius] [arm-reach] [scale] [phone-scale]
#   → appicon.svg (full icon) and hands.svg (transparent layer for
#     build/appicon.icon). Render the PNG with:
#   rsvg-convert -w 1024 -h 1024 appicon.svg -o build/appicon.png
#   → phone-icon.svg: full-bleed square for the phone web app (the phone
#     rounds the corners itself), with bigger hands. Render it with
#     scripts/phone-icons.sh into frontend/public.
import math, sys
C=512
N=int(sys.argv[1]) if len(sys.argv)>1 else 5
RC=float(sys.argv[2]) if len(sys.argv)>2 else 230   # circumradius: where the hands are
EXT=float(sys.argv[3]) if len(sys.argv)>3 else 130  # forearm reach outside the ring
T=60
METAL="#d4d4d8"; METAL_LINE="#7c7c86"; HAND="#7c9cff"; HAND_LINE="#3554b8"; DARK="#3f3f46"

edge=2*RC*math.sin(math.pi/N); ap=RC*math.cos(math.pi/N)
y=C+ap; v0=C-edge/2; v1=C+edge/2

def unit():
    x0=v0-EXT; xw=v1-62
    s=[f'<rect x="{x0:.1f}" y="{y-T/2:.1f}" width="{xw-x0:.1f}" height="{T}" rx="14" fill="{METAL}" stroke="{METAL_LINE}" stroke-width="6"/>']
    mid=(x0+xw)/2
    for jx in (mid-45, mid+45):
        s.append(f'<line x1="{jx:.1f}" y1="{y-T/2+8:.1f}" x2="{jx:.1f}" y2="{y+T/2-8:.1f}" stroke="{METAL_LINE}" stroke-width="6" stroke-linecap="round"/>')
    s.append(f'<circle cx="{mid:.1f}" cy="{y:.1f}" r="9" fill="{DARK}"/>')
    s.append(f'<rect x="{xw-6:.1f}" y="{y-T/2-8:.1f}" width="20" height="{T+16}" rx="6" fill="{METAL_LINE}" stroke="{DARK}" stroke-width="5"/>')
    return "".join(s)

def hand():
    xw=v1-62; px=xw+12
    s=[f'<rect x="{px:.1f}" y="{y-44:.1f}" width="58" height="88" rx="20" fill="{HAND}" stroke="{HAND_LINE}" stroke-width="6"/>']
    tx,ty=px+28,y-44   # thumb on the side facing the centre
    s.append(f'<rect x="{tx-12:.1f}" y="{ty-50:.1f}" width="24" height="58" rx="12" fill="{HAND}" stroke="{HAND_LINE}" stroke-width="6" transform="rotate(38 {tx:.1f} {ty:.1f})"/>')
    fx=px+48
    for k,fy in enumerate((y-31, y-10, y+11, y+32)):
        L=92-abs(k-1.5)*10
        s.append(f'<rect x="{fx:.1f}" y="{fy-10:.1f}" width="{L:.1f}" height="20" rx="10" fill="{HAND}" stroke="{HAND_LINE}" stroke-width="5"/>')
        s.append(f'<line x1="{fx+L*0.55:.1f}" y1="{fy-7:.1f}" x2="{fx+L*0.55:.1f}" y2="{fy+7:.1f}" stroke="{HAND_LINE}" stroke-width="4" stroke-linecap="round"/>')
    return "".join(s)

def art():
    angs=[k*360/N for k in range(N)]
    return ("".join(f'<g transform="rotate({a} {C} {C})">{unit()}</g>' for a in angs)+
            "".join(f'<g transform="rotate({a} {C} {C})">{hand()}</g>' for a in angs))

def svg(with_bg, scale, full=False):
    bg=""
    if full:
        bg=('<defs><radialGradient id="g" cx="50%" cy="35%" r="75%"><stop offset="0" stop-color="#2c2c36"/>'
            '<stop offset="1" stop-color="#111113"/></radialGradient></defs>'
            '<rect width="1024" height="1024" fill="url(#g)"/>')
        with_bg=False
    elif with_bg:
        bg=('<defs><radialGradient id="g" cx="50%" cy="35%" r="75%"><stop offset="0" stop-color="#2c2c36"/>'
            '<stop offset="1" stop-color="#111113"/></radialGradient>'
            '<clipPath id="clip"><rect x="100" y="100" width="824" height="824" rx="185"/></clipPath></defs>'
            '<rect x="100" y="100" width="824" height="824" rx="185" fill="url(#g)"/>')
    inner=f'<g transform="translate({C} {C}) scale({scale}) translate(-{C} -{C})">{art()}</g>'
    if with_bg: inner=f'<g clip-path="url(#clip)">{inner}</g>'
    return f'<svg xmlns="http://www.w3.org/2000/svg" width="1024" height="1024" viewBox="0 0 1024 1024">{bg}{inner}</svg>'

sc=float(sys.argv[4]) if len(sys.argv)>4 else 0.88
open("appicon.svg","w").write(svg(True,sc))
open("hands.svg","w").write(svg(False,sc))
# The art's centre sits ~18 px right of the canvas centre; shift it back.
phone=float(sys.argv[5]) if len(sys.argv)>5 else 1.22
open("phone-icon.svg","w").write(svg(False,phone,True).replace('<g transform="translate(512 512)','<g transform="translate(494 517)',1))
