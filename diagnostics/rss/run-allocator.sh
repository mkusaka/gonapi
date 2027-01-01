#!/usr/bin/env bash
# Disposable processes; do not run concurrently with qualification.
set -euo pipefail

if [[ $# != 2 || ! "$2" =~ ^(smoke|full|split|split-smoke)$ ]]; then
  echo "usage: bash diagnostics/rss/run-allocator.sh NEW_DIRECTORY smoke|full|split|split-smoke" >&2
  exit 2
fi
out=$1
profile=$2
if [[ "$profile" == full ]]; then
  rounds=400
  workers=100
elif [[ "$profile" == split ]]; then
  rounds=200
  workers=32
else
  rounds=2
  workers=4
fi

export GOMAXPROCS=2 GOTOOLCHAIN=local
unset GOGC GOMEMLIMIT GODEBUG MALLOC_ARENA_MAX MALLOC_TRIM_THRESHOLD_ MALLOC_MMAP_THRESHOLD_ GLIBC_TUNABLES NODE_OPTIONS
mkdir -m 700 -- "$out"
out=$(cd -- "$out" && pwd -P)
mkdir "$out/summary"
probe=()
if [[ "$profile" == split* ]]; then probe=(--identity); fi
python3 -B verification/build_go_probe.py --out "$out/binaries" "${probe[@]}"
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
(cd "$out" && sha256sum allocator.node binaries/*.node) > "$out/summary/binary-sha256.txt"

arm() {
  local mode=$1 kind=$2 requests=${3:-9}
  local name="$kind-$mode"
  if [[ "$profile" == split* ]]; then name="$name-$requests"; fi
  local cmd=(node --expose-gc diagnostics/rss/allocator.cjs "$out/allocator.node" "$kind"
    --mode "$mode" --smaps --requests "$requests" --rounds "$rounds" --worker-count "$workers")
  if [[ "$mode" != bare && "$mode" != pure-js ]]; then cmd+=(--addon "$out/binaries/$kind.node"); fi
  echo "Measuring $name"
  "${cmd[@]}" > "$out/$name.jsonl"
  node diagnostics/rss/summarize.cjs "$out/$name.jsonl" --require-post-round > "$out/summary/$name.json"
}

# Never put both Go runtimes in the same process.
if [[ "$profile" == split* ]]; then
  # Check both variants before spending time on the serial comparison.
  for kind in plain identity; do
    node - "$out/binaries/$kind.node" <<'JS'
const assert = require('node:assert/strict')
const addon = require(process.argv[2])
const first = new addon.Counter()
const second = addon.counterAlias(first)
assert.notEqual(first, second)
assert.equal(first.increment(), 1)
first.dispose()
assert.equal(second.increment(), 2)
second.dispose()
assert.throws(() => second.increment())
JS
  done
  arm bare plain
  arm pure-js plain
  arm require-only plain
  arm sync-cgo plain
  arm settled plain
  arm pending-waits plain
  arm class-only plain
  arm class-alias plain 1
  arm class-alias plain 9
  arm class-alias identity 9
  arm pending-class plain
  arm pending-class identity
  arm pending-mixed identity
  arm pending-mixed plain
else
  arm bare plain
  arm require-only plain
  arm pending-mixed plain
  arm pending-mixed instrumented
  arm require-only instrumented
fi

(cd "$out" && sha256sum --check summary/binary-sha256.txt)
(cd "$out" && sha256sum ./*.jsonl) > "$out/summary/transcript-sha256.txt"
