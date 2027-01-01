#!/usr/bin/env bash
set -euo pipefail

fuzz() {
  go test "./internal/$1" -run '^$' -fuzz "^$2$" -fuzztime "${FUZZ_SECONDS:-5}s" -parallel 2
}

fuzz compiler FuzzDirective
fuzz compiler FuzzName
fuzz codegen FuzzLiteral
go test ./examples/io -run '^$' -fuzz '^FuzzReaderChunks$' -fuzztime "${FUZZ_SECONDS:-5}s" -parallel 2
