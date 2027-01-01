#!/usr/bin/env bash
# Type-check the generated declarations, including negative examples.
set -euo pipefail
out=${1:-dist}
test -f "$out/index.d.ts"
sample=$(mktemp -d "$out/types.XXXXXXXX")
trap 'rm -rf "$sample"' EXIT
cat > "$sample/consumer.ts" <<'TS'
import { add, noop, divide, echo, copyBytes, copyView, read, makeUser, doubleAsync, Counter, counterAlias, type User } from '../index.js'
import type { Buffer } from 'node:buffer'

const user: User = makeUser(1)
const sum: number = add(divide(1, 2), read(user))
const text: string = echo(user.name)
const bytes: Buffer = copyBytes(new Uint8Array(3))
const viewed: Buffer = copyView(bytes)
const counter = new Counter()
const n: number = counter.increment()
const alias: Counter | null = counterAlias(counter)
if (alias) alias.dispose()
// @ts-expect-error a direct pointer result may be nil
const requiredCounter: Counter = counterAlias(null)
const nothing: void = noop()
const task: Promise<number> = doubleAsync(n, { signal: new AbortController().signal })

// @ts-expect-error numeric arguments required
add(text, 2)
// @ts-expect-error name is required
read({ id: 2, age: 3, active: true, score: 1 })
// @ts-expect-error promise, not a synchronous result
const bad: number = doubleAsync(1)
// @ts-expect-error wrong element type
copyBytes(new Float64Array(2))
// @ts-expect-error no arguments
new Counter(1)
TS
./node_modules/.bin/tsc --strict --noEmit --types node --target es2022 \
  --module nodenext --moduleResolution nodenext "$sample/consumer.ts"
