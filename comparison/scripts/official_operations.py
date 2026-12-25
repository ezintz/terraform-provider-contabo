#!/usr/bin/env python3
"""List the API operations the official provider calls. The generated client is not in
its repository, but openapi-generator names a method after the operationId, so
`client.XxxApi.OperationId(` in the source gives the operation.
usage: official_operations.py <official repo> <contabo-v1.yaml>   (needs pyyaml)"""
import re, sys, glob, collections, yaml
repo, spec = sys.argv[1:3]
ops = {}
for path, item in yaml.safe_load(open(spec))["paths"].items():
    for m, op in item.items():
        if isinstance(op, dict) and "operationId" in op:
            ops[op["operationId"].lower()] = (m.upper(), path, op["operationId"], (op.get("tags") or ["-"])[0])
used = collections.defaultdict(set)
for f in sorted(glob.glob(repo + "/contabo/*.go")):
    if f.endswith("_test.go"): continue
    src = open(f).read()
    for m in re.finditer(r"\b[A-Z]\w*Api\.\s*([A-Z]\w+)\(", src):
        line = src[:m.start(1)].count("\n") + 1
        used[m.group(1).lower()].add(f"{f.split('/')[-1]}:{line}")
miss = [u for u in used if u not in ops]
if miss: print("NOT IN DESCRIPTION:", miss)
print(f"{len(set(used) & set(ops))} of {len(ops)} operations are called\n\n| Operation | Method and path | Called at |\n| --- | --- | --- |")
for u in sorted(used):
    if u in ops: print(f"| {ops[u][2]} | `{ops[u][0]} {ops[u][1]}` | {', '.join(sorted(used[u]))} |")
tags = collections.Counter(o[3] for o in ops.values()); ut = collections.Counter(ops[u][3] for u in used if u in ops)
print("\n| Area of the API | Operations | Called by the official provider |\n| --- | --- | --- |")
for t in sorted(tags): print(f"| {t} | {tags[t]} | {ut[t]} |")
