"""Generate rich frosted liquid-glass aurora backdrops with micro-grain and light curtains.

Outputs:
  desktop/resources/splash/splash_bg_dark.png  (1280x800)
  desktop/resources/splash/splash_bg_light.png (1280x800)
"""
import math
from pathlib import Path
import random
from PIL import Image

W, H = 1280, 800


def _build_backdrop(base_rgb, glows, curtains, grain_amp: float, out_path: Path, seed: int) -> None:
    rng = random.Random(seed)
    sw, sh = W // 2, H // 2
    img = Image.new("RGB", (sw, sh))
    px = img.load()
    br, bg, bb = base_rgb

    for y in range(sh):
        ny = y / float(sh - 1)
        for x in range(sw):
            nx = x / float(sw - 1)
            r, g, b = br, bg, bb

            # Soft Gaussian radial aurora nebula blooms
            for gx, gy, rx, ry, col, strength, power in glows:
                dx = (nx - gx) / rx
                dy = (ny - gy) / ry
                d2 = dx * dx + dy * dy
                if d2 < 5.0:
                    t = math.exp(-d2 * power) * strength
                    cr, cg, cb = col
                    r = r * (1.0 - t) + cr * t
                    g = g * (1.0 - t) + cg * t
                    b = b * (1.0 - t) + cb * t

            # Diagonal liquid-aurora silk curtains (smooth sinusoidal light bands)
            for y0, amp, freq, phase, sigma, col_a, col_b, strength in curtains:
                yc = y0 + amp * math.sin(nx * freq + phase) + 0.03 * math.cos(nx * (freq * 1.9) - phase * 0.6)
                dy = (ny - yc) / sigma
                band = math.exp(-dy * dy * 1.45)
                # Fade gracefully near left/right edges so no hard border stops
                edge_fade = math.sin(max(0.0, min(1.0, nx)) * math.pi) ** 0.72
                t = band * edge_fade * strength
                if t > 0.001:
                    u = max(0.0, min(1.0, nx))
                    cr = col_a[0] * (1.0 - u) + col_b[0] * u
                    cg = col_a[1] * (1.0 - u) + col_b[1] * u
                    cb = col_a[2] * (1.0 - u) + col_b[2] * u
                    r = r * (1.0 - t) + cr * t
                    g = g * (1.0 - t) + cg * t
                    b = b * (1.0 - t) + cb * t

            # Delicate vignette for cinema glass focus depth
            vx = (nx - 0.5) * 2.0
            vy = (ny - 0.5) * 2.0
            vd2 = vx * vx + vy * vy
            if br < 128:
                vig = max(0.68, 1.0 - vd2 * 0.14)
                r *= vig
                g *= vig
                b *= vig
            else:
                vig = max(0.92, 1.0 - vd2 * 0.035)
                r *= vig
                g *= vig
                b *= vig

            px[x, y] = (
                max(0, min(255, int(r + 0.5))),
                max(0, min(255, int(g + 0.5))),
                max(0, min(255, int(b + 0.5))),
            )

    img = img.resize((W, H), Image.Resampling.BICUBIC)
    # Fine etched frosted-glass micro-grain + anti-banding triangular dither
    out_px = img.load()
    for y in range(H):
        for x in range(W):
            r, g, b = out_px[x, y]
            # Very subtle diagonal glass sheen hairline modulation + micro-frost
            d = (rng.random() + rng.random() - 1.0) * grain_amp
            out_px[x, y] = (
                max(0, min(255, int(r + d + 0.5))),
                max(0, min(255, int(g + d + 0.5))),
                max(0, min(255, int(b + d + 0.5))),
            )

    out_path.parent.mkdir(parents=True, exist_ok=True)
    img.save(out_path, format="PNG", optimize=True)
    print(f"Wrote {out_path} ({out_path.stat().st_size} bytes)")


def main() -> None:
    root = Path(__file__).resolve().parent.parent / "resources" / "splash"
    _build_backdrop(
        base_rgb=(5.0, 7.0, 12.0),
        glows=[
            (0.16, 0.18, 0.44, 0.48, (38.0, 178.0, 232.0), 0.25, 1.30),
            (0.28, 0.34, 0.38, 0.42, (42.0, 206.0, 152.0), 0.16, 1.50),
            (0.84, 0.78, 0.46, 0.52, (220.0, 176.0, 56.0), 0.24, 1.25),
            (0.50, 0.43, 0.24, 0.34, (246.0, 218.0, 134.0), 0.19, 1.75),
            (0.50, 0.43, 0.36, 0.48, (56.0, 189.0, 248.0), 0.11, 1.80),
        ],
        curtains=[
            (0.36, -0.075, 4.1, 0.3, 0.085, (56.0, 189.0, 248.0), (52.0, 211.0, 153.0), 0.16),
            (0.49, 0.068, 3.6, 1.2, 0.070, (52.0, 211.0, 153.0), (246.0, 223.0, 138.0), 0.15),
            (0.60, -0.045, 5.0, 2.5, 0.055, (212.0, 175.0, 55.0), (255.0, 242.0, 198.0), 0.10),
        ],
        grain_amp=2.6,
        out_path=root / "splash_bg_dark.png",
        seed=108,
    )
    _build_backdrop(
        base_rgb=(246.0, 241.0, 232.0),
        glows=[
            (0.16, 0.18, 0.46, 0.52, (98.0, 202.0, 240.0), 0.24, 1.30),
            (0.30, 0.32, 0.38, 0.42, (110.0, 216.0, 180.0), 0.16, 1.50),
            (0.84, 0.78, 0.48, 0.54, (232.0, 192.0, 88.0), 0.28, 1.25),
            (0.50, 0.43, 0.26, 0.36, (255.0, 252.0, 240.0), 0.65, 1.75),
        ],
        curtains=[
            (0.37, -0.070, 4.1, 0.3, 0.090, (110.0, 206.0, 242.0), (120.0, 222.0, 188.0), 0.18),
            (0.50, 0.064, 3.6, 1.2, 0.072, (124.0, 220.0, 186.0), (238.0, 206.0, 118.0), 0.17),
            (0.61, -0.042, 5.0, 2.5, 0.056, (226.0, 190.0, 96.0), (255.0, 248.0, 226.0), 0.14),
        ],
        grain_amp=1.9,
        out_path=root / "splash_bg_light.png",
        seed=212,
    )


if __name__ == "__main__":
    main()
