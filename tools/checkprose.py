#!/usr/bin/env python3
"""checkprose.py: the house style of the documents, in two counted rules.

    python3 -I tools/checkprose.py <file.md>...

A sentence has at most 25 words, and no text has an em dash. A fenced
block, an indented block, a heading and the rule line of a table are not
prose. A list item and a table cell each start a sentence. A code span is
one word. A link counts as its text. It exits 1 on a fault.
"""
import re
import sys

END = re.compile(r"(?<=[.!?])[\"')\]*]*\s+(?=[\"'(\[`*A-Z0-9])")
ITEM = re.compile(r"(?:[-*+]|\d+\.|>)\s+(.*)")
RULE = re.compile(r"\|?[-: |]+\|?")


def sentences(path):
    out, para, start, fence = [], [], 0, False

    def flush():
        for s in END.split(" ".join(para)) if para else []:
            out.append((start, s.strip()))
        para.clear()

    for n, raw in enumerate(open(path, encoding="utf-8"), 1):
        raw = raw.rstrip("\n")
        s = raw.strip()
        if s.startswith("```"):
            flush()
            fence = not fence
            continue
        if fence or (raw.startswith("    ") and not para):
            continue
        if not s or s.startswith("#") or RULE.fullmatch(s):
            flush()
            continue
        row = s.startswith("|")
        for cell in [c.strip() for c in s.strip("|").split("|")] if row else [s]:
            m = ITEM.match(cell)
            if m or row:
                flush()
            if not para:
                start = n
            para.append(m.group(1) if m else cell)
            if row:
                flush()
    flush()
    return out


def words(s):
    s = re.sub(r"`[^`]*`", "CODE", s)
    s = re.sub(r"\[([^\]]*)\]\([^)]*\)", r"\1", s)
    return [w for w in re.sub(r"[*_>#]", "", s).split() if re.search(r"\w", w)]


def main(paths):
    bad = 0
    for path in paths:
        for n, line in enumerate(open(path, encoding="utf-8"), 1):
            if "—" in line:
                bad += 1
                print("%s:%d: an em dash" % (path, n))
        for n, s in sentences(path):
            w = words(s)
            if len(w) > 25 and not all(re.fullmatch(r"CODE[,.;]?", x) for x in w):
                bad += 1
                print("%s:%d: %d words: %s" % (path, n, len(w), s))
    if bad:
        print("prose: %d faults" % bad)
        return 1
    print("prose: %d documents keep the house style" % len(paths))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
