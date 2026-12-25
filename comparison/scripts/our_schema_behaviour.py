#!/usr/bin/env python3
"""List, per resource of ours, what the schema JSON does not carry: replacement, defaults,
validators, import and timeouts. Heuristic over the Go source; line numbers are given to check.
usage: our_schema_behaviour.py <ours repo>"""
import re, sys, glob, os
for f in sorted(glob.glob(sys.argv[1] + "/internal/provider/*_resource.go")):
    src = open(f).read().split("\n"); text = "\n".join(src)
    names = re.findall(r'TypeName = "(contabo_\w+)"', text) or re.findall(r'"(contabo_\w+)"', text)[:1]
    print(f"\n#### {os.path.basename(f)}: {', '.join(names)}\n")
    imp = re.findall(r"tofu import (contabo_\S+ [^`]+)`", text)
    print("- Import: " + ("`" + "`, `".join(imp) + "`" if imp else "yes" if "ImportState(" in text else "none"))
    cur = None; found = []
    for n, l in enumerate(src, 1):
        m = re.match(r'\s*"(\w+)":\s+(?:schema\.|\w+\()', l)
        if m: cur = m.group(1)
        for tok in ("RequiresReplace", "Default:", "Validators:", "Sensitive:", "WriteOnly:"):
            if tok in l and cur: found.append((cur, tok.strip(":"), n, l.strip()[:150].replace("|", "/")))
        for v in re.finditer(r"PlanModifiers:\s+(replaces|forces|remake\w*)", l):
            if cur: found.append((cur, "RequiresReplace", n, l.strip()[:150]))
    if found:
        print("\n| Attribute | Behaviour | Line | Source |\n| --- | --- | --- | --- |")
        for a, t, n, l in found: print(f"| `{a}` | {t} | {n} | `{l}` |")
