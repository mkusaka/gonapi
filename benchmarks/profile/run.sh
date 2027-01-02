#!/usr/bin/env bash
set -euo pipefail
out="${1:?output directory required}"
mkdir -p "$out"
root="$(pwd)"
work="$RUNNER_TEMP/profile-private"
mkdir -p "$work"
export GOMAXPROCS=2 GOWORK=off GOTOOLCHAIN=local GOFLAGS=-trimpath CC=gcc CXX=g++
unset NODE_OPTIONS LD_PRELOAD GONAPI_ADDON GONAPI_ZIG RUSTFLAGS CARGO_ENCODED_RUSTFLAGS
candidate=825d94444b3680fc002dc37257a76dc842f07148c97e69f396d0cde7174be9a4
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
# The original candidate is built and checked before adding test-only APIs.
cp benchmarks/profile/go-probe.go.txt examples/basic/profile_probe.go
cp benchmarks/profile/go-baseline-probe.go.txt benchmarks/baseline/profile_probe.go
gofmt -w examples/basic/profile_probe.go benchmarks/baseline/profile_probe.go
go run ./cmd/gonapi build -source examples/basic -out dist-probe -compiler system -debug
(cd benchmarks/baseline && go build -trimpath -buildmode=c-shared -o ../baseline-probe.node .)
# Only the following allowlisted public build/workload metadata is exported.
python3 -B - "$out/metadata.json" "$candidate" <<'PY'
import hashlib,json,subprocess,sys
from pathlib import Path
def cmd(*a):return subprocess.check_output(a,text=True).strip()
files={"gonapi":"dist/addon.node","napi-go":"benchmarks/baseline.node","napi-rs":"benchmarks/napi-rs.node",
       "gonapi-probe":"dist-probe/addon.node","napi-go-probe":"benchmarks/baseline-probe.node"}
out={"diagnosticOnly":True,"candidate":sys.argv[2],"revision":cmd("git","rev-parse","HEAD"),
     "go":cmd("go","env","GOVERSION"),"node":cmd("node","--version"),"rust":cmd("rustc","+1.101.0","--version"),
     "cc":cmd("gcc","--version").splitlines()[0],"gomaxprocs":2,
     "cpu":cmd("node","-p","require('node:os').cpus()[0].model"),"logicalCpus":int(cmd("node","-p","require('node:os').cpus().length")),
     "binaries":{k:{"bytes":Path(f).stat().st_size,"sha256":hashlib.sha256(Path(f).read_bytes()).hexdigest()} for k,f in files.items()},
     "measurement":"fresh release/source and symbol-retaining diagnostic add-ons; test-only exports; fixed original application logic"}
Path(sys.argv[1]).write_text(json.dumps(out,indent=2)+"\n")
PY
labels=(gonapi napi-go napi-rs gonapi-probe napi-go-probe)
files=("$root/dist" "$root/benchmarks/baseline.node" "$root/benchmarks/napi-rs.node" "$root/dist-probe" "$root/benchmarks/baseline-probe.node")
driver="$root/benchmarks/profile/work.cjs"
reader="$root/benchmarks/profile/summarize-profile.py"
# Five matched repetitions, rotate process order; profiling never active.
for ((r=0;r<5;r++)); do
  for ((off=0;off<5;off++)); do
    i=$(( (r+off)%5 ))
    node --expose-gc "$driver" "${labels[i]}" "${files[i]}" measure >> "$out/measurements.jsonl"
  done
done
# Separate processes for each CPU sampler; SIGPROF takeover is diagnostic-only.
for i in 3 4; do
  for workload in noop xor; do
    tag="${labels[i]}-$workload"
    dir="$work/$tag"
    mkdir "$dir"
    (cd "$dir"; node --expose-gc "$driver" "${labels[i]}" "${files[i]}" go-profile "$workload") >> "$out/go-work.jsonl"
    native="${files[i]}"
    if test -d "$native"; then native="$native/addon.node"; fi
    # Local symbolization only; raw profile and address/path data are never artifacts.
    if go tool pprof -symbolize=local -raw "$native" "$dir/cpu.pprof" > "$dir/profile.txt" 2> "$dir/pprof.err"; then
      python3 -B "$reader" go "$dir/profile.txt" > "$dir/summary.json"
    else
      printf '%s\n' '{"status":"pprof-tool-failed","samples":null}' > "$dir/summary.json"
    fi
    python3 -B - "$tag" "$dir/summary.json" <<'PY' >> "$out/go-profiles.jsonl"
import json,sys
print(json.dumps({"case":sys.argv[1],**json.load(open(sys.argv[2]))},allow_nan=False))
PY
  done
done
for i in 0 1 2; do
  for workload in noop xor; do
    node --expose-gc "$driver" "${labels[i]}" "${files[i]}" node-profile "$workload" >> "$out/node-profiles.jsonl"
  done
done
# Optional native process-scoped flat sampling. No root, no sysctl, no
# attaching to other processes or system-wide measurement. If not permitted
# record the limitation explicitly instead of substituting another result.
if command -v perf >/dev/null 2>&1 &&
   perf record -q -e cpu-clock:u -F 99 -o "$work/perf-preflight.data" -- true > "$work/perf-preflight.out" 2> "$work/perf-preflight.err"; then
  for i in 3 4; do
    for workload in noop xor; do
      tag="${labels[i]}-$workload"
      dir="$work/native-$tag"
      mkdir "$dir"
      if perf record -q -e cpu-clock:u -F 99 -o "$dir/perf.data" -- node --expose-gc "$driver" "${labels[i]}" "${files[i]}" native-profile "$workload" > "$dir/work.json" 2> "$dir/perf.err" &&
         perf script -i "$dir/perf.data" -F sym,dso > "$dir/samples.txt" 2> "$dir/script.err"; then
        python3 -B "$reader" perf "$dir/samples.txt" > "$dir/summary.json"
      else
        printf '%s\n' '{"status":"process-sampling-failed","samples":null}' > "$dir/summary.json"
      fi
      python3 -B - "$tag" "$dir/summary.json" <<'PY' >> "$out/native-profiles.jsonl"
import json,sys
print(json.dumps({"case":sys.argv[1],**json.load(open(sys.argv[2]))},allow_nan=False))
PY
    done
  done
else
  printf '%s\n' '{"status":"perf-unavailable-or-not-permitted","samples":null}' > "$out/native-profiles.jsonl"
fi
(cd "$out" && sha256sum metadata.json measurements.jsonl go-work.jsonl go-profiles.jsonl node-profiles.jsonl native-profiles.jsonl > sha256.txt)
