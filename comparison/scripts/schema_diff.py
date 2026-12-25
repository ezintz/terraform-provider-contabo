#!/usr/bin/env python3
"""Compare the schemas two providers report (`tofu providers schema -json`).
usage: schema_diff.py official.json ours.json > schema-diff.md
The JSON has no force-new flag, defaults or validators: those need the source."""
import json, sys

def load(p):
    return next(iter(json.load(open(p))["provider_schemas"].values()))

def typ(t):
    if isinstance(t, str): return t
    k, inner = t[0], t[1]
    if k == "object": return "object{" + ", ".join(f"{n}:{typ(v)}" for n, v in sorted(inner.items())) + "}"
    return f"{k}({typ(inner)})"

NEST = {"single": "object", "list": "list(object)", "set": "set(object)", "map": "map(object)"}

def flat(block, prefix=""):
    out = {}
    for n, a in block.get("attributes", {}).items():
        nt = a.get("nested_type")
        kind = NEST[nt["nesting_mode"]] if nt else typ(a["type"])
        mode = "required" if a.get("required") else "optional+computed" if a.get("optional") and a.get("computed") else "optional" if a.get("optional") else "computed"
        flags = [f for f in ("sensitive", "write_only", "deprecated") if a.get(f)]
        out[prefix + n] = (kind, mode, ", ".join(flags))
        if nt: out.update(flat(nt, prefix + n + "."))
    for n, b in block.get("block_types", {}).items():
        lim = f" min {b['min_items']}" if b.get("min_items") else ""
        lim += f" max {b['max_items']}" if b.get("max_items") else ""
        out[prefix + n] = (f"block {b['nesting_mode']}{lim}", "required" if b.get("min_items") else "optional", "")
        out.update(flat(b["block"], prefix + n + "."))
    return out

def cell(v): return "absent" if v is None else f"{v[0]}, {v[1]}" + (f", **{v[2]}**" if v[2] else "")

def table(a, b):
    fa, fb = flat(a), flat(b)
    print("| Attribute | Official | Ours | Difference |\n| --- | --- | --- | --- |")
    same = []
    for k in sorted(set(fa) | set(fb)):
        x, y = fa.get(k), fb.get(k)
        if x == y: same.append(f"`{k}`"); continue
        what = "only in ours" if x is None else "only in the official one" if y is None else "both but different"
        print(f"| `{k}` | {cell(x)} | {cell(y)} | {what} |")
    print("\nSame type and mode in both: " + (", ".join(same) or "none") + ".\n")

def one(s):
    print("| Attribute | Type and mode |\n| --- | --- |")
    for k, v in sorted(flat(s).items()): print(f"| `{k}` | {cell(v)} |")
    print()

def main():
    o, u = load(sys.argv[1]), load(sys.argv[2])
    alias = {"contabo_instance_snapshot": "contabo_snapshot"}
    print("### Provider block\n"); table(o["provider"]["block"], u["provider"]["block"])
    for key, label in (("resource_schemas", "Resource"), ("data_source_schemas", "Data source")):
        A, B = o.get(key, {}), u.get(key, {})
        for n in sorted(A):
            m = alias.get(n, n)
            if m in B:
                print(f"### {label} `{n}`" + (f" (ours: `{m}`)" if m != n else "") + "\n")
                table(A[n]["block"], B[m]["block"])
            else:
                print(f"### {label} `{n}`: only in the official one\n"); one(A[n]["block"])
        done = {alias.get(n, n) for n in A}
        for n in sorted(set(B) - done):
            print(f"### {label} `{n}`: only in ours\n"); one(B[n]["block"])
    for n, s in sorted(u.get("ephemeral_resource_schemas", {}).items()):
        print(f"### Ephemeral resource `{n}`: only in ours\n"); one(s["block"])
main()
