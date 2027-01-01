"""Targeted mutation testing of the code Gobra checks, without touching the checkout."""

from pathlib import Path
import os
import subprocess
import tempfile

ROOT = Path(__file__).resolve().parent.parent
RULES = ROOT / "internal/verify"
BOUND = ROOT / "internal/codegen/assets/bounds.gotxt"
RING = ROOT / "napi"
MUTANTS = (
    ("identifier.go", "'A' <= b", "'A' < b", "TestIdentifierAlphabet"),
    ("identifier.go", "b <= 'z'", "b < 'z'", "TestIdentifierAlphabet"),
    ("identifier.go", "b == '$'", "b == '@'", "TestIdentifierAlphabet"),
    ("identifier.go", "b <= '9'", "b < '9'", "TestIdentifierAlphabet"),
    ("bounds.go", "capacity > 2147483647", "capacity >= 2147483647", "TestPool"),
    ("bounds.go", "used > capacity", "used >= capacity", "TestPool"),
    ("bounds.go", "(size + 7) / 8", "(size + 6) / 8", "TestPool"),
    ("bounds.go", "span > capacity-used", "span >= capacity-used", "TestPool"),
    ("bounds.go", "return used + span", "return used - span", "TestPool"),
    ("bounds.go", "n < 0", "n <= 0", "TestCheckedSize"),
    ("bounds.go", "width <= 0", "width == 0", "TestCheckedSize"),
    ("bounds.go", "n > 2147483647", "n >= 2147483647", "TestCheckedSize"),
    ("bounds.go", "n*width > 2147483647", "n*width >= 2147483647", "TestCheckedSize"),
    ("bounds.go", "return n * width", "return n + width", "TestCheckedSize"),
    ("ring.go", "if offset >= capacity-head", "if offset > capacity-head", "TestRingIndex"),
    ("ring.go", "return offset - (capacity - head)", "return offset - (capacity - head) + 1", "TestRingIndex"),
    ("ring.go", "return capacity - (capacity - head - offset)", "return capacity - (capacity - head - offset) + 1", "TestRingIndex"),
)


def test(work, *flags):
    return subprocess.run(
        ["go", "test", "-count=1", *flags, "."],
        cwd=work,
        env={**os.environ, "GOWORK": "off"},
        capture_output=True,
        text=True,
        timeout=120,
    )


def main():
    with tempfile.TemporaryDirectory() as tmp:
        work = Path(tmp)
        (work / "go.mod").write_text("module mutation\n\ngo 1.27.0\n")
        for name in ("identifier.go", "identifier_test.go"):
            (work / name).write_bytes((RULES / name).read_bytes())
        (work / "bounds.go").write_text("package verify\n" + BOUND.read_text())
        for name in ("ring.go", "ring_test.go"):
            (work / name).write_text((RING / name).read_text().replace("package napi", "package verify", 1))
        (work / "size_test.go").write_bytes((ROOT / "verification/size_test.gotxt").read_bytes())
        baseline = test(work)
        if baseline.returncode:
            raise SystemExit("Baseline failed\n" + baseline.stdout + baseline.stderr)
        survivors = []
        for name, old, new, target in MUTANTS:
            path = work / name
            source = path.read_text()
            if source.count(old) != 1:
                raise SystemExit(f"Update stale mutation: {old}")
            path.write_text(source.replace(old, new))
            result = test(work, "-run", f"^{target}$")
            path.write_text(source)
            if result.returncode == 0:
                survivors.append(new)
            elif f"--- FAIL: {target}" not in result.stdout:
                raise SystemExit("Infrastructure or build failure\n" + result.stdout + result.stderr)
            else:
                print(f"Killed {old} -> {new}")
        if survivors:
            raise SystemExit(f"Survivors: {survivors}")
        if seconds := os.getenv("FUZZ_SECONDS"):
            for target in ("FuzzCheckedSize", "FuzzPool", "FuzzRingIndex"):
                result = test(work, f"-fuzz=^{target}$", f"-fuzztime={int(seconds)}s", "-parallel=2")
                print(result.stdout)
                if result.returncode:
                    raise SystemExit(f"{target} failed\n" + result.stderr)


if __name__ == "__main__":
    main()
