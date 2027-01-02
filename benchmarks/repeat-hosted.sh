#!/usr/bin/env bash
# Dedicated diagnostic runner only. Build/install everything before timing.
set -euo pipefail
out="${1:?output directory required}"
mkdir -p "$out"
export GOMAXPROCS=2 GOWORK=off GOTOOLCHAIN=local GOFLAGS=-trimpath
export CC=gcc CXX=g++
unset NODE_OPTIONS LD_PRELOAD GONAPI_ADDON GONAPI_ZIG RUSTFLAGS CARGO_ENCODED_RUSTFLAGS
runs=9
export BENCHMARK_RUNS="$runs"
candidate=825d94444b3680fc002dc37257a76dc842f07148c97e69f396d0cde7174be9a4
# The branch differs from the candidate only in diagnostic additions.
test "$(git rev-parse HEAD^)" = "$candidate"
test "$(python3 -B verification/qualify.py --print-source-sha256)" = "5d100d46bd974de1a2f6d87f4895663d17990b4d897432ef85444d4517bb1a3f"
test "$(node --version)" = v24.24.0
test "$(go env GOVERSION)" = go1.27.5
go mod verify
(cd benchmarks/baseline && go mod verify)
rustup toolchain install 1.101.0 --profile minimal
go run ./cmd/gonapi build -source examples/basic -out dist -compiler system
(cd benchmarks/baseline && go build -trimpath -buildmode=c-shared -ldflags='-s -w' -o ../baseline.node .)
(cd benchmarks/napi-rs && cargo +1.101.0 build --release --locked)
cp benchmarks/napi-rs/target/release/libgonapi_napi_rs_benchmark.so benchmarks/napi-rs.node
node --test tests/basic.test.cjs tests/properties.cjs tests/benchwork.cjs
# Only reviewed, fixed metadata and hashes leave the runner.
python3 -B - "$out/metadata.json" "$candidate" "$runs" <<'PY'
import hashlib
import json
from pathlib import Path
import subprocess
import sys

def cmd(*args):
    return subprocess.check_output(args, text=True).strip()
def sha(file):
    return hashlib.sha256(Path(file).read_bytes()).hexdigest()
files = ["benchmarks/run.cjs","benchmarks/report.cjs","benchmarks/isolated.cjs",
         "benchmarks/async.cjs","benchmarks/async-matrix.cjs","benchmarks/startup.cjs",
         "benchmarks/baseline/main.go","benchmarks/baseline/go.mod","benchmarks/baseline/go.sum",
         "benchmarks/napi-rs/Cargo.toml","benchmarks/napi-rs/Cargo.lock",
         "benchmarks/napi-rs/src/lib.rs","benchmarks/napi-rs/build.rs"]
binaries = {"gonapi":"dist/addon.node","napi-go":"benchmarks/baseline.node","napi-rs":"benchmarks/napi-rs.node"}
m = {"diagnosticOnly": True, "candidate":sys.argv[2], "measurementRevision":cmd("git","rev-parse","HEAD"),
     "runsPerMode":int(sys.argv[3]), "startupRunsPerImplementation":9,
     "node":cmd("node","--version"), "go":cmd("go","env","GOVERSION"),
     "rust":cmd("rustc","+1.101.0","--version"), "cc":cmd("gcc","--version").splitlines()[0],
     "libc":cmd("getconf","GNU_LIBC_VERSION"), "gomaxprocs":2,
     "napiGo":"0.1.0","napiRs":"3.18.0","compiler":"system","goflags":"-trimpath",
     "fixtureSha256":{f:sha(f) for f in files},
     "binaries":{k:{"sha256":sha(f),"bytes":Path(f).stat().st_size} for k,f in binaries.items()}}
Path(sys.argv[1]).write_text(json.dumps(m,indent=2,allow_nan=False)+"\n")
PY
snapshot() { python3 -B benchmarks/host-load.py "$1" >> "$out/host-load.jsonl"; }
# Sample the otherwise idle runner before and after timed phases; do not poll
# during child performance loops. Cumulative /proc stats describe only the
# surrounding machine interval, not precisely the measured benchmark thread.
snapshot pre-idle-start
sleep 5
snapshot pre-idle-end
for ((round=1; round<=runs; round++)); do
  snapshot "interleaved-$round-start"
  node benchmarks/run.cjs napi-go=benchmarks/baseline.node napi-rs=benchmarks/napi-rs.node >> "$out/interleaved.jsonl"
  snapshot "interleaved-$round-end"
done
node benchmarks/report.cjs < "$out/interleaved.jsonl" > "$out/interleaved-summary.md"
snapshot isolated-start
node benchmarks/isolated.cjs gonapi=dist napi-go=benchmarks/baseline.node napi-rs=benchmarks/napi-rs.node > "$out/isolated.jsonl"
snapshot isolated-end
node benchmarks/report.cjs < "$out/isolated.jsonl" > "$out/isolated-summary.md"
snapshot async-start
node benchmarks/async-matrix.cjs gonapi=dist napi-go=benchmarks/baseline.node napi-rs=benchmarks/napi-rs.node > "$out/async.jsonl"
snapshot async-end
snapshot startup-start
node benchmarks/startup.cjs gonapi=dist napi-go=benchmarks/baseline.node napi-rs=benchmarks/napi-rs.node > "$out/startup.jsonl"
snapshot startup-end
snapshot post-idle-start
sleep 5
snapshot post-idle-end
# Fail visibly if any expected output is missing; individual scripts check
# matching observable results and run-count consistency.
(cd "$out" && sha256sum metadata.json host-load.jsonl interleaved.jsonl isolated.jsonl async.jsonl startup.jsonl interleaved-summary.md isolated-summary.md > sha256.txt)
