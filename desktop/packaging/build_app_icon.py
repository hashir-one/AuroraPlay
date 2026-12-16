"""Build Windows 11 multi-resolution ICO and Hi-DPI PNG icons from Obsidian Aurora Prism art."""
import argparse
import os
import sys
from PIL import Image, ImageDraw, ImageFilter

ICONS_DIR = os.path.normpath(
    os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "resources", "icons")
)
MASTER_PATH = os.path.join(ICONS_DIR, "auroraplay_master.png")
ICO_PATH = os.path.join(ICONS_DIR, "auroraplay.ico")
ICO_SIZES = [256, 128, 64, 48, 32, 24, 16]


def render_squircle_master(src_path: str, out_size: int = 1024, zoom: float = 1.14) -> Image.Image:
    """Crop, 2x-supersample mask into a Windows 11 squircle, and apply a gold glass bevel rim."""
    src = Image.open(src_path).convert("RGBA")
    w, h = src.size
    if zoom > 1.0:
        cw, ch = int(round(w / zoom)), int(round(h / zoom))
        x0, y0 = (w - cw) // 2, (h - ch) // 2
        src = src.crop((x0, y0, x0 + cw, y0 + ch))

    ss = out_size * 2
    pad = int(round(ss * 0.04))
    box = ss - pad * 2
    rad = int(round(box * 0.255))
    fitted = src.resize((box, box), Image.Resampling.LANCZOS)

    mask = Image.new("L", (ss, ss), 0)
    ImageDraw.Draw(mask).rounded_rectangle(
        [pad, pad, ss - pad - 1, ss - pad - 1],
        radius=rad,
        fill=255,
    )

    canvas = Image.new("RGBA", (ss, ss), (0, 0, 0, 0))
    canvas.paste(fitted, (pad, pad))
    masked = Image.new("RGBA", (ss, ss), (0, 0, 0, 0))
    masked.paste(canvas, (0, 0), mask)

    # Subtle chamfered champagne-gold perimeter rim and top edge glass catch
    rim = Image.new("RGBA", (ss, ss), (0, 0, 0, 0))
    rd = ImageDraw.Draw(rim)
    rd.rounded_rectangle(
        [pad + 2, pad + 2, ss - pad - 3, ss - pad - 3],
        radius=rad - 2,
        outline=(246, 223, 138, 155),
        width=max(4, ss // 192),
    )
    rd.line(
        [(pad + rad, pad + 5), (ss - pad - rad, pad + 5)],
        fill=(255, 250, 232, 145),
        width=max(3, ss // 240),
    )

    return Image.alpha_composite(masked, rim).resize((out_size, out_size), Image.Resampling.LANCZOS)


def resize_mip(master: Image.Image, sz: int) -> Image.Image:
    """Downsample cleanly with gentle micro-contrast hint for small Windows taskbar/list sizes."""
    out = master.resize((sz, sz), Image.Resampling.LANCZOS)
    if sz <= 32:
        r, g, b, a = out.split()
        rgb = Image.merge("RGB", (r, g, b)).filter(
            ImageFilter.UnsharpMask(radius=0.65, percent=38 if sz <= 24 else 24, threshold=3)
        )
        r2, g2, b2 = rgb.split()
        out = Image.merge("RGBA", (r2, g2, b2, a))
    return out


def build_all(master_img: Image.Image) -> None:
    os.makedirs(ICONS_DIR, exist_ok=True)
    master_img.save(MASTER_PATH, "PNG", optimize=True)

    mips = []
    for sz in ICO_SIZES:
        mip = resize_mip(master_img, sz)
        out_png = os.path.join(ICONS_DIR, f"auroraplay_{sz}.png")
        mip.save(out_png, "PNG", optimize=True)
        mips.append(mip)

    mips[0].save(
        ICO_PATH,
        format="ICO",
        sizes=[(sz, sz) for sz in ICO_SIZES],
        append_images=mips[1:],
    )
    print(f"Built {MASTER_PATH}, {len(mips)} PNG sizes, and {ICO_PATH}")


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--source", help="Optional raw studio render JPG/PNG to crop into auroraplay_master.png")
    parser.add_argument("--zoom", type=float, default=1.14, help="Tightening zoom crop before squircle masking")
    args = parser.parse_args()

    if args.source:
        if not os.path.exists(args.source):
            print(f"Source image not found: {args.source}", file=sys.stderr)
            return 1
        master = render_squircle_master(args.source, out_size=1024, zoom=args.zoom)
    else:
        if not os.path.exists(MASTER_PATH):
            print(f"Missing master icon at {MASTER_PATH}; pass --source to initialize.", file=sys.stderr)
            return 1
        master = Image.open(MASTER_PATH).convert("RGBA")
        if master.size != (1024, 1024):
            master = master.resize((1024, 1024), Image.Resampling.LANCZOS)

    build_all(master)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
