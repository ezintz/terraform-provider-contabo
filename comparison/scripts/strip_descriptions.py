#!/usr/bin/env python3
"""Report whether two dumps have the same structure once description texts are removed."""
import json, sys
def strip(x):
    if isinstance(x, dict): return {k: strip(v) for k, v in x.items() if not (k in ("description", "description_kind") and isinstance(v, str))}
    if isinstance(x, list): return [strip(v) for v in x]
    return x
a, b = (strip(json.load(open(p))) for p in sys.argv[1:3])
print("structure identical" if a == b else "structure DIFFERS")
