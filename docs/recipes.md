# Native add-on recipes

Run these examples from the repository root with Go 1.27.5 and Node.js 24.
Commands use a POSIX shell. They invoke the checkout directly, so no CLI
installation is needed. Each build uses a dedicated subdirectory of `dist`.
If you already use `dist` as a managed gonapi output, use a fresh checkout
or change the output paths and JavaScript imports together.

## Check the API before linking

```sh
go run ./cmd/gonapi doctor
go run ./cmd/gonapi explain -source ./examples/basic
go run ./cmd/gonapi gen -source ./examples/basic -out dist/inspect
```

`explain` prints TypeScript. Check the names and the parameter order.
`gen` also writes the generated C and Go bindings under
`dist/inspect/generated`. Use `build -emit-c` if you want the same files
alongside a loadable binary. Go still compiles the input package to obtain
type information.

## Export existing functions

```sh
go run ./cmd/gonapi build -import strings -include TrimSpace,HasPrefix -out dist/strings
node -e "const s = require('./dist/strings'); console.log(s.hasPrefix(s.trimSpace('  Go  '), 'G'))"
```

This prints `true`. The include list contains exported Go names. The generated
module contains only `trimSpace` and `hasPrefix`. Select a dependency of your
own module with `-source` pointing to that module and `-import` set to the
dependency's Go import path.

## Return nested data or a Go error

The [CSV wrapper](../examples/csv/csv.go) returns `([][]string, error)`.
The caller gets an array of rows or a thrown error.

```sh
go run ./cmd/gonapi build -source ./examples/csv -out dist/csv
node <<'JS'
const { parse } = require('./dist/csv')
const assert = require('node:assert/strict')
assert.deepEqual(parse('name,city\n"Doe, Jane",東京\n'), [['name', 'city'], ['Doe, Jane', '東京']])
assert.throws(() => parse('a,b\nc\n'), /wrong number of fields/)
JS
```

## Reuse a Buffer during asynchronous work

The [gzip wrapper](../examples/compression/compression.go) takes a leading
`context.Context`. Go receives a snapshot of the input before JavaScript
regains control. A caller can reuse its buffer immediately.

```sh
go run ./cmd/gonapi build -source ./examples/compression -out dist/gzip
node --input-type=module <<'JS'
import { compress } from './dist/gzip/index.mjs'
import { gunzipSync } from 'node:zlib'
import assert from 'node:assert/strict'
const data = Buffer.from('first message')
const pending = compress(data)
data.fill(0)
assert.equal(gunzipSync(await pending).toString(), 'first message')
JS
```

