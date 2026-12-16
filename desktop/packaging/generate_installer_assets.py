"""Generate hi-DPI Frosted Pearl Ivory & Smoked Obsidian wizard imagery for AuroraPlay.iss."""
import math
import os
from PIL import Image, ImageDraw, ImageFilter, ImageFont

ASSETS_DIR = os.path.join(os.path.dirname(os.path.abspath(__file__)), "assets")
MASTER_ICON_PATH = os.path.normpath(
    os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "resources", "icons", "auroraplay_master.png")
)
os.makedirs(ASSETS_DIR, exist_ok=True)


def cubic_bezier(p0, p1, p2, p3, steps=40):
    pts = []
    for i in range(steps + 1):
        t = i / steps
        mt = 1.0 - t
        x = mt**3 * p0[0] + 3 * mt**2 * t * p1[0] + 3 * mt * t**2 * p2[0] + t**3 * p3[0]
        y = mt**3 * p0[1] + 3 * mt**2 * t * p1[1] + 3 * mt * t**2 * p2[1] + t**3 * p3[1]
        pts.append((x, y))
    return pts


def draw_radial_glow(canvas: Image.Image, cx: int, cy: int, rad: int, rgb: tuple[int, int, int], peak_alpha: int):
    w, h = canvas.size
    overlay = Image.new("RGBA", (w, h), (0, 0, 0, 0))
    od = ImageDraw.Draw(overlay)
    od.ellipse([cx - rad, cy - rad, cx + rad, cy + rad], fill=(rgb[0], rgb[1], rgb[2], peak_alpha))
    overlay = overlay.filter(ImageFilter.GaussianBlur(radius=int(rad * 0.42)))
    return Image.alpha_composite(canvas, overlay)


