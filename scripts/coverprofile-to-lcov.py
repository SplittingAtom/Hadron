#!/usr/bin/env python3
"""Convert a Go cover profile to lcov, with repo-relative paths.

Usage: coverprofile-to-lcov.py coverage.out > go.lcov

CI feeds the result to diff-cover, which checks the coverage of the lines a
pull request changes. A line counts as covered when any block that spans it
was executed.
"""
import re
import sys
from collections import defaultdict


def module_path(gomod="go.mod"):
    with open(gomod, encoding="utf-8") as f:
        for line in f:
            if line.startswith("module "):
                return line.split()[1]
    raise SystemExit("no module line in go.mod")


BLOCK = re.compile(r"^(.+):(\d+)\.\d+,(\d+)\.\d+ \d+ (\d+)$")


def convert(profile_lines, module):
    files = defaultdict(dict)
    for raw in profile_lines:
        m = BLOCK.match(raw.strip())
        if not m:
            continue  # the "mode:" header, blank lines
        path, start, end, count = m.group(1), int(m.group(2)), int(m.group(3)), int(m.group(4))
        if path.startswith(module + "/"):
            path = path[len(module) + 1:]
        hits = files[path]
        for line in range(start, end + 1):
            hits[line] = max(hits.get(line, 0), count)
    out = []
    for path in sorted(files):
        out.append("SF:" + path)
        for line in sorted(files[path]):
            out.append("DA:%d,%d" % (line, files[path][line]))
        out.append("end_of_record")
    return "\n".join(out) + "\n"


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit(__doc__)
    with open(sys.argv[1], encoding="utf-8") as f:
        sys.stdout.write(convert(f, module_path()))
