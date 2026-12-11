# Generates the Gotong logo from docs/logo-source.svg: five robot arms in
# a loop, each blue hand holding the next arm ("gotong royong": many hands
# working together). The source is Aslam's drawing.
#
# In the source the five hands are not all the same. So we take ONE slice
# of it (one hand, its forearm, and the elbow behind it: 72 degrees of the
# loop) and place five copies of that slice, each turned 72 degrees. All
# five hands are then exactly the same.
#
# Usage: python3 docs/icon-gen.py [out-folder]
#   -> appicon.svg     Mac app icon (dark rounded square, 1024)
#   -> hands.svg       the loop alone, clear background (macOS 26 layer)
#   -> phone-icon.svg  full-bleed square for phones (they round the corners)
import math
import os
import re
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
SOURCE = os.path.join(HERE, "logo-source.svg")

# Measured on the source (its units are 2048 per side): the loop's centre,
# and the angle of the hand we copy (the one on the right, fingers up).
# The five hands sit 72 degrees apart around this centre.
CX, CY = 987.7, 1034.3
# Where a slice starts: a line from the centre outwards, as (radius, angle)
# points (angle in degrees, 0 = right, 90 = down). The slice ends on the same
# line turned 72 degrees. The line was found by comparing the source with
# itself turned 72 degrees and following only places where the two are the
# same, so the joins between slices don't show. The slice holds the
# right-hand hand (fingers up).
CUT = [
    (200, -95.00),
    (208, -94.50),
    (216, -95.00),
    (224, -95.00),
    (232, -94.50),
    (240, -95.00),
    (248, -93.75),
    (256, -92.75),
    (264, -91.25),
    (272, -89.50),
    (280, -89.75),
    (288, -90.50),
    (296, -89.50),
    (304, -87.75),
    (312, -85.75),
    (320, -86.75),
    (328, -87.50),
    (336, -85.50),
    (344, -84.25),
    (352, -84.25),
    (360, -83.00),
    (368, -82.25),
    (376, -82.00),
    (384, -80.00),
    (392, -79.00),
    (400, -78.50),
    (408, -78.00),
    (416, -77.25),
    (424, -76.75),
    (432, -76.25),
    (440, -76.00),
    (448, -75.50),
    (456, -74.50),
    (464, -74.75),
    (472, -74.25),
    (480, -73.75),
    (488, -73.75),
    (496, -73.50),
    (504, -72.50),
    (512, -72.75),
    (520, -72.00),
    (528, -72.00),
    (536, -71.75),
    (544, -71.25),
    (560, -71.25),
    (568, -71.50),
    (576, -73.25),
    (584, -74.25),
    (592, -76.00),
    (600, -77.00),
    (608, -77.75),
    (616, -79.00),
    (624, -80.75),
    (632, -82.25),
    (640, -84.00),
    (648, -85.50),
    (656, -86.25),
    (664, -87.25),
    (672, -88.25),
    (680, -89.25),
    (688, -90.00),
    (696, -91.50),
    (704, -91.00),
    (712, -91.00),
    (720, -93.00),
    (728, -94.25),
    (736, -93.50),
    (744, -92.50),
    (752, -94.25),
    (760, -94.75),
    (768, -94.75),
    (776, -94.50),
    (784, -93.75),
    (792, -95.00),
    (800, -93.75),
    (808, -92.50),
    (816, -94.00),
    (824, -95.00),
    (832, -93.75),
    (840, -95.00),
    (856, -95.00),
    (864, -94.75),
    (872, -95.00),
    (880, -95.00),
    (888, -94.00),
    (896, -95.00),
    (898, -95.00),
]
OVERLAP = 0.6          # degrees; slices overlap a little so no hairline shows
# The finished loop (five slices) is not centred on CX, CY, because the
# hands stick out on one side. Its box, measured, in source units:
ART_X, ART_Y = 963.5, 993.2   # middle of the box
ART_R = 705.0                 # half the box's side
TURN = 0.0             # turns the whole logo, degrees
BG = "#10151c"         # the source's background colour


def load():
    s = open(SOURCE).read()
    defs = re.search(r"<defs>.*?</defs>", s, re.S).group(0)
    paths = re.findall(r"<path\b[^>]*/>", s, re.S)
    # the first path is the background square; we draw our own background
    return defs, "".join(paths[1:])


def point(r, deg):
    a = math.radians(deg)
    return CX + r * math.cos(a), CY + r * math.sin(a)


def slice_path():
    """The slice: out along CUT, round a big circle, back along CUT turned
    72 degrees (plus a hair more, OVERLAP)."""
    far = 4000
    pts = [(CX, CY)] + [point(r, t) for r, t in CUT]
    t0, t1 = CUT[-1][1], CUT[-1][1] + 72 + OVERLAP
    pts += [point(far, t0 + (t1 - t0) * i / 12) for i in range(13)]
    pts += [point(r, t + 72 + OVERLAP) for r, t in reversed(CUT)]
    return "M" + " L".join(f"{x:.1f} {y:.1f}" for x, y in pts) + " Z"


def art():
    defs, paths = load()
    clip = (f'<clipPath id="slice" clipPathUnits="userSpaceOnUse">'
            f'<path d="{slice_path()}"/></clipPath>')
    defs = defs.replace("</defs>", clip + "</defs>")
    piece = f'<g clip-path="url(#slice)">{paths}</g>'
    copies = "".join(f'<g transform="rotate({72 * k + TURN:.1f} {CX} {CY})">{piece}</g>' for k in range(5))
    return defs, copies


def svg(kind, fill):
    """`fill` = how much of the 1024 box the loop spans."""
    bg = ""
    if kind == "app":
        bg = f'<rect x="100" y="100" width="824" height="824" rx="185" fill="{BG}"/>'
    elif kind == "phone":
        bg = f'<rect width="1024" height="1024" fill="{BG}"/>'
    defs, copies = art()
    s = 512 * fill / ART_R
    body = f'<g transform="translate(512 512) scale({s:.5f}) translate({-ART_X} {-ART_Y})">{copies}</g>'
    return (f'<svg xmlns="http://www.w3.org/2000/svg" width="1024" height="1024" viewBox="0 0 1024 1024">'
            f'{defs}{bg}{body}</svg>')


if __name__ == "__main__":
    out = sys.argv[1] if len(sys.argv) > 1 else "."
    for name, kind, fill in [("appicon.svg", "app", 0.68), ("hands.svg", "layer", 0.84), ("phone-icon.svg", "phone", 0.8)]:
        with open(os.path.join(out, name), "w") as f:
            f.write(svg(kind, fill))