def draw_aurora_crest(base: Image.Image, cx: int, cy: int, size: int, dark_bg: bool):
    # Prefer crisp 1024px Obsidian Aurora Prism master icon for exact 1:1 desktop/EXE brand parity
    if os.path.exists(MASTER_ICON_PATH):
        icon = Image.open(MASTER_ICON_PATH).convert("RGBA").resize((size, size), Image.Resampling.LANCZOS)
        base.paste(icon, (cx - size // 2, cy - size // 2), icon)
        return

    # Vector fallback if master icon raster is unavailable
    scale = 2
    box = size * scale
    tile = Image.new("RGBA", (box, box), (0, 0, 0, 0))
    td = ImageDraw.Draw(tile)

    rad = int(box * 0.28)
    # Dark Obsidian square crest badge (#1E1A12 -> #090A0E gradient look)
    for y in range(box):
        t = y / max(1, box - 1)
        r = int(30 * (1 - t) + 9 * t)
        g = int(26 * (1 - t) + 10 * t)
        b = int(18 * (1 - t) + 14 * t)
        td.line([(0, y), (box, y)], fill=(r, g, b, 255))

    mask = Image.new("L", (box, box), 0)
    md = ImageDraw.Draw(mask)
    md.rounded_rectangle([2, 2, box - 3, box - 3], radius=rad, fill=255)
    rounded = Image.new("RGBA", (box, box), (0, 0, 0, 0))
    rounded.paste(tile, (0, 0), mask)
    rd = ImageDraw.Draw(rounded)
    # Gold prism rim & top specular highlight strictly along straight top edge
    rd.rounded_rectangle([2, 2, box - 3, box - 3], radius=rad, outline=(230, 195, 90, 190), width=max(2, scale))
    rd.line([(rad, 4), (box - rad, 4)], fill=(255, 245, 209, 165), width=max(2, scale))

    # Emblem curves mapped from AuroraCrest.qml 108x108 coordinate space
    pad = int(box * 0.12)
    em_w = box - pad * 2
    s = em_w / 108.0

    def pt(gx, gy):
        return (pad + gx * s, pad + gy * s)

    # Top Aurora Ribbon (Cyan -> Emerald -> Gold simulated via multi-stop glow/emerald fill)
    top_poly = (
        cubic_bezier(pt(26, 28), pt(44, 16), pt(66, 24), pt(85, 48))
        + cubic_bezier(pt(85, 48), pt(70, 40), pt(50, 35), pt(34, 42))
    )
    # Create gradient layer clipped to top ribbon
    g_top = Image.new("RGBA", (box, box), (0, 0, 0, 0))
    gtd = ImageDraw.Draw(g_top)
    for x in range(box):
        t = max(0.0, min(1.0, (x - pad) / max(1, em_w)))
        if t < 0.52:
            k = t / 0.52
            c = (int(56 * (1 - k) + 52 * k), int(189 * (1 - k) + 211 * k), int(248 * (1 - k) + 153 * k), 255)
        else:
            k = (t - 0.52) / 0.48
            c = (int(52 * (1 - k) + 246 * k), int(211 * (1 - k) + 223 * k), int(153 * (1 - k) + 138 * k), 255)
        gtd.line([(x, 0), (x, box)], fill=c)
    top_mask = Image.new("L", (box, box), 0)
    ImageDraw.Draw(top_mask).polygon(top_poly, fill=255)
    rounded.paste(g_top, (0, 0), top_mask)

    # Lower Deep Gold Ribbon
    low_poly = (
        cubic_bezier(pt(26, 80), pt(44, 92), pt(66, 84), pt(85, 60))
        + cubic_bezier(pt(85, 60), pt(70, 68), pt(50, 73), pt(34, 66))
    )
    rd.polygon(low_poly, fill=(198, 152, 42, 255))

    # Center Metallic Gold Wing
    mid_poly = [pt(34, 31), pt(84, 54), pt(34, 77)] + cubic_bezier(pt(34, 77), pt(39, 63), pt(39, 45), pt(34, 31))
    g_mid = Image.new("RGBA", (box, box), (0, 0, 0, 0))
    gmd = ImageDraw.Draw(g_mid)
    for x in range(box):
        t = max(0.0, min(1.0, (x - pad) / max(1, em_w)))
        c = (int(255 * (1 - t) + 212 * t), int(247 * (1 - t) + 175 * t), int(214 * (1 - t) + 55 * t), 255)
        gmd.line([(x, 0), (x, box)], fill=c)
    mid_mask = Image.new("L", (box, box), 0)
    ImageDraw.Draw(mid_mask).polygon(mid_poly, fill=255)
    rounded.paste(g_mid, (0, 0), mid_mask)

    # Dark inner core triangle
    rd.polygon([pt(39, 42), pt(67, 54), pt(39, 66)], fill=(10, 11, 16, 255))

    final_badge = rounded.resize((size, size), Image.Resampling.LANCZOS)
    base.paste(final_badge, (cx - size // 2, cy - size // 2), final_badge)


def load_font(names, size):
    fonts_dir = r"C:\Windows\Fonts"
    for n in names:
        p = os.path.join(fonts_dir, n)
        if os.path.exists(p):
            return ImageFont.truetype(p, size)
    return ImageFont.load_default()


def build_sidebar(out_name: str, dark: bool):
    w, h = 328, 628
    bg_col = (9, 11, 16, 255) if dark else (244, 241, 234, 255)
    img = Image.new("RGBA", (w, h), bg_col)

    # Ambient Aurora & Gold Glow Orbs
    img = draw_radial_glow(img, w - 35, 95, 190, (212, 175, 55), 88 if dark else 76)
    img = draw_radial_glow(img, 35, h - 135, 195, (56, 189, 248), 54 if dark else 48)
    img = draw_radial_glow(img, 145, h - 85, 160, (52, 211, 153), 44 if dark else 38)

    # Crisp 48px Architectural Grid Mesh
    grid = Image.new("RGBA", (w, h), (0, 0, 0, 0))
    gd = ImageDraw.Draw(grid)
    line_col = (255, 255, 255, 12) if dark else (15, 23, 42, 11)
    for gx in range(0, w, 48):
        gd.line([(gx, 0), (gx, h)], fill=line_col, width=1)
    for gy in range(0, h, 48):
        gd.line([(0, gy), (w, gy)], fill=line_col, width=1)
    img = Image.alpha_composite(img, grid)

    # Center Liquid Glass Card Plate
    card = Image.new("RGBA", (w, h), (0, 0, 0, 0))
    cd = ImageDraw.Draw(card)
    card_box = [28, 124, w - 28, h - 134]
    cd.rounded_rectangle(
        card_box,
        radius=26,
        fill=(22, 25, 36, 190) if dark else (255, 255, 255, 185),
        outline=(212, 175, 55, 125) if dark else (198, 150, 34, 115),
        width=2,
    )
    img = Image.alpha_composite(img, card)

    # Right-edge hairline separator cleanly blending sidebar into wizard page
    edge_col = (255, 255, 255, 22) if dark else (198, 150, 34, 52)
    ImageDraw.Draw(img).line([(w - 1, 0), (w - 1, h)], fill=edge_col, width=1)

    # Aurora Ribbon Crest centered inside card
    draw_aurora_crest(img, w // 2, 232, 92, dark)

    # Typography
    draw = ImageDraw.Draw(img)
    f_bold = load_font(["seguisb.ttf", "segoeuib.ttf", "arialbd.ttf"], 28)
    f_tag = load_font(["seguisb.ttf", "segoeui.ttf", "arial.ttf"], 13)
    f_pill = load_font(["consolab.ttf", "seguisb.ttf", "arialbd.ttf"], 11)

    text_main = (248, 250, 252, 255) if dark else (17, 24, 39, 255)
    text_gold = (250, 227, 156, 255) if dark else (150, 106, 8, 255)
    text_sub = (148, 163, 184, 255) if dark else (71, 85, 105, 255)

    # Centered "Aurora · Play"
    p1 = "Aurora "
    p2 = "· "
    p3 = "Play"
    w1 = draw.textlength(p1, font=f_bold)
    w2 = draw.textlength(p2, font=f_bold)
    w3 = draw.textlength(p3, font=f_bold)
    tot = w1 + w2 + w3
    sx = (w - tot) / 2.0
    draw.text((sx, 298), p1, font=f_bold, fill=text_main)
    draw.text((sx + w1, 298), p2, font=f_bold, fill=text_gold)
    draw.text((sx + w1 + w2, 298), p3, font=f_bold, fill=text_gold)

    sub = "Private 4K Cinema Theater"
    sw = draw.textlength(sub, font=f_tag)
    draw.text(((w - sw) / 2.0, 338), sub, font=f_tag, fill=text_sub)

    # Auric Pill Badge composited properly via RGBA overlay so transparency looks clean
    pill_txt = "NATIVE LIBMPV • MULTI-BOT STREAMING"
    pw = draw.textlength(pill_txt, font=f_pill) + 28
    px0 = int((w - pw) / 2.0)
    pill_y = 392
    pill_layer = Image.new("RGBA", (w, h), (0, 0, 0, 0))
    pd = ImageDraw.Draw(pill_layer)
    pd.rounded_rectangle(
        [px0, pill_y, int(px0 + pw), pill_y + 28],
        radius=14,
        fill=(212, 175, 55, 42) if dark else (250, 227, 156, 130),
        outline=(212, 175, 55, 165) if dark else (181, 137, 29, 145),
        width=1,
    )
    img = Image.alpha_composite(img, pill_layer)
    draw = ImageDraw.Draw(img)
    draw.text((px0 + 14, pill_y + 8), pill_txt, font=f_pill, fill=text_gold)

    # Bottom footer subtle label
    foot = "DESKTOP EDITION"
    fw = draw.textlength(foot, font=f_pill)
    draw.text(((w - fw) / 2.0, h - 54), foot, font=f_pill, fill=text_sub)

    img.save(os.path.join(ASSETS_DIR, out_name), "PNG")


def build_header_badge(out_name: str, dark: bool):
    size = 110
    img = Image.new("RGBA", (size, size), (0, 0, 0, 0))
    draw_aurora_crest(img, size // 2, size // 2, 92, dark)
    img.save(os.path.join(ASSETS_DIR, out_name), "PNG")


if __name__ == "__main__":
    build_sidebar("wizard_sidebar_light.png", dark=False)
    build_sidebar("wizard_sidebar_dark.png", dark=True)
    build_header_badge("wizard_header_light.png", dark=False)
    build_header_badge("wizard_header_dark.png", dark=True)
    print("Generated AuroraPlay installer assets in", ASSETS_DIR)
