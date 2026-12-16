#!/usr/bin/env python3
"""Generates the four 80x48 luma thumbnails of tests/rot2k_scene_unit.c (raw gray, 3840 bytes each).

The images are SYNTHETIC: a procedural room seen from a fixed head (plaster wall with a faint relief, a textured
shelf strip at the left, a bright window with a mullion at the right, a dark cloth below it), drawn with a fixed
seed. They have the same structure as the camera thumbnails they replace (low-contrast plaster that only just
rises above the sensor noise, a few strongly detailed blocks, a window and a cloth whose brightness changes with
the light) and no content from any real place.

  wall_80x48.gray            the view in flat daylight
  ptz_dusk_lamp_ref.gray     the stored reference at dusk: a lamp on, the window dim, the plaster relief visible
  ptz_dusk_now.gray          the same view a few minutes later: the window darker, the lamp flattening the relief
  ptz_home_night_lamp.gray   the same view at night under a lamp: informative, not a repetitive texture

Run: python3 -I tests/fixtures/scene/gen_scene_fixtures.py [OUTPUT_DIR]   (default: the directory of this script)
The output is byte-identical on every run (random.Random(seed), no external module).
"""
import os
import random
import sys

W, H = 80, 48


def smooth_noise(rng, passes):
    """White noise, then `passes` box blurs (3x3): a correlated field of unit-ish scale (normalised to std 1)."""
    f = [[rng.gauss(0, 1) for _ in range(W)] for _ in range(H)]
    for _ in range(passes):
        g = [[0.0] * W for _ in range(H)]
        for y in range(H):
            for x in range(W):
                s = n = 0
                for dy in (-1, 0, 1):
                    for dx in (-1, 0, 1):
                        yy, xx = y + dy, x + dx
                        if 0 <= yy < H and 0 <= xx < W:
                            s += f[yy][xx]
                            n += 1
                g[y][x] = s / n
        f = g
    m = sum(map(sum, f)) / (W * H)
    sd = (sum((v - m) ** 2 for r in f for v in r) / (W * H)) ** 0.5
    return [[(v - m) / sd for v in r] for r in f]


def base_scene(seed=2026):
    """Reflectance-like layers shared by every fixture (no lighting yet): returns dict of 2D lists."""
    rng = random.Random(seed)
    relief = smooth_noise(rng, 2)      # plaster relief
    shelf = smooth_noise(rng, 0)       # a busy strip at the left (books, a frame)
    cloth = smooth_noise(rng, 1)
    return {"relief": relief, "shelf": shelf, "cloth": cloth}


def clamp(v):
    return 0 if v < 0 else 255 if v > 255 else int(v + 0.5)


def render(layers, lamp, window, relief_amp, cloth_dark, tilt, noise_seed, sigma, gain=1.0, off=0.0, relief_keep=1.0):
    """relief_keep: the share of the plaster relief that is the real one; the rest is another smooth field (a lamp that
    flattens the relief and lights it from another side: the relief seen is mostly a different one)."""
    rng = random.Random(noise_seed)
    other = smooth_noise(random.Random(noise_seed + 100), 2) if relief_keep < 1.0 else None
    if other is not None:
        mixed = [[relief_keep * layers["relief"][y][x] + (1.0 - relief_keep) * other[y][x] for x in range(W)] for y in range(H)]
        layers = dict(layers, relief=mixed)
    out = []
    for y in range(H):
        row = []
        for x in range(W):
            v = 148.0 + tilt * (x - W / 2) / W * 30.0 + (y - H / 2) * 0.12      # slow illumination gradient
            v += relief_amp * layers["relief"][y][x]                              # plaster relief
            if x < 8 and y < 32:                                                           # the shelf strip: strong texture
                v += 9.0 * layers["shelf"][y][x] + 6.0 * (1 if (y // 5) % 2 else -1)
            if x >= 64 and y < 31:                                                  # the window: bright, a mullion, a sill
                v = window * (250.0 - 1.1 * y) - (60.0 * window if 70 <= x <= 71 else 0.0) + 2.0 * layers["relief"][y][x]
            if x >= 66 and y >= 31:                                                 # the cloth below it: dark, folds
                v = cloth_dark * (95.0 - 1.6 * (y - 31)) + 10.0 * layers["cloth"][y][x] + 8.0 * ((x // 4) % 2)
            d2 = ((x - 20) ** 2 + (y - 14) ** 2) / 400.0
            v += lamp * 25.0 / (1.0 + d2)                                           # a lamp: a smooth bright blob
            v = v * gain + off
            row.append(clamp(v + rng.gauss(0, sigma)))
        out.append(row)
    return out


def write(path, img):
    with open(path, "wb") as f:
        f.write(bytes(v for r in img for v in r))


def main():
    out = sys.argv[1] if len(sys.argv) > 1 else os.path.dirname(os.path.abspath(__file__))
    L = base_scene(2026)   # the home view (dusk and night files)
    W2 = base_scene(7)     # another wall: the wall file is deliberately a DIFFERENT view from the dusk pair
    write(os.path.join(out, "wall_80x48.gray"),
          render(W2, lamp=0.0, window=1.0, relief_amp=2.2, cloth_dark=1.0, tilt=1.0, noise_seed=1, sigma=0.6))
    write(os.path.join(out, "ptz_dusk_lamp_ref.gray"),
          render(L, lamp=1.0, window=0.45, relief_amp=1.6, cloth_dark=0.5, tilt=0.2, noise_seed=2, sigma=0.5))
    write(os.path.join(out, "ptz_dusk_now.gray"),
          render(L, lamp=1.0, window=0.40, relief_amp=0.8, cloth_dark=0.3, tilt=0.2, noise_seed=3, sigma=0.5, relief_keep=0.9))
    write(os.path.join(out, "ptz_home_night_lamp.gray"),
          render(L, lamp=1.5, window=0.45, relief_amp=1.4, cloth_dark=0.4, tilt=0.0, noise_seed=4, sigma=0.7))


if __name__ == "__main__":
    main()
