#!/usr/bin/env bash
set -euo pipefail
for target in FuzzDirective FuzzName; do
  go test ./internal/compiler -run '^$' -fuzz "^$target$" -fuzztime "${FUZZ_SECONDS:-5}s" -parallel 2
done
