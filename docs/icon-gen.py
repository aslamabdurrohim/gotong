# Generates the Gotong app icon (robot hands linked in a circle).
# Usage: python3 docs/icon-gen.py  →  appicon.svg (full icon) and hands.svg
# (transparent layer for build/appicon.icon). Render the PNG with:
#   rsvg-convert -w 1024 -h 1024 appicon.svg -o build/appicon.png
import math
CX=CY=512
R=250          # ring radius (center line of the arms)
ARM=84         # forearm thickness
N=4
METAL="#d4d4d8"; METAL_LINE="#8b8b94"; HAND="#7c9cff"; HAND_LINE="#3f5fc4"; DARK="#3f3f46"

def pt(r, deg):
    a=math.radians(deg-90)
    return CX+r*math.cos(a), CY+r*math.sin(a)

def band(r_in, r_out, a0, a1):
    large = 1 if (a1-a0) > 180 else 0
    x0,y0=pt(r_out,a0); x1,y1=pt(r_out,a1); x2,y2=pt(r_in,a1); x3,y3=pt(r_in,a0)
    return (f"M{x0:.1f},{y0:.1f} A{r_out},{r_out} 0 {large} 1 {x1:.1f},{y1:.1f} "
            f"L{x2:.1f},{y2:.1f} A{r_in},{r_in} 0 {large} 0 {x3:.1f},{y3:.1f} Z")

def radial_bar(deg, r_center, length, width, fill, line, sw=5):
    x,y=pt(r_center,deg)
    return (f'<rect x="{x-width/2:.1f}" y="{y-length/2:.1f}" width="{width:.1f}" height="{length}" rx="{width/2:.1f}" '
            f'fill="{fill}" stroke="{line}" stroke-width="{sw}" transform="rotate({deg:.2f} {x:.1f} {y:.1f})"/>')

def deg_for(px, r=R):  # angle span for a length in px along the ring
    return math.degrees(px/r)

def arms():
    step=360/N
    out=[]
    for i in range(N):
        b=i*step
        a0,a1=b-18,b+56
        out.append(f'<path d="{band(R-ARM/2,R+ARM/2,a0,a1)}" fill="{METAL}" stroke="{METAL_LINE}" stroke-width="6"/>')
        for j in (b+14, b+36):  # segment joints
            x0,y0=pt(R-ARM/2+8,j); x1,y1=pt(R+ARM/2-8,j)
            out.append(f'<line x1="{x0:.1f}" y1="{y0:.1f}" x2="{x1:.1f}" y2="{y1:.1f}" stroke="{METAL_LINE}" stroke-width="6" stroke-linecap="round"/>')
        x,y=pt(R,b+25); out.append(f'<circle cx="{x:.1f}" cy="{y:.1f}" r="10" fill="{DARK}"/>')
        out.append(f'<path d="{band(R-ARM/2-7,R+ARM/2+7,a1-1,a1+6)}" fill="{METAL_LINE}" stroke="{DARK}" stroke-width="5"/>')  # wrist cuff
    for i in range(N):
        b=i*step
        a1=b+56
        # palm
        out.append(f'<path d="{band(R-ARM/2-10,R+ARM/2+10,a1+6,a1+15)}" fill="{HAND}" stroke="{HAND_LINE}" stroke-width="6" stroke-linejoin="round"/>')
        # thumb along the inner side, pointing forward
        tx,ty=pt(R-ARM/2-14,a1+19)
        out.append(f'<rect x="{tx-23:.1f}" y="{ty-12:.1f}" width="46" height="24" rx="12" fill="{HAND}" '
                   f'stroke="{HAND_LINE}" stroke-width="5" transform="rotate({a1+19:.2f} {tx:.1f} {ty:.1f})"/>')
        # four fingers wrapped around the next arm (each crosses the bar)
        fw=24
        for k in range(4):
            d=a1+15+deg_for(fw*0.5+k*fw)
            out.append(radial_bar(d, R+6, ARM+30-(k%3)*4, fw, HAND, HAND_LINE))
    return "\n".join(out)

def svg(with_bg):
    bg=""; open_g='<g>'
    if with_bg:
        bg=('<defs><radialGradient id="g" cx="50%" cy="35%" r="75%">'
            '<stop offset="0" stop-color="#2c2c36"/><stop offset="1" stop-color="#111113"/></radialGradient></defs>'
            '<rect x="100" y="100" width="824" height="824" rx="185" fill="url(#g)"/>')
        open_g='<g transform="translate(512 512) scale(0.86) translate(-512 -512)">'
    return f'<svg xmlns="http://www.w3.org/2000/svg" width="1024" height="1024" viewBox="0 0 1024 1024">{bg}{open_g}{arms()}</g></svg>'

open("appicon.svg","w").write(svg(True))
open("hands.svg","w").write(svg(False))
