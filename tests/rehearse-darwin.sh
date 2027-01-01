#!/usr/bin/env bash
# Build the advanced fixture against the macOS system SDK.
set -euo pipefail
cli=$1
version=$2
"$cli" pack -cache=false -compiler system -target darwin-arm64 -source examples/advanced -out .gonapi-pack-advanced \
  -name @gonapi-rehearsal/advanced -version "$version" -license MIT -license-file "$PWD/LICENSE"
node tests/cross.cjs .gonapi-pack-advanced --targets darwin-arm64
node tests/archives.cjs .gonapi-pack-advanced .gonapi-darwin/advanced-darwin
