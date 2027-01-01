"""Build the current wrapper and its diagnostic Go runtime-memory variant.

Both addons are generated once, using the current basic example and the same
host compiler and Go build flags. This is diagnostic evidence only: neither
output is the pinned production binary. Never load the two c-shared libraries
into the same process, or use the instrumented one for qualification.

The historical plain-vs-identity experiment is pinned to revision
f4b04f4c6f8c8181a21d3e6e5da99adffac04f9fee46e0ff2c0943a512ac5606.
Do not recreate or reinsert that revision's External token into a new build.
"""
import argparse
import os
from pathlib import Path
import shutil
import subprocess
import tempfile

FIELDS = ("HeapAlloc", "HeapInuse", "HeapIdle", "HeapReleased", "StackInuse",
          "HeapObjects", "NumGoroutine")


def replace_once(text, old, new):
    if text.count(old) != 1:
        raise ValueError("generated wrapper changed: " + old)
    return text.replace(old, new)


def instrument(generated):
    # The cgo export writes scalar counters into C-owned stack slots; no Go
    # objects or pointers cross the boundary. Capture all heap/stack counters
    # with a single ReadMemStats call, then the current goroutine count.
    fields = ",\n    ".join(f"{name} *C.uint64_t" for name in FIELDS)
    assign = "\n".join(f"    *{name} = C.uint64_t(m.{name})" for name in FIELDS[:-1])
    go = f"""package main

/*
#include <stdint.h>
*/
import "C"
import "runtime"

//export goProbeMemory
func goProbeMemory(
    {fields},
) {{
    var m runtime.MemStats
    runtime.ReadMemStats(&m)
{assign}
    *NumGoroutine = C.uint64_t(runtime.NumGoroutine())
}}
"""
    go_path = generated / "go_memory_probe.go"
    # Use exclusive creation so we fail rather than overwrite unrelated code.
    with go_path.open("x", encoding="utf-8") as f:
        f.write(go)

    c_path = generated / "binding.c"
    c = c_path.read_text()
    values = ", ".join("&" + name for name in FIELDS)
    props = " ||\n      ".join(f'!bigint_prop(e,result,"{name}",{name})' for name in FIELDS)
    c_hook = f"""static napi_value runtime_go_memory(napi_env e,napi_callback_info info) {{
  (void)info;
  napi_value result;
  uint64_t {", ".join(FIELDS)};
  goProbeMemory({values});
  if(napi_create_object(e,&result)!=napi_ok ||
      {props})
    return failure(e,"cannot create Go memory snapshot",false);
  return result;
}}
"""
    anchor = "static bool register_runtime(napi_env e,owner *o,napi_value exports) {"
    c = replace_once(c, anchor, c_hook + anchor)
    anchor = '{.utf8name="stats",.method=runtime_stats,.data=o,.attributes=napi_default_method},'
    c = replace_once(c, anchor, anchor +
                     '\n    {.utf8name="goMemory",.method=runtime_go_memory,.data=o,.attributes=napi_default_method},')
    anchor = "CHECK(napi_define_properties(e,control,2,methods));"
    c = replace_once(c, anchor, "CHECK(napi_define_properties(e,control,3,methods));")
    c_path.write_text(c)


def require_identity(generated):
    # Both post-fix variants must exercise the current production class
    # token. Fail before building if the old native External mechanism
    # returns or the current generated transfer cannot be recognized.
    c = (generated / "binding.c").read_text()
    for symbol in ("napi_create_external", "napi_get_value_external"):
        if symbol in c:
            raise ValueError("unexpected native External class token: " + symbol)
    for required in (
        "napi_create_object(e,&token)",
        "napi_strict_equals(e,arg,t->token,&same)!=napi_ok||!same",
        "#define napi_strict_equals api.p_napi_strict_equals",
        "o->transferring=previous;",
        "t->index!=index||!t->f->result_handle",
    ):
        if required not in c:
            raise ValueError("current class identity transfer missing: " + required)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", required=True, type=Path, help="new output directory")
    args = parser.parse_args()
    out = args.out.absolute()
    if out.exists() or out.is_symlink():
        parser.error("--out must not exist")
    if not out.parent.is_dir():
        parser.error("--out parent directory must exist")

    root = Path(__file__).resolve().parents[1]
    env = {**os.environ, "CGO_ENABLED": "1"}
    # This temporary directory is inside the Go module. Both c-shared
    # builds use exactly the same generated package import path.
    with tempfile.TemporaryDirectory(prefix=".gonapi-go-memory-", dir=root) as tmp:
        stage = Path(tmp)
        release = stage / "release"
        subprocess.run(["go", "run", "./cmd/gonapi", "gen", "-compiler", "system",
                        "-source", "./examples/basic", "-out", str(release)],
                       cwd=root, env=env, check=True)
        generated = release / "generated"
        flags = ["go", "build", "-trimpath", "-buildvcs=false", "-buildmode=c-shared",
                 "-ldflags=-s -w"]

        def build(name):
            subprocess.run([*flags, "-o", str(stage / name), "."],
                           cwd=generated, env=env, check=True)

        require_identity(generated)
        build("plain.node")
        instrument(generated)
        require_identity(generated)
        build("instrumented.node")
        out.mkdir(mode=0o700, exist_ok=False)
        for name in ("plain.node", "instrumented.node"):
            shutil.copyfile(stage / name, out / name)


if __name__ == "__main__":
    main()