For a synchronous example with an explicit borrowed input, compare
`copyView` and `copyBytes` in [basic](../examples/basic/basic.go).
Both return independent Buffers. Borrowing is available only for the final
direct synchronous view. See [ownership](runtime.md#ownership) before
mutating or storing input data.

## Adapt an existing io.Reader

Arbitrary Go interfaces such as `io.Reader` and `io.Writer` are not
JavaScript boundary types. Keep the existing implementation and adapt it
through a small concrete class instead. The [Reader example](../examples/io/reader.go)
wraps any ordinary `io.Reader` in Go, exposing:

- `new Reader(buffer)` for the example's in-memory reader. Adapt this
  class in the binding package; a Go factory in that package may return
  `WrapReader(existingReader)` instead, transferring its ownership.
- `reader.read(limit, { signal })` returning a Promise of
  `[Buffer, boolean]`, an owned byte chunk and a done flag. The example
  bounds each chunk to 1 MiB.
- `reader.close()` to close the underlying resource, then
  `reader.dispose()` to release the native binding handle.

```sh
go run ./cmd/gonapi build -source ./examples/io -out dist/io
node --input-type=module <<'JS'
import { Reader } from './dist/io/index.mjs'
const reader = new Reader(Buffer.from('existing Go reader'))
try {
  const chunks = []
  for (;;) {
    const [chunk, done] = await reader.read(8)
    if (done) break
    chunks.push(chunk)
  }
  console.log(Buffer.concat(chunks).toString())
} finally {
  try { reader.close() }
  finally { reader.dispose() }
}
JS
```

Go's Read contract permits returning bytes together with an error. The
adapter yields those bytes first and reports EOF as done, or another
terminal error as a rejected Promise, on the following pull. It treats all
non-EOF errors as terminal; adapt this if a particular source defines
recoverable errors. It uses
`napi.Error{Code: "ERR_READER_READ", Message: "reader failed", Cause: err}`
so Go can still check the original error with `errors.Is` or `errors.As`,
while JavaScript receives a stable code and public message only.

An ordinary blocking Read cannot be interrupted just by canceling a
context. The adapter checks the context before reading and between
empty reads; a read already in progress needs source-specific cancellation,
such as a supported read deadline or context-aware operation. A canceled
Promise also cannot roll back bytes consumed by a completed read. Native
methods on one instance are serialized: await each pull before closing the
reader, and arrange interruption separately if the source can block.
The example's Close is synchronous; use a context-aware async adaptation
instead if closing the real resource may block.
For streams of Go-owned application events instead of byte reads, see
[bounded event streams](runtime.md#bounded-event-streams).

## Check a concrete generic wrapper

```sh
go run ./cmd/gonapi build -source ./examples/generic -out dist/generic
node <<'JS'
const { measure, contains } = require('./dist/generic')
const limits = measure([42, -6, 0])
console.log(limits.min, limits.max, contains(limits, 43))
JS
```

The result is `-6 42 false`. The [wrapper](../examples/generic/generic.go)
chooses `int32` and names the resulting record `IntBounds`. The underlying
algorithm remains generic. Check [signature rules](compiler.md#signature-rules)
before exposing other instantiations.

## Exercise a class and cancellation

```sh
go run ./cmd/gonapi build -source ./examples/basic -out dist/basic
node --input-type=module <<'JS'
import { Counter, wait } from './dist/basic/index.mjs'
import assert from 'node:assert/strict'
const a = new Counter()
const b = new Counter()
assert.deepEqual([a.increment(), a.increment(), b.increment()], [1, 2, 1])
const controller = new AbortController()
const pending = wait(3000, { signal: controller.signal })
controller.abort()
await assert.rejects(pending)
JS
```

Cancellation depends on the Go function observing the context. Methods on
the same instance can fail if they overlap. Await a pending call before
invoking the next method when order matters.

## Run integration checks

```sh
node --test tests/examples.test.cjs
```

This suite builds a temporary CLI and loads six generated native modules.
It also compares [the digest example](../examples/digest/digest.go) with
Node on empty and offset byte views. For a real offline npm installation and
TypeScript test, follow the [platform dry run](release.md#platform-dry-run).

Remove an individual output with `go run ./cmd/gonapi clean -out dist/csv`.
The command checks the previous manifest. Save any edits to generated files
elsewhere before replacing or cleaning a build.

## Choose names and versions for a split package

```sh
go run ./cmd/gonapi pack -source ./examples/basic -name @example/math -version 1.2.0-rc.1 -out npm
```

The loader and its platform dependencies use the same exact version. Keep
each component of the package name lowercase and start it with a letter or
digit. Dots, underscores and hyphens can follow. Leave room within npm's
214-character limit for a platform suffix such as `-linux-arm64-gnu`.
An unscoped name cannot be `node_modules`, `favicon.ico` or a Node core
module name. For example, use `@example/fs` in place of `fs`.

Use a canonical version like `1.2.0` or `1.2.0-rc.1`. Numeric prerelease
components cannot have leading zeros. The CLI excludes build metadata and
limits core numbers to JavaScript's safe integer range. The local checks
do not reserve a name or check registry availability.

## Type-check advanced declarations

After installing the TypeScript and Node type packages from the
[platform dry run](release.md#platform-dry-run), compile the advanced
example and its consumer.

```sh
go run ./cmd/gonapi build -source ./examples/advanced -out dist-advanced
node --expose-gc tests/advanced.cjs
./node_modules/.bin/tsc --strict --noEmit --types node --target es2022 --module nodenext tests/advanced.ts
```

The [consumer](../tests/advanced.ts) checks nested records, nullable fields,
typed arrays, BigInt, variadic arguments and asynchronous instance methods.
Its negative cases fail the build if an invalid call becomes accepted.

## Recover a missing platform package

The loader expects a platform-specific dependency, for example
`@example/addon-linux-x64-gnu` for `@example/addon` on Linux x64 with glibc.
Its npm dependency is optional so other platforms can skip it. A matching
binary is required at runtime.

When the loader reports `MODULE_NOT_FOUND` and names that dependency, check
that its version matches the loader and that its archive contains
`addon.node`. Inspect your install flags and lockfile. If the dependency
is already locked and available, reinstall from a clean project checkout.

```sh
npm ci --include=optional
```

`npm ci` replaces the project's installed dependencies. If the lockfile lacks
the required platform entry, regenerate and review it with optional
dependencies enabled before retrying. An offline installation needs the
matching archives in its cache or local package sources.

In a Linux x64 check with Node 24.24.0 and npm 11.21.3, both the plain
`basic` package and scoped `@example/addon@1.0.0-rc.1` worked with CommonJS
and ESM. Omitting optional dependencies or removing the installed
`addon.node` caused both loaders to fail. A clean installation from a v3
lockfile containing the local tarballs restored both packages. This
exercise used offline archives and did not test registry publication.

The generated diagnostic omits local paths. Node itself can print paths
in stack traces and other errors. Redact those before sharing logs.
A resolved module's own initialization errors retain their original
messages, including a nested `MODULE_NOT_FOUND`.

## Selecting a compiler on Windows

For a native Windows build, auto mode honors an existing `CC`, then looks
for GCC on PATH and otherwise selects Zig. The CLI does not discover MSVC
projects. `doctor` reports PATH availability separately from the managed
compiler cache. A false Zig PATH check does not rule out a successful managed
build. Set `GONAPI_ZIG` only to use a trusted external Zig executable. That
override bypasses the managed download and its archive checksum.
