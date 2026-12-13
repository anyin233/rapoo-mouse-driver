"""Draws A HUB's app icon in the style of Xcode's macOS 26 icon.

A blue squircle tile, lit along its top edge as Liquid Glass, with a fine
dot matrix (the app's own background motif) glowing behind a frosted
glass mouse, tilted, whose scroll wheel glows green (the menu bar icon's
battery color).

Usage: uv run --with numpy --with pillow tools/icon/draw.py OUT.png
"""

import sys

import numpy as np
from PIL import Image, ImageFilter

S = 2  # supersampling
N = 1024 * S


def smooth(e0, e1, x):
    """GLSL smoothstep.

    Args:
        e0, e1: the edges.
        x: the values.
    Returns:
        0 below e0, 1 above e1, a smooth curve between.
    """
    t = np.clip((x - e0) / (e1 - e0), 0.0, 1.0)
    return t * t * (3 - 2 * t)


def squircle(x, y, cx, cy, half, n=4.6):
    """Signed-ish distance to Apple's icon squircle, a superellipse.

    Args:
        x, y: pixel coordinates.
        cx, cy: its center.
        half: half its side.
        n: the superellipse's exponent.
    Returns:
        About the distance in pixels, negative inside.
    """
    u = np.abs(x - cx) / half
    v = np.abs(y - cy) / half
    r = (u**n + v**n) ** (1.0 / n)
    return (r - 1.0) * half


def mouse_sdf(x, y, cx, cy, angle):
    """Signed distance to a mouse seen from above: a capsule a little wider
    at its heel, turned by angle.

    Args:
        x, y: pixel coordinates.
        cx, cy: its center.
        angle: its turn, in radians, clockwise.
    Returns:
        The distance in pixels (negative inside), and the coordinates in
        the mouse's own frame (y down its length).
    """
    c, s = np.cos(angle), np.sin(angle)
    lx = (x - cx) * c + (y - cy) * s
    ly = -(x - cx) * s + (y - cy) * c
    hw, hh = 128 * S, 250 * S
    # Narrower at the nose, wider toward the heel.
    lxs = lx / (1.0 + 0.16 * np.clip(ly / hh, -1, 1))
    r = hw
    qx = np.abs(lxs) - (hw - r)
    qy = np.abs(ly) - (hh - r)
    outside = np.hypot(np.maximum(qx, 0), np.maximum(qy, 0))
    inside = np.minimum(np.maximum(qx, qy), 0)
    return outside + inside - r, lx, ly


def blur(a, radius):
    """Gaussian-blurs a float image.

    Args:
        a: the image, 2-D, 0..1.
        radius: the blur, in pixels.
    Returns:
        The blurred image.
    """
    im = Image.fromarray(np.clip(a * 255, 0, 255).astype(np.uint8))
    return np.asarray(im.filter(ImageFilter.GaussianBlur(radius)), dtype=np.float64) / 255


def over(dst, rgb, alpha):
    """Composites a color layer over a premultiplied RGBA image in place.

    Args:
        dst: H×W×4 premultiplied.
        rgb: H×W×3 or 3 colors 0..1, straight.
        alpha: H×W coverage 0..1.
    """
    a = alpha[..., None]
    dst[..., :3] = np.asarray(rgb) * a + dst[..., :3] * (1 - a)
    dst[..., 3:] = a + dst[..., 3:] * (1 - a)


