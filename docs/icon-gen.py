# Generates the Gotong logo: five robot arms that make a round loop, each
# blue hand holding the next arm ("gotong royong": many hands working
# together). Everything is drawn here as SVG; scripts/make-icons.py turns it
# into every icon the apps need.
#
# Usage: python3 docs/icon-gen.py [out-folder]
#   → appicon.svg     Mac app icon (dark rounded square, 1024)
#   → hands.svg       the hands alone, clear background (macOS 26 layer)
#   → phone-icon.svg  full-bleed square for phones (they round the corners)
import math
import os
import sys

C = 512          # centre of the 1024 canvas
N = 5            # arms
R = 250          # where the wrists are (distance from the centre)
BULGE = 52       # how far each arm bends outwards (a round loop, not a star)
BACK = 18        # how far an arm starts behind the hand that holds it
ARM = 84         # arm thickness
SHIFT = (-26, -7)  # the hands stick out on one side; this centres the art

BG_TOP, BG_BOTTOM = "#1c212c", "#0e1117"
ARM_FILL, ARM_SHADE, ARM_LINE = "#eef1f6", "#c3cad6", "#1c2532"
HAND, HAND_LIGHT, HAND_LINE = "#2f6df0", "#5b8dff", "#142f72"
CUFF, CUFF_LINE = "#2b3442", "#141a24"


def pt(angle_deg, r):
    a = math.radians(angle_deg)
    return C + r * math.cos(a), C + r * math.sin(a)


def vertex(k):
    return pt(-90 + 360 * k / N, R)


def arm_curve(k):
    """Arm k: from a little behind wrist k to wrist k+1, bent outwards."""
    (x0, y0), (x1, y1) = vertex(k), vertex(k + 1)
    mx, my = (x0 + x1) / 2, (y0 + y1) / 2
    ox, oy = mx - C, my - C
    d = math.hypot(ox, oy)
    cx, cy = mx + ox / d * BULGE, my + oy / d * BULGE
    # start: back from wrist k along the curve's first direction
    tx, ty = cx - x0, cy - y0
    t = math.hypot(tx, ty)
    sx, sy = x0 - tx / t * BACK, y0 - ty / t * BACK
    return (sx, sy), (cx, cy), (x1, y1)


def arm(k):
    (sx, sy), (cx, cy), (ex, ey) = arm_curve(k)
    d = f"M{sx:.1f} {sy:.1f} Q{cx:.1f} {cy:.1f} {ex:.1f} {ey:.1f}"
    return (f'<path d="{d}" fill="none" stroke="{ARM_LINE}" stroke-width="{ARM + 14}" stroke-linecap="round"/>'
            f'<path d="{d}" fill="none" stroke="{ARM_SHADE}" stroke-width="{ARM}" stroke-linecap="round"/>'
            # a lighter band on the outer side: the arm looks round
            f'<path d="{d}" fill="none" stroke="{ARM_FILL}" stroke-width="{ARM * 0.55:.1f}" stroke-linecap="round" '
            f'transform="translate({(cx - C) * -0.03:.1f} {(cy - C) * -0.03:.1f})"/>')


def hand(k):
    """The hand at the end of arm k, holding the start of arm k+1."""
    (sx, sy), (cx, cy), (ex, ey) = arm_curve(k)
    ang = math.degrees(math.atan2(ey - cy, ex - cx))  # pointing along the arm
    # is the centre on the hand's left (negative y in its own frame)?
    left = ((ex - cx) * (C - ey) - (ey - cy) * (C - ex)) < 0
    thumb_side = -1 if left else 1
    s = []
    # cuff on the wrist
    s.append(f'<rect x="-14" y="-43" width="28" height="86" rx="8" fill="{CUFF}" stroke="{CUFF_LINE}" stroke-width="6"/>')
    # palm
    s.append(f'<rect x="10" y="-40" width="62" height="80" rx="22" fill="{HAND}" stroke="{HAND_LINE}" stroke-width="7"/>')
    s.append(f'<rect x="20" y="-30" width="30" height="34" rx="12" fill="{HAND_LIGHT}" opacity="0.55"/>')
    # four fingers, reaching on past the wrist of the next arm
    for i, fy in enumerate((-29, -10, 9, 28)):
        L = 70 - abs(i - 1.5) * 9
        s.append(f'<rect x="56" y="{fy - 9:.1f}" width="{L:.1f}" height="18" rx="9" fill="{HAND}" stroke="{HAND_LINE}" stroke-width="6"/>')
        s.append(f'<line x1="{56 + L * 0.5:.1f}" y1="{fy - 5:.1f}" x2="{56 + L * 0.5:.1f}" y2="{fy + 5:.1f}" stroke="{HAND_LINE}" stroke-width="4" stroke-linecap="round"/>')
    # thumb on the side of the loop's centre, wrapping around the arm
    ty = 40 * thumb_side
    s.append(f'<rect x="-12" y="-11" width="58" height="22" rx="11" fill="{HAND}" stroke="{HAND_LINE}" stroke-width="6" '
             f'transform="translate(34 {ty}) rotate({28 * thumb_side})"/>')
    return f'<g transform="translate({ex:.1f} {ey:.1f}) rotate({ang:.1f}) scale(1.45)">{"".join(s)}</g>'


def art():
    # all arms first, then the hands on top of them
    return "".join(arm(k) for k in range(N)) + "".join(hand(k) for k in range(N))


GRAD = (f'<linearGradient id="bg" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="{BG_TOP}"/>'
        f'<stop offset="1" stop-color="{BG_BOTTOM}"/></linearGradient>')


def svg(kind, scale):
    bg = ""
    if kind == "app":
        bg = f'<defs>{GRAD}</defs><rect x="100" y="100" width="824" height="824" rx="185" fill="url(#bg)"/>'
    elif kind == "phone":
        bg = f'<defs>{GRAD}</defs><rect width="1024" height="1024" fill="url(#bg)"/>'
    x, y = C + SHIFT[0] * scale, C + SHIFT[1] * scale
    inner = f'<g transform="translate({x:.1f} {y:.1f}) scale({scale}) translate(-{C} -{C})">{art()}</g>'
    return f'<svg xmlns="http://www.w3.org/2000/svg" width="1024" height="1024" viewBox="0 0 1024 1024">{bg}{inner}</svg>'


if __name__ == "__main__":
    out = sys.argv[1] if len(sys.argv) > 1 else "."
    for name, kind, scale in [("appicon.svg", "app", 0.80), ("hands.svg", "layer", 0.98), ("phone-icon.svg", "phone", 0.98)]:
        with open(os.path.join(out, name), "w") as f:
            f.write(svg(kind, scale))
