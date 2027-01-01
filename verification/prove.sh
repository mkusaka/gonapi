#!/usr/bin/env bash
# Verify the actual compiler code and the helper embedded in every generated wrapper.
set -euo pipefail
cd "$(dirname "$0")/.."
proof=$(mktemp -d)
trap 'rm -rf "$proof"' EXIT
cp internal/verify/identifier.go "$proof"
{ echo 'package verify'; echo; cat internal/codegen/assets/bounds.gotxt; } > "$proof/bounds.go"
sed 's/^package napi$/package verify/' napi/ring.go > "$proof/ring.go"
test "$(grep -h '^ensures ' "$proof"/*.go | wc -l)" -eq 15
args=(--overflow -i identifier.go bounds.go ring.go)
if [[ -n ${GOBRA_JAR:-} ]]; then
  (cd "$proof"; java -Xss32m -jar "$GOBRA_JAR" "${args[@]}")
else
  # Gobra v26.09, Linux amd64. Mount only staged sources, without network access.
  docker run --rm --network none -v "$proof:/gobra/rules:ro" \
    ghcr.io/viperproject/gobra@sha256:5e96431b06c2e6209aa767df9153bb4cf8b2620598598f1d7d3f3a74c09c14f9 \
    --overflow -i rules/identifier.go rules/bounds.go rules/ring.go
fi
