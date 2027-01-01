"""Build an unmodified wrapper and a diagnostic Go memory or class-token variant.

Both addons are generated once, using the current basic example and the same
host compiler and Go build flags. This is diagnostic evidence only: neither
output is the pinned production binary. Never load the two c-shared libraries
into the same process, or use the instrumented one for qualification.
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


def identity_token(generated):
    """Replace only the private class-transfer External with a JS identity token."""
    path = generated / "binding.c"
    c = path.read_text()

    # The production dynamic table is generated before this diagnostic edit.
    # Reflect the newly used stable Node-API symbol exactly as dynamic() does.
    # Retain the unused external symbols so no unrelated init behavior changes.
    if "#define napi_strict_equals api.p_napi_strict_equals" not in c:
        anchor = "  __typeof__(&napi_create_object) p_napi_create_object;\n"
        c = replace_once(c, anchor, anchor + "  __typeof__(&napi_strict_equals) p_napi_strict_equals;\n")
        anchor = "  atomic_store(&loaded,2);"
        loader = ('  if (!(api.p_napi_strict_equals=(__typeof__(api.p_napi_strict_equals))'
                  'SYMBOL("napi_strict_equals"))) {atomic_store(&loaded,-1); return false;}\n')
        c = replace_once(c, anchor, loader + anchor)
        anchor = "#define napi_create_object api.p_napi_create_object\n"
        c = replace_once(c, anchor, anchor + "#define napi_strict_equals api.p_napi_strict_equals\n")

    # The owner exposes the stack transfer only during the synchronous
    # napi_new_instance call. Preserve the previous transfer on reentry,
    # the expected class index, and the one-shot result_handle ownership.
    c = replace_once(c,
                     "  size_t index;\n} class_transfer;",
                     "  size_t index;\n  napi_value token;\n} class_transfer;")
    c = replace_once(c,
                     "  class_transfer transfer={f,index};\n"
                     "  CHECK(napi_create_external(e,&transfer,NULL,NULL,&token));",
                     "  CHECK(napi_create_object(e,&token));\n"
                     "  class_transfer transfer={f,index,token};")
    c = replace_once(c,
                     "  void *token=NULL;\n"
                     "  if(napi_get_value_external(e,arg,&token)!=napi_ok||token!=o->transferring)return false;\n"
                     "  class_transfer *t=o->transferring;",
                     "  class_transfer *t=o->transferring;\n"
                     "  bool same=false;\n"
                     "  if(napi_strict_equals(e,arg,t->token,&same)!=napi_ok||!same)return false;")
    path.write_text(c)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", required=True, type=Path, help="new output directory")
    parser.add_argument("--identity", action="store_true",
                        help="build plain.node and identity.node instead of the memory probe")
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

        build("plain.node")
        variant = "identity.node" if args.identity else "instrumented.node"
        (identity_token if args.identity else instrument)(generated)
        build(variant)
        out.mkdir(mode=0o700, exist_ok=False)
        for name in ("plain.node", variant):
            shutil.copyfile(stage / name, out / name)


if __name__ == "__main__":
    main()
