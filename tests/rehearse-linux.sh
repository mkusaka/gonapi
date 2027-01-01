#!/usr/bin/env bash
# Build the managed cross targets and generate the full loader independently
# of final linking. The Darwin SDK-dependent advanced lane is built on macOS.
set -euo pipefail
cli=$1
version=$2
common=(-cache=false -compiler zig -jobs 2 -version "$version" -license MIT -license-file "$PWD/LICENSE")
"$cli" pack "${common[@]}" -all -source examples/basic -out .gonapi-pack-basic -name @gonapi-rehearsal/basic
node tests/archives.cjs .gonapi-pack-basic .gonapi-linux/basic
"$cli" pack "${common[@]}" -target linux-x64-gnu,linux-arm64-gnu,win32-x64 -source examples/advanced -out .gonapi-pack-advanced -name @gonapi-rehearsal/advanced
node tests/cross.cjs .gonapi-pack-advanced --targets linux-x64-gnu,linux-arm64-gnu,win32-x64
node tests/archives.cjs .gonapi-pack-advanced .gonapi-linux/advanced-linux
"$cli" gen "${common[@]}" -all -source examples/advanced -out .gonapi-gen-advanced -name @gonapi-rehearsal/advanced
node tests/archives.cjs --loader .gonapi-gen-advanced .gonapi-linux/advanced-loader