def main(out):
    """Draws the icon and writes it.

    Args:
        out: the PNG's path.
    """
    yy, xx = np.mgrid[0:N, 0:N].astype(np.float64) + 0.5
    img = np.zeros((N, N, 4))
    c = N / 2
    half = 412 * S  # the 824-pt tile of macOS's icon grid

    # The tile's shadow, as macOS icons cast.
    tile_d = squircle(xx, yy, c, c, half)
    shadow = blur(smooth(1.5, -1.5, squircle(xx, yy - 12 * S, c, c, half)), 18 * S) * 0.35
    over(img, (0.0, 0.03, 0.12), shadow)

    tile = smooth(1.0, -1.0, tile_d)
    t = (yy - (c - half)) / (2 * half)  # 0 top … 1 bottom
    top = np.array([0.20, 0.58, 1.00])
    bottom = np.array([0.03, 0.22, 0.70])
    rgb = top * (1 - t[..., None]) + bottom * t[..., None]
    # Light from the top left, as across Xcode's glass.
    sheen = np.exp(-(((xx - (c - 260 * S)) ** 2 + (yy - (c - 330 * S)) ** 2) / (2 * (330 * S) ** 2)))
    rgb = rgb + 0.10 * sheen[..., None]

    # The mouse's place: its glow and its dots lie around it.
    angle = np.radians(-18)
    mx, my = c + 6 * S, c + 18 * S
    md, lx, ly = mouse_sdf(xx, yy, mx, my, angle)

    # The dot matrix, brighter near the mouse, as its cloud.
    pitch = 26 * S
    gx = (np.floor(xx / pitch) + 0.5) * pitch
    gy = (np.floor(yy / pitch) + 0.5) * pitch
    near = np.exp(-np.maximum(mouse_sdf(gx, gy, mx, my, angle)[0], 0) / (150 * S))
    dot_r = (1.6 + 2.6 * near) * S
    dots = smooth(0.8, -0.8, np.hypot(xx - gx, yy - gy) - dot_r)
    glow_tint = np.array([0.55, 0.85, 1.0])
    rgb = rgb * (1 - (dots * (0.10 + 0.45 * near))[..., None]) + glow_tint * (dots * (0.10 + 0.45 * near))[..., None]
    halo = np.exp(-np.maximum(md, 0) / (90 * S)) * smooth(0, 40 * S, md)
    rgb = rgb + 0.16 * halo[..., None] * glow_tint

    # The tile's glass rim: lit along the top, darker along the bottom.
    rim = smooth(-6 * S, -1 * S, tile_d) * smooth(1, -1, tile_d)
    lit = np.clip(1 - t * 1.6, 0, 1)
    rgb = rgb + (rim * (0.55 * lit))[..., None] - (rim * 0.25 * np.clip(t * 1.6 - 0.8, 0, 1))[..., None]
    over(img, np.clip(rgb, 0, 1), tile)

    # The mouse's shadow on the tile.
    mshadow = blur(smooth(1.5, -1.5, mouse_sdf(xx, yy - 26 * S, mx + 10 * S, my, angle)[0]), 22 * S) * 0.45
    over(img, (0.0, 0.05, 0.25), mshadow * tile)

    # The mouse, frosted glass: a bevel 46 pt wide whose slope the light
    # from the top left catches.
    body = smooth(1.0, -1.0, md)
    bevel = 46 * S
    h = np.sqrt(np.clip(1 - np.clip(1 + md / bevel, 0, 1) ** 2, 0, 1))
    hy, hx = np.gradient(h)
    nx, ny = -hx * bevel, -hy * bevel
    nz = np.ones_like(nx)
    nlen = np.sqrt(nx**2 + ny**2 + nz**2)
    nx, ny, nz = nx / nlen, ny / nlen, nz / nlen
    lxd, lyd, lzd = -0.45, -0.65, 0.62
    ll = np.sqrt(lxd**2 + lyd**2 + lzd**2)
    diffuse = np.clip((nx * lxd + ny * lyd + nz * lzd) / ll, 0, 1)
    # Specular: the half vector of the light and a viewer straight above.
    hxv, hyv, hzv = lxd / ll, lyd / ll, lzd / ll + 1
    hl = np.sqrt(hxv**2 + hyv**2 + hzv**2)
    spec = np.clip((nx * hxv + ny * hyv + nz * hzv) / hl, 0, 1) ** 60

    along = np.clip((ly + 250 * S) / (500 * S), 0, 1)  # 0 nose … 1 heel
    glass = np.array([0.93, 0.97, 1.0]) * (1 - along[..., None] * 0.18) + np.array([0.70, 0.84, 1.0]) * along[..., None] * 0.18
    shade = 0.86 + 0.14 * diffuse
    mrgb = glass * shade[..., None]
    # Refraction at the rim: the tile's blue shows through the bevel.
    edge = 1 - h
    mrgb = mrgb * (1 - 0.45 * edge[..., None]) + np.array([0.30, 0.62, 1.0]) * 0.45 * edge[..., None]
    mrgb = mrgb + 0.9 * spec[..., None]
    # Liquid Glass's rim: a hairline of light where the edge faces the
    # light, a fainter one opposite, as light caught inside the glass.
    band = smooth(-7 * S, -2 * S, md) * smooth(0.5 * S, -1.0 * S, md)
    facing = np.clip(-(nx * 0.6 + ny * 0.8), 0, 1)
    mrgb = mrgb + (band * (0.25 + 0.75 * facing))[..., None]
    # See-through in the middle, the dots and glow faint through it.
    # A soft sheen inside, toward the light, as glass gathers it.
    inner = np.exp(-(((lx + 40 * S) ** 2) / (2 * (90 * S) ** 2) + ((ly + 60 * S) ** 2) / (2 * (170 * S) ** 2)))
    mrgb = mrgb + 0.14 * inner[..., None]
    malpha = body * (0.78 + 0.20 * edge + 0.02 * h)

    # The groove between the buttons, from the nose to past the wheel.
    groove = smooth(5 * S, 2 * S, np.abs(lx)) * smooth(-250 * S, -238 * S, ly) * smooth(-40 * S, -60 * S, ly)
    mrgb = mrgb * (1 - 0.30 * groove[..., None]) + np.array([0.35, 0.55, 0.85]) * 0.30 * groove[..., None]
    over(img, np.clip(mrgb, 0, 1), malpha)

    # The scroll wheel, glowing green: a pill 46 × 112 in the groove.
    wx, wy0, wy1, wr = 22 * S, -196 * S, -86 * S, 22 * S
    wyc = np.clip(ly, wy0 + wr, wy1 - wr)
    wd = np.hypot(lx, ly - wyc) - wr
    slot = smooth(10 * S, 4 * S, wd)
    over(img, (0.10, 0.25, 0.45), slot * 0.55 * body)
    wglow = blur(smooth(1, -1, wd), 22 * S)
    over(img, (0.30, 1.0, 0.55), np.clip(wglow * 0.9, 0, 1) * body)
    wheel = smooth(1, -1, wd + 2 * S)
    wshade = 0.75 + 0.25 * np.cos(np.clip((lx / wx), -1, 1) * np.pi / 2)
    wrgb = np.stack([0.20 * wshade, 0.86 * wshade, 0.42 * wshade], -1)
    wrgb = wrgb + (0.6 * smooth(-wr * 0.2, -wr, lx) * smooth(-wr * 0.9, -wr * 0.2, wd))[..., None]
    over(img, np.clip(wrgb, 0, 1), wheel)

    # Clip to the tile and its shadow, then unpremultiply and downsample.
    a = img[..., 3:]
    straight = np.where(a > 1e-6, img[..., :3] / np.maximum(a, 1e-6), 0)
    out_rgba = np.concatenate([straight, a], -1)
    im = Image.fromarray(np.clip(out_rgba * 255 + 0.5, 0, 255).astype(np.uint8))
    im = im.resize((1024, 1024), Image.LANCZOS)
    im.save(out)


if __name__ == "__main__":
    if len(sys.argv) != 2:
        sys.exit("usage: draw.py OUT.png")
    main(sys.argv[1])
