"""Render the ClearTestFlow logo to PNGs and a multi-size ICO (Pillow only).

Geometry is in a 256-unit square and matches assets/logo.svg.
Usage (from the repo root): python assets/make_logo.py assets
"""
import sys, os
from PIL import Image, ImageDraw

INK = (31, 31, 29, 255)      # --ink  #1f1f1d
LIME = (166, 221, 134, 255)  # --lime #a6dd86
WHITE = (255, 255, 255, 255)


def render(size, simple=False):
    ss = 8 if size < 128 else 4
    S = size * ss
    k = S / 256.0
    im = Image.new("RGBA", (S, S), (0, 0, 0, 0))
    d = ImageDraw.Draw(im)
    P = lambda v: v * k

    d.rounded_rectangle([0, 0, S - 1, S - 1], radius=P(60), fill=INK)

    sw = 22 if simple else 18           # connector stroke width
    ax, ay, ar = 84, 84, (30 if simple else 26)
    bx, by, br = 172, 172, (38 if simple else 34)
    x0, ytop, ybend, rad = 84, ay, 132, 40
    # vertical segment
    d.line([P(x0), P(ytop), P(x0), P(ybend)], fill=WHITE, width=round(P(sw)))
    # quarter arc from (84,132) to (124,172): centre (124,132)
    cx, cy = x0 + rad, ybend
    o, i = rad + sw / 2, rad - sw / 2
    d.pieslice([P(cx - o), P(cy - o), P(cx + o), P(cy + o)], 90, 180, fill=WHITE)
    d.pieslice([P(cx - i), P(cy - i), P(cx + i), P(cy + i)], 90, 180, fill=INK)
    # horizontal segment to node B
    d.line([P(cx), P(by), P(bx), P(by)], fill=WHITE, width=round(P(sw)))

    for (x, y, r) in ((ax, ay, ar), (bx, by, br)):
        d.ellipse([P(x - r), P(y - r), P(x + r), P(y + r)], fill=LIME)

    if not simple:  # check mark inside node B
        pts = [(156, 173), (167, 184), (189, 160)]
        w = 11
        d.line([(P(x), P(y)) for x, y in pts], fill=INK, width=round(P(w)), joint="curve")
        for x, y in (pts[0], pts[-1]):
            d.ellipse([P(x - w / 2), P(y - w / 2), P(x + w / 2), P(y + w / 2)], fill=INK)

    return im.resize((size, size), Image.LANCZOS)


def main(out):
    os.makedirs(out, exist_ok=True)
    sizes = [16, 20, 24, 32, 40, 48, 64, 128, 256]
    imgs = {s: render(s, simple=s <= 24) for s in sizes}
    render(512).save(os.path.join(out, "logo-512.png"))
    imgs[256].save(os.path.join(out, "logo-256.png"))
    imgs[256].save(os.path.join(out, "logo.ico"), format="ICO",
                   sizes=[(s, s) for s in sizes], append_images=[imgs[s] for s in sizes if s != 256])


if __name__ == "__main__":
    main(sys.argv[1])
