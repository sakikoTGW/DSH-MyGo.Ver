"""Export the DSH-MyGo campaign poster from its editable HTML.

Scene:   blender --background --python promo/art/build_letterpress.py
Prepare: python promo/art/compose_poster.py --prepare
Export:  python promo/art/compose_poster.py
"""
import argparse
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))

from poster_pipeline import run  # noqa: E402  (path bootstrap must run first)

if __name__ == '__main__':
    parser = argparse.ArgumentParser()
    parser.add_argument('--prepare', action='store_true')
    options = parser.parse_args()
    run(HERE.parent, prepare_only=options.prepare)
