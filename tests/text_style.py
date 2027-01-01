"""Enforce short ASCII hyphens in maintained text, including release notes.
Usage from the project root: python -B tests/text_style.py
"""
from pathlib import Path
import re
import sys

ROOT = Path(__file__).resolve().parents[1]
# Preserve the mathematical minus, signed readings and diagram lines.
DASH = re.compile(r"[\U00002010-\U00002015]|\\u201[0-5]|&(?:[mn]dash|#(?:8208|8209|821[0-3])|#x201[0-5]);", re.I)
TYPES = {'.md', '.go', '.py', '.ps1', '.tcl', '.v', '.sv', '.xdc', '.dts', '.js',
         '.html', '.css', '.json', '.yaml', '.yml', '.txt', '.sh'}
EXCLUDE = {'vendor', 'stock', 'library', 'fonts', 'data', '__pycache__', '.git'}

def check():
    paths = list(ROOT.glob('*.md'))
    for folder in ('sw', 'tests', 'build', 'board', 'rtl', 'linux', 'github-draft', 'docs', '.github'):
        for p in (ROOT / folder).rglob('*'):
            if any(part in EXCLUDE for part in p.relative_to(ROOT).parts):
                continue
            if (p.suffix in TYPES or p.parent.name == 'linux') and p.is_file() and not p.is_symlink():
                paths.append(p)
    errors = 0
    for p in sorted(paths):
        for i, line in enumerate(p.read_text(encoding='utf-8-sig').splitlines(), 1):
            if DASH.search(line):
                print(f"{p.relative_to(ROOT)}:{i}: use ASCII hyphen (-)", file=sys.stderr)
                errors += 1
    if errors:
        raise SystemExit(1)
    print(f"PASS short hyphens in {len(paths)} source and documentation files")

if __name__ == '__main__':
    check()
