#!/usr/bin/env bash
# Disposable processes; do not run concurrently with qualification.
set -euo pipefail

if [[ $# != 2 || ( "$2" != smoke && "$2" != full ) ]]; then
  echo "usage: bash diagnostics/rss/run-allocator.sh NEW_DIRECTORY smoke|full" >&2
  exit 2
fi
out=$1
profile=$2
if [[ "$profile" == full ]]; then
  rounds=400
  workers=100
else
  rounds=2
  workers=4
fi

export GOMAXPROCS=2 GOTOOLCHAIN=local
unset GOGC GOMEMLIMIT GODEBUG MALLOC_ARENA_MAX MALLOC_TRIM_THRESHOLD_ MALLOC_MMAP_THRESHOLD_ GLIBC_TUNABLES NODE_OPTIONS
mkdir -m 700 -- "$out"
out=$(cd -- "$out" && pwd -P)
mkdir "$out/summary"
python3 -B verification/build_go_probe.py --out "$out/binaries"
cc -std=c11 -Wall -Wextra -Werror -O2 -fPIC -shared -Iinternal/codegen/assets \
  diagnostics/rss/allocator.c -o "$out/allocator.node"
{
  echo "profile=$profile rounds=$rounds workers-per-round=$workers gomaxprocs=$GOMAXPROCS"
  git rev-parse HEAD
  node --version
  getconf GNU_LIBC_VERSION
  go env GOVERSION GOARCH
  cc -dumpfullversion
} > "$out/summary/toolchain.txt"
(cd "$out" && sha256sum allocator.node binaries/{plain,instrumented}.node) > "$out/summary/binary-sha256.txt"

arm() {
  local mode=$1 kind=$2
  local name="$kind-$mode"
  local cmd=(node --expose-gc diagnostics/rss/allocator.cjs "$out/allocator.node" "$kind"
    --mode "$mode" --smaps --rounds "$rounds" --worker-count "$workers")
  if [[ "$mode" != bare ]]; then cmd+=(--addon "$out/binaries/$kind.node"); fi
  echo "Measuring $name"
  "${cmd[@]}" > "$out/$name.jsonl"
  node diagnostics/rss/summarize.cjs "$out/$name.jsonl" --require-post-round > "$out/summary/$name.json"
}

# Never put both Go runtimes in the same process.
arm bare plain
arm require-only plain
arm pending-mixed plain
arm pending-mixed instrumented
arm require-only instrumented

(cd "$out" && sha256sum --check summary/binary-sha256.txt)
(cd "$out" && sha256sum ./*.jsonl) > "$out/summary/transcript-sha256.txt"
