#!/usr/bin/env bash
# Disposable GitHub-hosted Linux runner only. No actual qualification launched.
set -euo pipefail
if [[ $# != 1 ]]; then
  echo 'usage: bash verification/rebuild_qualification.sh NEW_DIRECTORY' >&2
  exit 2
fi

root=$(git rev-parse --show-toplevel)
cd "$root"
revision=$(git rev-parse HEAD)
if [[ ${GITHUB_SHA:-$revision} != "$revision" ]]; then
  echo 'checkout does not match requested workflow revision' >&2
  exit 1
fi
[[ $(uname -s) == Linux && $(uname -m) == x86_64 ]]
[[ $(go env GOVERSION) == go1.27.5 && $(node --version) == v24.24.0 ]]
grep -qx 'const ZigVersion = "0.14.1"' internal/toolchain/toolchain.go
test -z "$(git status --porcelain)"
source_sha256=$(python3 -B verification/qualify.py --print-source-sha256)
supervisor_sha256=$(sha256sum verification/qualify.py | cut -d' ' -f1)
checker_sha256=$(sha256sum verification/candidate.cjs | cut -d' ' -f1)
node_version=$(node --version)
npm_version=$(npm --version)
libc_version=$(getconf GNU_LIBC_VERSION)
out=$(realpath -m -- "$1")
case "$out/" in "$root/"*) echo 'output must be outside the source checkout' >&2; exit 1 ;; esac
mkdir -m 700 -- "$out"
out=$(cd "$out" && pwd -P)

# Keep the installed compiler path identical to release rehearsal. Go's
# cgo action key includes the CC command, even with -trimpath. Artifacts,
# source exports and all build caches (including Zig's) remain independent.
export XDG_CACHE_HOME="${XDG_CACHE_HOME:-$HOME/.cache}"
zig="$XDG_CACHE_HOME/gonapi/zig-x86_64-linux-0.14.1/zig"
test ! -e "$zig"
build_arm() (
  local arm="$out/$1"
  mkdir -p "$arm"/{source,gocache,gomodcache,gopath,zig-global,zig-local,tmp,npm-cache}
  git -C "$root" archive "$revision" | tar -xf - -C "$arm/source"
  cd "$arm/source"
  export GOCACHE="$arm/gocache" GOPATH="$arm/gopath" GOMODCACHE="$arm/gomodcache"
  export ZIG_GLOBAL_CACHE_DIR="$arm/zig-global" ZIG_LOCAL_CACHE_DIR="$arm/zig-local"
  export TMPDIR="$arm/tmp" npm_config_cache="$arm/npm-cache"
  export GOMAXPROCS=2 GOTOOLCHAIN=local GOWORK=off GOENV=off GOFLAGS=-trimpath
  unset GONAPI_ZIG ZIG_LIB_DIR GOCACHEPROG CC CXX CGO_CFLAGS CGO_CPPFLAGS CGO_CXXFLAGS CGO_LDFLAGS CGO_FFLAGS
  unset LD_PRELOAD NODE_OPTIONS NODE_PATH GOGC GOMEMLIMIT GODEBUG GLIBC_TUNABLES MALLOC_ARENA_MAX MALLOC_TRIM_THRESHOLD_ MALLOC_MMAP_THRESHOLD_
  test "$(python3 -B verification/qualify.py --print-source-sha256)" = "$source_sha256"
  go mod download
  go mod verify
  GOPROXY=off go build -trimpath -buildvcs=false -o "$arm/gonapi" ./cmd/gonapi
  "$arm/gonapi" toolchain install
  test "$("$zig" version)" = 0.14.1
  sha256sum "$zig" > "$arm/compiler.sha256"
  "$arm/gonapi" build -compiler zig -offline -cache=false -source examples/basic -out dist

  # The actual consumer tests include CommonJS/ESM, worker cleanup, async
  # behavior, and offline npm pack+install with the expected file allowlist.
  node --test tests/basic.test.cjs tests/properties.cjs tests/benchwork.cjs
  test "$(python3 -B verification/qualify.py --print-source-sha256)" = "$source_sha256"
  python3 -B "$root/verification/rebuild_candidate.py" collect \
    --revision "$revision" --source-sha256 "$source_sha256" --supervisor-sha256 "$supervisor_sha256" \
    --checker-sha256 "$checker_sha256" --node-version "$node_version" \
    --arm "$arm/source" --receipt "$arm/receipt.json"
)

build_arm primary
build_arm independent
cmp "$out/primary/compiler.sha256" "$out/independent/compiler.sha256"
sha256sum -c --status "$out/primary/compiler.sha256"
test "$(python3 -B verification/qualify.py --print-source-sha256)" = "$source_sha256"
python3 -B verification/rebuild_candidate.py stage \
  --primary "$out/primary" --independent "$out/independent" --output "$out/candidate" \
  --npm-version "$npm_version" --libc-version "$libc_version"
