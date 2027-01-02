#!/usr/bin/env python3
"""Read raw profiles locally; emit only counts and reviewed symbol names."""
import collections
import json
import re
import sys
from pathlib import Path

GO_PREFIXES = ("github.com/mkusaka/gonapi/", "github.com/napi-bindings/napi-go/",
               "crypto/internal/fips140/", "crypto/subtle.", "runtime.",
               "runtime/", "internal/runtime/", "internal/abi.", "syscall.",
               "main.", "time.", "sync.", "sync/atomic.", "math/", "_cgo_")
NATIVE_NAMES = {"crosscall2", "crosscall1", "memcpy", "memset", "malloc", "free",
                "napi_get_cb_info", "napi_get_typedarray_info", "napi_get_buffer_info",
                "napi_get_undefined", "napi_is_buffer", "napi_get_value_double"}


def symbol(raw):
    name = re.sub(r"\+0x[0-9a-fA-F]+$", "", raw)
    if re.fullmatch(r"[A-Za-z0-9_./*()\[\]·,;<>\-]+", name):
        if name.startswith(GO_PREFIXES) or name in NATIVE_NAMES:
            return name
        if re.fullmatch(r"(?:goCall|cb|input|decode|out|in)\d+", name):
            return name
    return "other-or-unresolved"


def pprof(raw):
    # go tool pprof -raw output includes both sample weights and local symbol
    # names. Never emit the raw addresses, labels, executable/path mappings.
    samples, locs = [], {}
    mode = None
    found_header = False
    current_id = None
    for line in raw.splitlines():
        if line == "Samples:":
            mode = "samples"
            continue
        if line == "Locations":
            mode = "locs"
            continue
        if line.startswith("Mappings"):
            break
        if mode == "samples":
            if "samples/count" in line and "cpu/nanoseconds" in line:
                found_header = True
                continue
            m = re.match(r"\s*(\d+)\s+(\d+):\s*(\d+(?:\s+\d+)*)", line)
            if m:
                n, duration = map(int,m.groups()[:2])
                ids = list(map(int,m[3].split()))
                samples.append((n,duration,ids))
        elif mode == "locs":
            m = re.match(r"\s*(\d+):\s+0x[0-9a-fA-F]+(?:\s+M=\d+)?(?:\s+\[F\])?\s*(\S*)", line)
            if m:
                current_id=int(m[1])
                locs[current_id] = [symbol(m[2])]
            else:
                inline = re.match(r"^\s{13,}(\S+)", line)
                if inline and current_id is not None:
                    locs[current_id].append(symbol(inline[1]))
    count = sum(n for n,_,_ in samples)
    if not found_header:
        return {"status":"unreadable-profile-format","samples":None}
    if count <= 0:
        return {"status":"zero-samples","samples":0}
    leaves, inclusive = collections.Counter(), collections.Counter()
    for n,_,ids in samples:
        names = [name for i in ids for name in locs.get(i,["other-or-unresolved"])]
        leaves[names[0]] += n
        for name in set(names):
            inclusive[name] += n
    return {"status":"sampled","samples":count,"cpuSampleNanoseconds":sum(d for _,d,_ in samples),
            "leafSampleCounts":dict(leaves.most_common(30)),
            "inclusiveStackSampleCounts":dict(inclusive.most_common(30)),
            "note":"Go-profile-visible samples, not full Node/C/Go elapsed attribution; inclusive counts overlap."}


def perf(raw):
    counts = collections.Counter()
    for line in raw.splitlines():
        m = re.match(r"\s*(.+)\s+\((.+)\)\s*$", line)
        if not m:
            continue
        sym, dso = m[1].strip(),m[2]
        base = Path(dso).name
        group = "addon" if base.endswith(".node") else "node" if base == "node" else (
            "system-library" if ".so" in base else "other-or-unresolved")
        counts[(group,symbol(sym))] += 1
    n=sum(counts.values())
    return {"status":"sampled" if n else "zero-samples","samples":n,
            "leafSampleCounts":[{"module":group,"symbol":sym,"count":v}
                               for (group,sym),v in counts.most_common(30)],
            "note":"Process-scoped user CPU-clock sample leaves; JIT and unresolved code may be excluded from named symbols."}


if __name__ == "__main__":
    kind,path=sys.argv[1:]
    summarize=pprof if kind=="go" else perf
    print(json.dumps(summarize(Path(path).read_text(errors="replace")),allow_nan=False))
