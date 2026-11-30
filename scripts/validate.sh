#!/usr/bin/env bash
# Validates the payment-plugin manifest (marketplace-required fields, one
# payment entry with a trigger_event, least-privilege permissions) and, when
# bin/plugin.wasm exists, that the module imports only allow-listed host
# functions (no net, http, fs beyond WASI, no sim/cmd code).
set -euo pipefail
cd "$(dirname "$0")/.."
python3 - <<'PY'
import json, os, re, struct, sys

m = json.load(open("manifest.json"))
errs = []
if not re.match(r'^[a-z0-9]+([.-][a-z0-9]+)*$', m.get("id", "")): errs.append("bad id")
if not m.get("name"): errs.append("missing name")
if not re.match(r'^\d+\.\d+\.\d+', m.get("version", "")): errs.append("bad version")
if not m.get("permissions"): errs.append("missing permissions")
if not m.get("locales"): errs.append("missing locales")
if m.get("runtime") != "wasm": errs.append("runtime must be 'wasm'")
if not (m.get("entrypoint") or "").endswith(".wasm"): errs.append("wasm runtime needs a .wasm entrypoint")
if m.get("device_arch") != "any": errs.append("device_arch must be 'any'")
if m.get("canonical_type") != "payment": errs.append("canonical_type must be 'payment'")
pays = [e for e in m.get("entries", []) if e.get("type") == "payment"]
if len(pays) != 1:
    errs.append(f"expected exactly 1 payment entry, got {len(pays)}")
else:
    for f in ("key", "label", "trigger_event"):
        if not pays[0].get(f): errs.append(f"payment entry missing {f}")
# Least privilege (ADR-0233): exactly these permissions; tcp only through the
# two setting-bound grants, never tcp:*, net:* or http:lan.
allowed = {"events:receive", "pos.tender", "storage",
           "tcp:@setting:terminal1.host:terminal1.port", "tcp:@setting:terminal2.host:terminal2.port"}
extra = set(m.get("permissions", [])) - allowed
if extra: errs.append("permissions beyond ADR-0233: " + ", ".join(sorted(extra)))
declared = {s["key"] for s in m.get("settings", [])}
for p in m.get("permissions", []):
    if p.startswith("tcp:@setting:"):
        for k in p[len("tcp:@setting:"):].split(":"):
            if k not in declared: errs.append(f"{p} names undeclared setting {k}")
if not m.get("min_pos_version"): errs.append("missing min_pos_version")

ALLOWED_HOST = {"log_write", "settings_get", "storage_get", "storage_set", "tcp_open", "tcp_write", "tcp_read", "tcp_close"}

def leb(b, i):
    r = s = 0
    while True:
        x = b[i]; i += 1
        r |= (x & 0x7f) << s; s += 7
        if not x & 0x80: return r, i

def imports(path):
    b = open(path, "rb").read()
    if b[:4] != b"\0asm": raise SystemExit("not a wasm module: " + path)
    i, out = 8, []
    while i < len(b):
        sid = b[i]; i += 1
        size, i = leb(b, i)
        if sid == 2:
            j = i
            n, j = leb(b, j)
            for _ in range(n):
                l, j = leb(b, j); mod = b[j:j+l].decode(); j += l
                l, j = leb(b, j); name = b[j:j+l].decode(); j += l
                kind = b[j]; j += 1
                if kind == 0: _, j = leb(b, j)
                elif kind == 1: j += 1; f = b[j]; j += 1; _, j = leb(b, j); (_, j) = leb(b, j) if f & 1 else (0, j)
                elif kind == 2: f = b[j]; j += 1; _, j = leb(b, j); (_, j) = leb(b, j) if f & 1 else (0, j)
                elif kind == 3: j += 2
                out.append((mod, name))
        i += size
    return out

ep = (m.get("entrypoint") or "").lstrip("./")
if os.path.isfile(ep):
    for mod, name in imports(ep):
        if mod == "wasi_snapshot_preview1": continue
        if mod == "ut" and name in ALLOWED_HOST: continue
        errs.append(f"wasm imports non-allow-listed host function {mod}.{name}")
else:
    errs.append(f"module not found: {ep} (run scripts/build.sh)")
if errs:
    print("FAIL: " + "; ".join(errs)); sys.exit(1)
print(f"ok {m['id']} v{m['version']}")
PY
