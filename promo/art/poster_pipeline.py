"""Validate poster copy, prepare artwork and export the PNGs.

Single implementation for the campaign poster (`promo/poster.html`):
`compose_poster.py` is the CLI, `browser_export.py` owns the screenshot, and
this module owns the copy checks, artwork preparation and delivery sizes.
"""
from __future__ import annotations

import hashlib
import json
from html.parser import HTMLParser
from pathlib import Path

from PIL import Image, ImageEnhance, ImageDraw, PngImagePlugin

from browser_export import capture

PAPER = (244, 243, 237)
FORBIDDEN = (
    '原创翻刻台概念图', '非软件界面截图', '非官方发行',
    '未签名验证构建', '以下并非当前完成声明',
    'ORIGINAL 3D ART', 'AUTHENTIC BUILD EVIDENCE',
)
GOALS = (
    '完全抛弃 Chromium在 MyGo 中逐像素重绘 DSH',
    '协议层直接兼容原有生态',
    '更强而有效的交互表达与反馈',
    '接口为官方的超集',
)
PROJECT_URL = 'https://github.com/sakikoTGW/DSH-MyGo.Ver'


class PosterText(HTMLParser):
    def __init__(self):
        super().__init__()
        self.in_body = False
        self.copy = []
        self.links = []

    def handle_starttag(self, tag, attrs):
        if tag == 'body':
            self.in_body = True
        if tag == 'a':
            self.links.append(dict(attrs).get('href'))

    def handle_data(self, value):
        if self.in_body and value.strip():
            self.copy.append(value.strip())


def validate_poster_copy(copy):
    for note in FORBIDDEN:
        if note.casefold() in copy.casefold():
            raise ValueError('Move production and acceptance notes to project documentation: ' + note)


def check_copy(promo: Path):
    parser = PosterText()
    parser.feed((promo / 'poster.html').read_text(encoding='utf8'))
    copy = ''.join(parser.copy)
    validate_poster_copy(copy)
    assert '重写目标' in copy, 'The four requirements must be marked as goals.'
    for goal in GOALS:
        assert goal in copy, 'A required goal was lost or changed: ' + goal
    assert PROJECT_URL in parser.links
    return parser.copy


def prepare(promo: Path, art: Path):
    """Recompose the two raster inputs from the artwork sources."""
    source = art / 'redraw-type-render.png'
    with Image.open(source) as image:
        assert image.size == (2160, 1480), image.size
        image = ImageEnhance.Color(image.convert('RGB')).enhance(.85)
        image = ImageEnhance.Brightness(image).enhance(1.075)
        # The artwork's top and bottom are empty material, so the paper field
        # can continue across the sheet without a rectangular picture boundary.
        mask = Image.new('L', image.size, 255)
        draw = ImageDraw.Draw(mask)
        for y in range(200):
            t = y / 199
            smooth = t*t*(3-2*t)
            draw.line((0, y, 2160, y), fill=round(smooth*255))
        for y in range(180):
            t = y / 179
            smooth = t*t*(3-2*t)
            draw.line((0, 1479-y, 2160, 1479-y), fill=round(smooth*255))
        field = Image.new('RGB', image.size, PAPER)
        field.paste(image, (0, 0), mask)
        field.save(art / 'redraw-type-2x.png', optimize=True)
    with Image.open(promo / 'assets/shot-session.png') as screenshot:
        assert screenshot.size == (2172, 1257), screenshot.size
        # Exact source pixels. The rail and upstream logo are outside the crop.
        screenshot.crop((704, 420, 1872, 1059)).save(art / 'workflow-crop.png', optimize=True)


def export(promo: Path, art: Path):
    """Render the editable HTML at 2x and derive the 1080x1350 delivery PNG."""
    master = promo / 'poster-2x.png'
    capture(promo / 'poster.html', master, 1080, 1350, scale=2)

    with Image.open(master) as image:
        assert image.size == (2160, 2700), ('Unexpected export size', image.size)
        image = image.convert('RGB')
        metadata = PngImagePlugin.PngInfo()
        metadata.add_text('Title', 'DSH-MyGo / 重绘')
        metadata.add_text('Artwork', 'Original variable-pressure letter outlines; recomposed from the existing tracing-table scene, satin platen, lifted film construction, and stylus.')
        metadata.add_text('Screenshot', 'Authentic crop of promo/assets/shot-session.png: (704,420)-(1872,1059). Example workflow state, not overall project acceptance.')
        metadata.add_text('Attribution', 'Conversations, traces, terminal, files, subagents and scheduling are existing DSH capabilities; this project is the Go + MyGo Windows desktop implementation and its DSH runtime integration.')
        metadata.add_text('Goals', 'Prospective requirements: abandon Chromium and pixel redraw DSH in MyGo; protocol-level ecosystem compatibility; stronger effective interaction feedback; interface/API superset.')
        metadata.add_text('Fonts', 'Noto Sans SC Medium; Manrope; IBM Plex Serif Italic. Bundled SIL Open Font Licenses retained.')
        image.save(master, optimize=True, dpi=(300, 300), pnginfo=metadata)
        image.resize((1080, 1350), Image.Resampling.LANCZOS).save(promo / 'poster.png', optimize=True, dpi=(300, 300), pnginfo=metadata)


def report(promo: Path, art: Path, copy):
    payload = {
        'size': [1080, 1350], 'master': [2160, 2700],
        'composition': 'Original contour lettering and recomposed tracing-table geometry; editable HTML copy.',
        'future_goal_count': len(GOALS), 'current_screenshot_crops': 1,
        'screenshot_source_crop': [704, 420, 1872, 1059],
        'letterform_source_sha256': hashlib.sha256((art / 'letterforms.py').read_bytes()).hexdigest(),
        'hero_sha256': hashlib.sha256((art / 'redraw-type-2x.png').read_bytes()).hexdigest(),
        'visible_copy': copy,
        'browser_layout_check': 'Use check_design on poster.html at 1080x1350; raster artwork also requires visual review.',
        'requires_visual_review': True,
    }
    (art / 'layout-check.json').write_text(json.dumps(payload, ensure_ascii=False, indent=2), encoding='utf8')
    print(json.dumps(payload, ensure_ascii=False))


def run(promo: Path, art: Path | None = None, prepare_only: bool = False):
    promo = Path(promo).resolve()
    art = Path(art).resolve() if art else promo / 'art'
    prepare(promo, art)
    copy = check_copy(promo)
    if not prepare_only:
        export(promo, art)
    report(promo, art, copy)
