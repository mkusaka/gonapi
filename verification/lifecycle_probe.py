"""Build and run an instrumented basic addon in a disposable directory.

This is a diagnostic, not a qualifying binary or a process memory profiler.
No checked-in generator, runtime, or qualifying input is modified.
"""
import argparse
import os
from pathlib import Path
import re
import subprocess
import tempfile


def replace(text, old, new, count=1):
    if text.count(old) != count:
        raise ValueError("generated wrapper changed: " + old)
    return text.replace(old, new)


def instrument(generated):
    # Only gonapi's own basic wrapper C and its inline frame arena use these
    # names. Do not interpose on Node, libc, cgo's allocator or other libraries.
    decl = """
void *probe_malloc(size_t n);
void *probe_calloc(size_t n,size_t w);
void probe_free(void *p);
uint64_t probe_blocks(void);
"""
    for filename in ("wire.h", "binding.c"):
        path = generated / filename
        src = path.read_text()
        if re.search(r'\brealloc\s*\(', src):
            raise ValueError("new allocation operation needs probe support")
        src = re.sub(r'\b(malloc|calloc|free)\(', r'probe_\1(', src)
        if filename == "wire.h":
            anchor = '#include "js_native_api_types.h"'
            src = replace(src, anchor, anchor + decl)
        else:
            anchor = "typedef struct pending_call pending_call;"
            src = replace(src, anchor, C_REFS + "\n" + anchor)
            anchor = '!number_prop(e,result,"pending",'
            src = replace(src, anchor, """
      !bigint_prop(e,result,"probeCBlocks",probe_blocks()) ||
      !bigint_prop(e,result,"probeReferences",atomic_load(&probe_refs)) ||
      !bigint_prop(e,result,"probeHandles",goProbeCount(0)) ||
      !bigint_prop(e,result,"probeJobs",goProbeCount(1)) ||
      !bigint_prop(e,result,"probeInstances",goProbeCount(2)) ||
      """ + anchor)
        path.write_text(src)

    go_path = generated / "binding.go"
    src = go_path.read_text()
    src = replace(src, "cgo.NewHandle(", "probeNewHandle(", 2)
    src = replace(src, "h.Delete()", "probeDeleteHandle(h)", 2)
    go_path.write_text(src + GO_PROBE)
    (generated / "probe_alloc.c").write_text(C_ALLOC)


C_REFS = """
static atomic_uint_fast64_t probe_refs;
static napi_status probe_create_reference(napi_env e,napi_value v,uint32_t n,napi_ref *ref) {
    napi_status s=napi_create_reference(e,v,n,ref);
    if(s==napi_ok) atomic_fetch_add(&probe_refs,1);
    return s;
}
static napi_status probe_delete_reference(napi_env e,napi_ref ref) {
    napi_status s=napi_delete_reference(e,ref);
    if(s==napi_ok) atomic_fetch_sub(&probe_refs,1);
    return s;
}
#undef napi_create_reference
#undef napi_delete_reference
#define napi_create_reference probe_create_reference
#define napi_delete_reference probe_delete_reference
"""
C_ALLOC = """
#include <stdatomic.h>
#include <stdint.h>
#include <stdlib.h>
static atomic_uint_fast64_t blocks;
void *probe_malloc(size_t n){ void *p=malloc(n); if(p) atomic_fetch_add(&blocks,1); return p; }
void *probe_calloc(size_t n,size_t w){ void *p=calloc(n,w); if(p) atomic_fetch_add(&blocks,1); return p; }
void probe_free(void *p){ if(p) atomic_fetch_sub(&blocks,1); free(p); }
uint64_t probe_blocks(void){ return atomic_load(&blocks); }
"""
GO_PROBE = """
var probeHandles atomic.Uint64
func probeNewHandle(v any) cgo.Handle {
    h:=cgo.NewHandle(v)
    probeHandles.Add(1)
    return h
}
func probeDeleteHandle(h cgo.Handle) { h.Delete(); probeHandles.Add(^uint64(0)) }

//export goProbeCount
func goProbeCount(which C.uint32_t) C.uint64_t {
    switch which {
    case 0: return C.uint64_t(probeHandles.Load())
    case 1:
        n:=0
        live.Range(func(_, _ any) bool { n++; return true })
        return C.uint64_t(n)
    case 2:
        instanceMu.Lock(); defer instanceMu.Unlock()
        return C.uint64_t(len(instanceRegistry))
    default: panic("unknown probe counter")
    }
}
"""


def main():
    arg = argparse.ArgumentParser(description=__doc__)
    arg.add_argument("--workers", default=12, type=int)
    args = arg.parse_args()
    if not 1 <= args.workers <= 10000:
        arg.error("--workers must be between 1 and 10000")
    root = Path(__file__).resolve().parents[1]
    env = {**os.environ, "CGO_ENABLED": "1"}
    with tempfile.TemporaryDirectory(prefix=".gonapi-probe-", dir=root) as stage:
        out = Path(stage) / "release"
        subprocess.run(["go", "run", "./cmd/gonapi", "gen", "-source", "./examples/basic",
                        "-out", str(out)], cwd=root, env=env, check=True)
        generated = out / "generated"
        instrument(generated)
        addon = out / "probe.node"
        subprocess.run(["go", "build", "-trimpath", "-buildvcs=false", "-buildmode=c-shared",
                        "-o", str(addon), "."], cwd=generated, env=env, check=True)
        subprocess.run(["node", "verification/lifecycle_probe.cjs", str(addon), str(args.workers)],
                       cwd=root, env=env, check=True)


if __name__ == "__main__":
    main()
