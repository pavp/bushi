#!/usr/bin/env python3
"""Print the hc keys that move a dialog's cursor (❯) to the first option matching argv[1], then enter.

Reads the terminal screen on stdin, keeping each line's first column so a side pane after a │ is
dropped; exits 1 when there is no cursor or no matching option in its block.
"""
import re
import sys

want = re.compile(sys.argv[1])
lines = [re.sub(r"^[\s│]+", "", l).split("│")[0].rstrip() for l in sys.stdin]
cur = max((i for i, l in enumerate(lines) if l.startswith("❯")), default=None)
if cur is None:
    sys.exit(1)
lo = hi = cur
while lo > 0 and lines[lo - 1]:
    lo -= 1
while hi + 1 < len(lines) and lines[hi + 1]:
    hi += 1
block = [(i, re.sub(r"^❯\s*", "", lines[i])) for i in range(lo, hi + 1)]
if any(re.match(r"\d+\.\s", t) for _, t in block):
    block = [(i, re.sub(r"^\d+\.\s+", "", t)) for i, t in block if re.match(r"\d+\.\s", t)]
pos = [i for i, _ in block]
hits = [k for k, (_, t) in enumerate(block) if want.search(t)]
if not hits or cur not in pos:
    sys.exit(1)
d = hits[0] - pos.index(cur)
print(" ".join(["down"] * d + ["up"] * -d + ["enter"]))
