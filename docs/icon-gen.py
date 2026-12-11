# Generates the Gotong logo: five robot arms in a loop, each blue hand
# holding the next arm ("gotong royong": many hands working together).
# Drawn after a picture Aslam made.
#
# One arm and one hand are drawn once, then copied five times,
# each copy turned 72 degrees, so all five are exactly the same.
#
# Usage: python3 docs/icon-gen.py [out-folder]
#   -> appicon.svg     Mac app icon (dark rounded square, 1024)
#   -> hands.svg       the loop alone, clear background (macOS 26 layer)
#   -> phone-icon.svg  full-bleed square for phones (they round the corners)
#
# Drawing units: a 512 box with the loop's centre at (256, 256). The model
# hand sits on the right (angle 0) with its fingers pointing up; +x is
# outwards, +y is back down the arm.
import math
import os
import sys

C = 256.0
N = 5
R = 116.0          # loop centre line (where the wrists are)
BAND = 50.0        # arm thickness
LW = 3.2           # outline width
BOW = 11.0         # the loop dips in this much between hands
TAIL = 0.26        # an arm goes this far past the next wrist, behind that hand
TAIL_OUT = 5.0     # ... and sits this much outside the next arm there
HAND = 1.12        # hand size
TILT = 14.0        # hand turned outwards from the loop, degrees
TURN = 0.0         # turns the whole logo, degrees
SHIFT = (4.3, 10.5)  # the hands stick out unevenly; this centres the art

BG = "#0f131a"
LINE = "#18202d"
ARM, ARM_LIGHT, ARM_SHADE = "#e7ebf1", "#f8f9fb", "#c2c9d4"
BLUE, BLUE_LIGHT, BLUE_DARK = "#2f6cf0", "#5b8ff8", "#1f52cf"
CUFF, CUFF_LIGHT = "#363f4d", "#5a6576"


def P(deg, r):
    a = math.radians(deg)
    return C + r * math.cos(a), C + r * math.sin(a)


def smooth(e0, e1, x):
    t = max(0.0, min(1.0, (x - e0) / (e1 - e0)))
    return t * t * (3 - 2 * t)


def arm_points(u0, u1, steps):
    """The model arm: starts in the model hand's cuff (angle 0) and runs
    clockwise to the next wrist (72 degrees), then a little past it."""
    pts = []
    for i in range(steps + 1):
        u = u0 + (u1 - u0) * i / steps
        r = R - BOW * math.sin(math.pi * max(0.0, min(1.0, u))) + TAIL_OUT * smooth(0.7, 1 + TAIL * 0.6, u)
        pts.append(P(72 * u, r))
    return pts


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


def tube(pts, cap):
    d = "M" + " L".join(f"{x:.2f} {y:.2f}" for x, y in pts)

    def line(p, color, width):
        dd = "M" + " L".join(f"{x:.2f} {y:.2f}" for x, y in p)
        return f'<path d="{dd}" fill="none" stroke="{color}" stroke-width="{width:.1f}" stroke-linecap="{cap}" stroke-linejoin="round"/>'
    return "".join([
        f'<path d="{d}" fill="none" stroke="{LINE}" stroke-width="{BAND + 2 * LW:.1f}" stroke-linecap="{cap}" stroke-linejoin="round"/>',
        line(pts, ARM, BAND),
        line(offset(pts, -BAND * 0.34), ARM_SHADE, BAND * 0.26),   # shade on the inner side
        line(offset(pts, BAND * 0.1), ARM_LIGHT, BAND * 0.36),     # light on the outer side
    ])


def pill(x, y, length, width, angle, knuckle=None):
    """A finger: starts at (x, y), points at `angle` (degrees, 0 = right,
    -90 = up), rounded ends. `knuckle` = distance of a line from the tip."""
    s = (f'<g transform="translate({x:.1f} {y:.1f}) rotate({angle:.1f})">'
         f'<rect x="{-width / 2:.1f}" y="{-width / 2:.1f}" width="{length + width:.1f}" height="{width:.1f}" '
         f'rx="{width / 2:.1f}" fill="{BLUE}" stroke="{LINE}" stroke-width="{LW}"/>'
         f'<rect x="{length * 0.15:.1f}" y="{-width * 0.32:.1f}" width="{length * 0.7:.1f}" height="{width * 0.22:.1f}" '
         f'rx="{width * 0.11:.1f}" fill="{BLUE_LIGHT}" opacity="0.55"/>')
    if knuckle is not None:
        k = length + width / 2 - knuckle
        s += f'<line x1="{k:.1f}" y1="{-width / 2 + 1:.1f}" x2="{k:.1f}" y2="{width / 2 - 1:.1f}" stroke="{LINE}" stroke-width="2.2"/>'
    return s + '</g>'


