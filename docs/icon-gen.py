# Generates the Gotong logo: five robot arms that make a thick round loop,
# each blue open hand holding the next arm ("gotong royong": many hands
# working together). Drawn after a picture Aslam made; everything is SVG.
# scripts/make-icons.py turns it into every icon the apps need.
#
# Usage: python3 docs/icon-gen.py [out-folder]
#   -> appicon.svg     Mac app icon (dark rounded square, 1024)
#   -> hands.svg       the loop alone, clear background (macOS 26 layer)
#   -> phone-icon.svg  full-bleed square for phones (they round the corners)
#
# The art is drawn in a 512 box around (256, 256) and scaled up.
import math
import os
import sys

C = 256.0
N = 5
R = 122.0          # ring centre line
BAND = 58.0        # arm thickness
START = -77.0      # angle of the first wrist (top)
BOW = 12.0        # the loop dips in this much between hands: a soft pentagon
HAND_SIZE = 1.22  # hands are big, like the picture
TILT = 12.0        # fingers point along the loop, turned this much outwards
SHIFT = (9.0, 8.0)  # the hands stick out on one side; this centres the art

BG = "#0f1319"
LINE = "#141b27"                       # outlines
ARM, ARM_LIGHT, ARM_SHADE = "#e4e8ef", "#f6f8fb", "#bcc4d0"
HAND, HAND_LIGHT, HAND_DARK = "#2f6cf2", "#5a8fff", "#1d4fc4"
CUFF = "#2a3445"


def P(deg, r=R):
    a = math.radians(deg)
    return C + r * math.cos(a), C + r * math.sin(a)


def arm_points(k, steps=48):
    """Centre line of arm k: from wrist k, the other way from its fingers,
    round to wrist k+1, where the next hand holds it. The loop dips in a
    little between the hands, so it reads as a soft pentagon."""
    a0 = START + 72 * k
    return [P(a0 + 72 * i / steps, R - BOW * math.sin(math.pi * i / steps)) for i in range(steps + 1)]


def offset(pts, dist):
    """The same line moved sideways; positive = away from the centre."""
    out = []
    for i, (x, y) in enumerate(pts):
        a, b = pts[max(i - 1, 0)], pts[min(i + 1, len(pts) - 1)]
        tx, ty = b[0] - a[0], b[1] - a[1]
        t = math.hypot(tx, ty)
        nx, ny = -ty / t, tx / t
        if nx * (x - C) + ny * (y - C) < 0:
            nx, ny = -nx, -ny
        out.append((x + nx * dist, y + ny * dist))
    return out


def poly(pts):
    return "M" + " L".join(f"{x:.1f} {y:.1f}" for x, y in pts)


def arm(k):
    pts = arm_points(k)
    cap = "butt"  # the arms meet under a cuff; round ends would show
    return "".join([
        f'<path d="{poly(pts)}" fill="none" stroke="{LINE}" stroke-width="{BAND + 9}" stroke-linecap="{cap}"/>',
        f'<path d="{poly(pts)}" fill="none" stroke="{ARM}" stroke-width="{BAND}" stroke-linecap="{cap}"/>',
        # shade on the inner side, light on the outer side: a round tube
        f'<path d="{poly(offset(pts, -BAND * 0.33))}" fill="none" stroke="{ARM_SHADE}" stroke-width="{BAND * 0.26:.1f}" stroke-linecap="{cap}"/>',
        f'<path d="{poly(offset(pts, BAND * 0.12))}" fill="none" stroke="{ARM_LIGHT}" stroke-width="{BAND * 0.42:.1f}" stroke-linecap="{cap}"/>',
    ])


def pill(x, y, length, width, angle, knuckles=0):
    """A rounded finger from (x, y) pointing at `angle` (degrees)."""
    s = [f'<g transform="translate({x:.1f} {y:.1f}) rotate({angle:.1f})">',
         f'<rect x="{-width / 2:.1f}" y="{-width / 2:.1f}" width="{length + width:.1f}" height="{width:.1f}" '
         f'rx="{width / 2:.1f}" fill="{HAND}" stroke="{LINE}" stroke-width="3.2"/>']
    for j in range(1, knuckles + 1):
        kx = length * j / (knuckles + 1) + width * 0.2
        s.append(f'<line x1="{kx:.1f}" y1="{-width * 0.3:.1f}" x2="{kx:.1f}" y2="{width * 0.3:.1f}" '
                 f'stroke="{HAND_DARK}" stroke-width="2" stroke-linecap="round"/>')
    s.append('</g>')
    return "".join(s)


def hand(k):
    """Open hand at wrist k. Local frame: +x = where the fingers point,
    +y (times `inner`) = towards the middle of the loop, the thumb's side."""
    a = START + 72 * k
    wx, wy = P(a)
    ang = a - 90 + TILT
    r = math.radians(ang)
    inner = 1 if (-math.sin(r)) * (C - wx) + math.cos(r) * (C - wy) > 0 else -1

    def y(v):
        return v * inner

    s = []
    # palm
    s.append(f'<rect x="4" y="-25" width="42" height="50" rx="14" fill="{HAND}" stroke="{LINE}" stroke-width="3.4"/>')
    s.append(f'<path d="M11 {y(-16)} Q24 {y(-21)} 36 {y(-16)} L36 {y(-4)} Q24 {y(-8)} 11 {y(-5)} Z" fill="{HAND_LIGHT}" opacity="0.7"/>')
    # four fingers side by side, a little spread, pinky shortest
    for fy, fl, fa in ((-17, 24, -9), (-5.7, 31, -3), (5.7, 33, 2), (17, 29, 7)):
        s.append(pill(38, y(fy), fl, 11.5, fa * inner, knuckles=2))
    # thumb on the inner side, wrapping over the arm it holds
    s.append(pill(10, y(27), 21, 13, 34 * inner, knuckles=1))
    # cuff on the wrist
    # cuff on the wrist, square to the loop so it covers where two arms meet
    s.append(f'<rect x="-7" y="-29" width="14" height="58" rx="4" fill="{CUFF}" stroke="{LINE}" stroke-width="3.2" transform="rotate({-TILT})"/>')
    return f'<g transform="translate({wx:.1f} {wy:.1f}) rotate({ang:.1f}) scale({HAND_SIZE})">{"".join(s)}</g>'


def art():
    return "".join(arm(k) for k in range(N)) + "".join(hand(k) for k in range(N))


def svg(kind, scale):
    bg = ""
    if kind == "app":
        bg = f'<rect x="100" y="100" width="824" height="824" rx="185" fill="{BG}"/>'
    elif kind == "phone":
        bg = f'<rect width="1024" height="1024" fill="{BG}"/>'
    s = 2 * scale  # the art is drawn in a 512 box
    x, y = 512 + SHIFT[0] * s, 512 + SHIFT[1] * s
    inner = f'<g transform="translate({x:.1f} {y:.1f}) scale({s:.3f}) translate(-{C} -{C})">{art()}</g>'
    return f'<svg xmlns="http://www.w3.org/2000/svg" width="1024" height="1024" viewBox="0 0 1024 1024">{bg}{inner}</svg>'


if __name__ == "__main__":
    out = sys.argv[1] if len(sys.argv) > 1 else "."
    for name, kind, scale in [("appicon.svg", "app", 0.82), ("hands.svg", "layer", 1.0), ("phone-icon.svg", "phone", 1.0)]:
        with open(os.path.join(out, name), "w") as f:
            f.write(svg(kind, scale))
