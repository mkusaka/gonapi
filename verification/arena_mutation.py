"""Check that C arena properties reject simple alignment and ownership changes."""
import os
from pathlib import Path
import shutil
import subprocess
import tempfile

SOURCE = Path("internal/codegen/assets")
MUTANTS = (
    ("reuse-without-advance", "b->used += bytes;", "b->used += 0;"),
    ("new-block-overlap", "b->used = bytes;", "b->used = 0;"),
    ("unaligned-inline-offset", "f->used += bytes;", "f->used += bytes+1;"),
    ("zero-width-accepted", "if (!width || n >", "if (!width) return f->pool; if (n >"),
    ("budget-missing-charge", "f->input_used+=bytes;", "f->input_used+=0;"),
    ("budget-reject-exact", "bytes>f->input_limit-f->input_used", "bytes>=f->input_limit-f->input_used"),
)


def check():
    with tempfile.TemporaryDirectory(prefix="gonapi-arena-") as folder:
        root = Path(folder)
        for name in ("js_native_api_types.h", "wire.h"):
            shutil.copyfile(SOURCE / name, root / name)
        original = (root / "wire.h").read_text()
        for name, before, after in (("control", "", ""), *MUTANTS):
            if before:
                if original.count(before) != 1:
                    raise RuntimeError(f"stale mutation {name}")
                candidate = original.replace(before, after, 1)
            else:
                candidate = original
            (root / "wire.h").write_text(candidate)
            exe = root / "check"
            command = [os.environ.get("CC", "cc"), "-std=c11", "-O1", "-I", str(root),
                       "verification/arena.c", "-o", str(exe)]
            result = subprocess.run(command, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                                    timeout=60, check=False)
            if result.returncode:
                raise RuntimeError(f"compile failure for {name}")
            result = subprocess.run([exe], cwd=root, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                                    timeout=30, check=False)
            if (result.returncode == 0) != (name == "control"):
                raise RuntimeError(f"unexpected result for {name}")
            print(f"{name}: {'passed' if name == 'control' else 'killed'}")


if __name__ == "__main__":
    check()
