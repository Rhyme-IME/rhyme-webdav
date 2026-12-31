"""生成应用图标：“中”字键帽外环绕两支同步箭头。小尺寸省略键帽上的细节，保证 16px 仍能辨认。

用法：uv run --with resvg-py --with pillow python icon.py
"""
import io
import math

import resvg_py
from PIL import Image

SIZES = [16, 20, 24, 32, 40, 48, 64, 128, 256]


def point(angle, radius):
    a = math.radians(angle)
    return 128 + radius * math.cos(a), 128 + radius * math.sin(a)


def arrow(start, radius, width, head, sweep):
    """从 start 度起顺时针的弧线，末端带三角箭头。"""
    end = start + sweep
    (x0, y0), (x1, y1) = point(start, radius), point(end, radius)
    tip = point(end + math.degrees(head * 1.25 / radius), radius)
    outer, inner = point(end - 1, radius + head), point(end - 1, radius - head)
    corners = " ".join(f"{x:.1f},{y:.1f}" for x, y in (outer, tip, inner))
    return (
        f'<path d="M{x0:.1f} {y0:.1f}A{radius} {radius} 0 0 1 {x1:.1f} {y1:.1f}" fill="none" stroke="#fff" '
        f'stroke-width="{width}" stroke-linecap="round"/>'
        f'<polygon points="{corners}" fill="#fff" stroke="#fff" stroke-width="6" stroke-linejoin="round"/>'
    )


def svg(small):
    if small:
        ring = arrow(200, 70, 25, 32, 112) + arrow(20, 70, 25, 32, 112)
        key = '<rect x="104" y="104" width="48" height="48" rx="12" fill="#fff"/>'
    else:
        ring = arrow(200, 82, 17, 23, 122) + arrow(20, 82, 17, 23, 122)
        key = (
            '<rect x="87" y="91" width="82" height="82" rx="19" fill="#0b3f86" opacity=".35"/>'
            '<rect x="87" y="84" width="82" height="82" rx="19" fill="#fff"/>'
            # “中”字用线条绘制，不依赖生成时所在系统的字体。
            '<path d="M108 111h40v24h-40zM128 98v54" fill="none" stroke="#1769d2" stroke-width="9" '
            'stroke-linecap="round" stroke-linejoin="round"/>'
        )
    return (
        '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 256 256"><defs>'
        '<linearGradient id="g" x1="0" y1="0" x2="1" y2="1"><stop stop-color="#38a0f5"/><stop offset="1" stop-color="#1450b8"/></linearGradient>'
        f'</defs><rect x="8" y="8" width="240" height="240" rx="56" fill="url(#g)"/>{ring}{key}</svg>'
    )


def render(size):
    data = resvg_py.svg_to_bytes(svg_string=svg(size <= 24), width=size, height=size)
    return Image.open(io.BytesIO(bytes(data))).convert("RGBA")


if __name__ == "__main__":
    for path in ("icon.svg", "../../web/public/icon.svg"):
        open(path, "w", encoding="utf-8").write(svg(False))
    images = [render(size) for size in SIZES]
    images[-1].save("icon.ico", sizes=[(s, s) for s in SIZES], append_images=images[:-1])
    images[-1].save("icon.png")