def model_hand():
    """One hand, wrist at (0, 0), fingers up, thumb on the inner (left) side."""
    s = []
    # thumb, behind the palm, reaching up and in over the arm it holds
    s.append(pill(-19, -13, 27, 12, -138, knuckle=12))
    # fingers, behind the palm's top edge; index (inner) to pinky (outer)
    for fx, length, lean in ((-18.6, 40, -95), (-6.2, 45, -91), (6.2, 42, -88), (18.6, 33, -83)):
        s.append(pill(fx, -34, length, 12, lean, knuckle=17))
    # palm
    s.append(f'<path d="M-24 -40 Q-24 -46 -18 -46 L18 -46 Q24 -46 24 -40 L23 -14 Q22 -4 12 -4 '
             f'L-12 -4 Q-22 -4 -23 -14 Z" fill="{BLUE}" stroke="{LINE}" stroke-width="{LW}" stroke-linejoin="round"/>')
    s.append(f'<path d="M-19 -40 L4 -40 Q-6 -30 -8 -16 L-12 -9 Q-18 -10 -19 -16 Z" fill="{BLUE_LIGHT}" opacity="0.55"/>')
    s.append(f'<path d="M20 -38 L19 -15 Q18 -8 10 -7" fill="none" stroke="{BLUE_DARK}" stroke-width="4" stroke-linecap="round"/>')
    wx, wy = P(0, R)
    cuff = (f'<rect x="-30" y="-6.5" width="60" height="13" rx="3" fill="{CUFF}" stroke="{LINE}" stroke-width="{LW}"/>'
            f'<rect x="-27" y="-4" width="54" height="4" rx="2" fill="{CUFF_LIGHT}"/>')
    # the cuff stays square to the arm, so it covers where two arms meet;
    # the hand above it turns outwards a little
    return (f'<g transform="translate({wx:.1f} {wy:.1f})">'
            f'<g transform="rotate({TILT}) scale({HAND})">{"".join(s)}</g>{cuff}</g>')


def parts():
    """The model pieces, each drawn once."""
    return {
        # an arm's tail goes behind the next arm, so all tails come first;
        # both ends of an arm are hidden under a cuff or a palm
        "tail": tube(arm_points(0.85, 1 + TAIL, 20), "round"),
        "arm": tube(arm_points(-0.04, 1.0, 60), "butt"),
        "hand": model_hand(),
    }


def copies(piece):
    """Five copies of one piece, each turned 72 degrees round the centre.
    (Written out in full, not with <use>, so every SVG tool can read it.)"""
    return "".join(f'<g transform="rotate({72 * k + TURN:.1f} {C} {C})">{piece}</g>' for k in range(N))


def art():
    p = parts()
    return copies(p["tail"]) + copies(p["arm"]) + copies(p["hand"])


def svg(kind, scale):
    bg = ""
    if kind == "app":
        bg = f'<rect x="100" y="100" width="824" height="824" rx="185" fill="{BG}"/>'
    elif kind == "phone":
        bg = f'<rect width="1024" height="1024" fill="{BG}"/>'
    s = 2 * scale
    inner = f'<g transform="translate({512 + SHIFT[0] * s:.1f} {512 + SHIFT[1] * s:.1f}) scale({s:.3f}) translate(-{C} -{C})">{art()}</g>'
    return (f'<svg xmlns="http://www.w3.org/2000/svg" '
            f'width="1024" height="1024" viewBox="0 0 1024 1024">{bg}{inner}</svg>')


if __name__ == "__main__":
    out = sys.argv[1] if len(sys.argv) > 1 else "."
    for name, kind, scale in [("appicon.svg", "app", 0.82), ("hands.svg", "layer", 1.0), ("phone-icon.svg", "phone", 1.0)]:
        with open(os.path.join(out, name), "w") as f:
            f.write(svg(kind, scale))
