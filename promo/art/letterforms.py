"""Original brush-ribbon outlines for the two campaign display characters.

Coordinates are drawn by hand. They do not come from a font. Body copy continues
using the licensed CJK font; these contours are only the artwork for 重绘.
"""
from math import hypot

# Each entry: start (x, y, half-width), then cubic (control 1, control 2,
# end point, end half-width). Width changes follow the hand's pressure.
CHONG = [
    ((493, 32, 11), [((451, 66), (271, 109), (142, 119), 20)]),
    ((45, 176, 11), [((199, 163), (408, 139), (557, 151), 22)]),
    ((145, 225, 24), [((138, 268), (127, 335), (136, 381), 17)]),
    ((151, 229, 17), [((249, 215), (398, 201), (489, 215), 22),
                      ((510, 219), (472, 328), (478, 376), 27)]),
    ((150, 301, 13), [((244, 288), (374, 284), (469, 287), 19)]),
    ((143, 376, 18), [((250, 364), (370, 355), (474, 362), 19)]),
    ((325, 132, 24), [((327, 250), (310, 395), (309, 478), 29)]),
    ((98, 441, 13), [((215, 421), (379, 419), (526, 414), 24)]),
    ((31, 523, 16), [((176, 502), (440, 504), (590, 478), 28),
                     ((609, 476), (628, 466), (638, 460), 3)]),
]

HUI = [
    ((176, 37, 13), [((148, 88), (79, 172), (57, 194), 25),
                     ((35, 216), (131, 183), (165, 176), 11)]),
    ((205, 147, 14), [((160, 211), (65, 313), (44, 329), 23),
                      ((23, 345), (159, 307), (211, 285), 11)]),
    ((36, 455, 23), [((101, 418), (155, 381), (220, 339), 10)]),
    ((418, 45, 18), [((385, 111), (317, 172), (253, 205), 9)]),
    ((431, 65, 21), [((476, 117), (543, 161), (622, 174), 5)]),
    ((324, 229, 12), [((378, 219), (460, 209), (532, 214), 20)]),
    ((280, 302, 13), [((374, 291), (481, 276), (575, 281), 22)]),
    ((427, 304, 15), [((405, 346), (348, 407), (327, 423), 23),
                      ((306, 439), (479, 396), (542, 382), 16)]),
    ((495, 353, 12), [((533, 373), (569, 416), (590, 453), 29)]),
]


def sample_stroke(stroke, steps=50):
    start, segments = stroke
    x0, y0, w0 = start
    points = []
    for segment_index, (c1, c2, end, w1) in enumerate(segments):
        for i in range(steps + 1):
            if segment_index and not i:
                continue
            t = i / steps
            u = 1 - t
            x = u ** 3 * x0 + 3 * u * u * t * c1[0] + 3 * u * t * t * c2[0] + t ** 3 * end[0]
            y = u ** 3 * y0 + 3 * u * u * t * c1[1] + 3 * u * t * t * c2[1] + t ** 3 * end[1]
            dx = 3 * u * u * (c1[0] - x0) + 6 * u * t * (c2[0] - c1[0]) + 3 * t * t * (end[0] - c2[0])
            dy = 3 * u * u * (c1[1] - y0) + 6 * u * t * (c2[1] - c1[1]) + 3 * t * t * (end[1] - c2[1])
            length = hypot(dx, dy) or 1
            w = w0 + (w1 - w0) * (t * t * (3 - 2 * t))
            # An oblique cut, the same chisel orientation at every terminal.
            nx, ny = -dy / length, dx / length
            left = (x + nx * w + .18 * w, y + ny * w - .06 * w)
            right = (x - nx * w - .18 * w, y - ny * w + .06 * w)
            points.append((left, right))
        x0, y0, w0 = *end, w1
    return points


def polygon(stroke, steps=50):
    pairs = sample_stroke(stroke, steps)
    return [p[0] for p in pairs] + [p[1] for p in reversed(pairs)]


if __name__ == '__main__':
    from pathlib import Path
    from PIL import Image, ImageDraw
    scale = 2
    image = Image.new('RGB', (1400 * scale, 660 * scale), '#f4f3ed')
    draw = ImageDraw.Draw(image)
    for offset, glyph in ((34, CHONG), (742, HUI)):
        for stroke in glyph:
            draw.polygon([((x + offset) * scale, (y + 45) * scale) for x, y in polygon(stroke)], fill='#202b2d')
    target = Path(__file__).with_name('letterform-study.png')
    image.resize((1400, 660), Image.Resampling.LANCZOS).save(target)
    import cv2
    import json
    import numpy as np
    contours_out = {}
    for name, glyph in (('chong', CHONG), ('hui', HUI)):
        mask = Image.new('L', (680 * 5, 570 * 5))
        md = ImageDraw.Draw(mask)
        for stroke in glyph:
            md.polygon([(round(x*5), round(y*5)) for x,y in polygon(stroke,100)], fill=255)
        contours, hierarchy = cv2.findContours(np.asarray(mask), cv2.RETR_TREE, cv2.CHAIN_APPROX_SIMPLE)
        loops = []
        for contour_index, contour in enumerate(contours):
            area = abs(cv2.contourArea(contour))
            is_hole = hierarchy[0][contour_index][3] >= 0
            if area < 50 or (is_hole and (name == 'hui' or area < 14000)):
                continue
            simplified = cv2.approxPolyDP(contour, 1.7, True)
            loops.append([[float(pt[0][0])/5, float(pt[0][1])/5] for pt in simplified])
        contours_out[name] = loops
    contour_target = Path(__file__).with_name('letterform-contours.json')
    contour_target.write_text(json.dumps(contours_out), encoding='utf8')
    print(target)
    print(contour_target)
