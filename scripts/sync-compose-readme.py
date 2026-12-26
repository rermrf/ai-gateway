#!/usr/bin/env python3
"""Keep the README's copyable, offline deployment block identical to compose.yaml."""
import argparse
from pathlib import Path

parser = argparse.ArgumentParser()
parser.add_argument('--check', action='store_true')
args = parser.parse_args()
root = Path(__file__).resolve().parents[1]
readme = root / 'README.md'
text = readme.read_text(encoding='utf-8')
begin = '<!-- compose:begin -->\n'
end = '<!-- compose:end -->'
if text.count(begin) != 1 or text.count(end) != 1:
    raise SystemExit('Expected a single compose block in README.md')
start = text.index(begin) + len(begin)
stop = text.index(end, start)
content = (root / 'compose.yaml').read_text(encoding='utf-8')
updated = text[:start] + '```yaml\n' + content + '```\n' + text[stop:]
if args.check and text != updated:
    raise SystemExit('Run ./scripts/sync-compose-readme.py to update the README')
if not args.check:
    readme.write_text(updated, encoding='utf-8')
