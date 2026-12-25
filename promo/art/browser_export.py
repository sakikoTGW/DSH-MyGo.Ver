"""Capture an editable promo page to PNG with a headless Chromium build.

Single owner of browser discovery and screenshot capture for promotional
exports. `compose_poster.py` (and the draft study) import it; the PowerShell
export wrapper shells out to it, so no script keeps its own hard-coded browser
path or a shared, reusable profile directory.

CLI:
    python promo/art/browser_export.py --print-browser
    python promo/art/browser_export.py <page> <out.png> <width> <height> [scale]
"""
from __future__ import annotations

import argparse
import os
import shutil
import subprocess
import tempfile
from pathlib import Path

BROWSER_ENV = 'DSH_MYGO_EXPORT_BROWSER'
FALLBACK_PATHS = (
    Path(r'C:\Program Files\Google\Chrome\Application\chrome.exe'),
    Path(r'C:\Program Files\Microsoft\Edge\Application\msedge.exe'),
    Path(r'C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe'),
)


def _playwright_dir() -> Path | None:
    local = os.environ.get('LOCALAPPDATA')
    if local:
        candidate = Path(local) / 'ms-playwright'
        if candidate.is_dir():
            return candidate
    return None


def _first_match(root: Path, pattern: str) -> Path | None:
    matches = sorted(root.glob(pattern))
    return matches[-1] if matches else None


def resolve_browser() -> tuple[Path, str]:
    """Return (executable, flavour) for the first usable headless Chromium.

    Prefers Playwright's chrome-headless-shell: it is a console process built
    for screenshots, so callers get a real exit code instead of a GUI launcher
    that can return before the capture is written.
    """
    override = os.environ.get(BROWSER_ENV)
    if override:
        path = Path(override).expanduser()
        if not path.is_file():
            raise RuntimeError(f'{BROWSER_ENV} points at a missing file: {path}')
        return path, 'headless-shell' if 'headless-shell' in path.name else 'chromium'

    root = _playwright_dir()
    if root:
        shell = _first_match(root, 'chromium_headless_shell-*/chrome-headless-shell-win64/chrome-headless-shell.exe')
        if shell:
            return shell, 'headless-shell'
        chromium = _first_match(root, 'chromium-*/chrome-win64/chrome.exe')
        if chromium:
            return chromium, 'chromium'

    for name in ('chrome-headless-shell', 'chrome', 'msedge', 'chromium'):
        found = shutil.which(name)
        if found:
            return Path(found), 'headless-shell' if 'headless-shell' in name else 'chromium'

    for path in FALLBACK_PATHS:
        if path.is_file():
            return path, 'chromium'

    raise RuntimeError(
        'No headless Chromium found. Run `npx playwright install chromium` or set '
        f'{BROWSER_ENV} to a chrome-headless-shell / chrome executable.')


def capture(page: Path, out: Path, width: int, height: int, scale: float = 1,
            budget_ms: int = 5000, timeout: int = 180) -> Path:
    """Render `page` at width x height and write the screenshot to `out`."""
    page = Path(page).resolve()
    out = Path(out).resolve()
    if not page.is_file():
        raise RuntimeError(f'The page to capture is missing: {page}')
    out.parent.mkdir(parents=True, exist_ok=True)
    previous = out.stat().st_mtime_ns if out.exists() else None
    browser, flavour = resolve_browser()

    with tempfile.TemporaryDirectory(prefix='dsh-promo-profile-') as profile:
        args = [
            str(browser),
            '--headless', '--no-first-run', '--no-default-browser-check',
            '--disable-background-networking', '--disable-extensions', '--disable-gpu',
            '--hide-scrollbars', '--allow-file-access-from-files',
            f'--force-device-scale-factor={scale}',
            f'--window-size={width},{height}',
            f'--virtual-time-budget={budget_ms}',
            f'--user-data-dir={profile}',
            f'--screenshot={out}',
            page.as_uri(),
        ]
        result = subprocess.run(args, timeout=timeout,
                                stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)

    if result.returncode != 0:
        raise RuntimeError(f'{browser.name} exited {result.returncode} while capturing {page.name}.')
    if not out.is_file() or out.stat().st_size == 0:
        raise RuntimeError(f'{browser.name} did not write a screenshot for {page.name}.')
    if out.stat().st_mtime_ns == previous:
        raise RuntimeError(f'{browser.name} left a stale screenshot for {page.name}.')
    return out


def main() -> None:
    parser = argparse.ArgumentParser(description='Capture a promo page with headless Chromium.')
    parser.add_argument('--print-browser', action='store_true',
                        help='Print the resolved executable and flavour, then exit.')
    parser.add_argument('page', nargs='?', type=Path)
    parser.add_argument('output', nargs='?', type=Path)
    parser.add_argument('width', nargs='?', type=int)
    parser.add_argument('height', nargs='?', type=int)
    parser.add_argument('scale', nargs='?', type=float, default=1)
    options = parser.parse_args()

    if options.print_browser:
        browser, flavour = resolve_browser()
        print(f'{browser}\t{flavour}')
        return
    if not all((options.page, options.output, options.width, options.height)):
        parser.error('page, output, width and height are required without --print-browser')
    produced = capture(options.page, options.output, options.width, options.height, options.scale)
    print(f'EXPORTED {options.page} -> {produced}')


if __name__ == '__main__':
    main()
