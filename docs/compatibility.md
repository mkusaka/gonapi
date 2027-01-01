# Preview compatibility and onboarding review

The native preview has a verified path from Go source to an installed
package on the [previously tested hosts](roadmap.md#distribution-checks).
Neither the preview snapshots nor this review are a published stable
compatibility baseline. The [release checks](release.md) and remaining
qualification gates must pass for the exact final candidate; tagging and
publication remain subject to maintainer approval.

## Upgrade from the earlier preview

The hardening work deliberately changes some observable behavior and
generated declarations. Regenerate and rebuild from Go source with the
same CLI and Go module revisions; do not mix generated files or native
binaries from different revisions. Keep the following migrations in
consumer tests.

| Surface | Change and migration |
| --- | --- |
| Asynchronous errors | Argument conversion, setup and admission/capacity failures now reject the Promise rather than throw synchronously. Await the call or attach a rejection handler, including for invalid arguments. Failure to construct the Promise can still throw. Sync bindings still throw. |
| Error classification | Use stable `error.code`, not exact diagnostic text. Applications may return `napi.Error` or an error implementing `GonapiCode() string`; wrapped errors can retain their code. Go causes remain in Go and are not serialized to JavaScript. Invalid and reserved application codes fall back to `ERR_GONAPI`. A thrown JavaScript value still propagates unchanged. |
| Classes | Generated classes now have a nominal TypeScript brand and an idempotent `dispose()`. Rename an application method that conflicts with a reserved name. Multiple wrappers for the same Go pointer share an instance lock. Overlapping use can produce `ERR_GONAPI_BUSY`; accessing a disposed wrapper can produce `ERR_GONAPI_CLOSED`. Await methods before invoking the next operation on the same instance. Call an explicit application close method first if a resource needs deterministic teardown. |
| Data declarations | Input and result declarations are separated when their projections differ. Inputs accept optional fields and owned bytes as Uint8Array; outputs include required fields and owned bytes as Node Buffers. A changed record can gain a `Result`-suffixed interface, and foreign records have deterministic package-qualified names. Use the regenerated return type rather than assuming that an input interface describes the result. Multiple Go result values now produce typed tuples. |
| Added exports | The async runtime exposes `$gonapi` for bounded admission/concurrency policy and statistics. The compiler reserves names needed for JS/TypeScript interoperability (including `$gonapi`, `globalThis`, `__esModule` and the module export `then`). Rename conflicting exports with directives or wrappers. |
| CLI/config | Commands discover the nearest gonapi.toml up the directory tree. Relative configuration paths are relative to that file; explicit path flags are relative to the caller. Use `-config` for a different project, and keep separate output directories. The scaffold's pack:native script prepares the host target by default. Multi-target auto mode selects managed Zig, which does not include all macOS SDK libraries. Opt-in cache reuse is for development and does not carry release evidence forward. |
| Package layout | Root packages now include a `./stream` export with CJS, ESM and corresponding declaration files, plus third-party notices and optional application license. Update archive allowlists; do not hardcode a previous file inventory. The main package continues to pin each native platform dependency to its exact version. |
| Node version | The npm manifest explicitly declares Node.js 22 or newer. This floor reflects the tested release lines, not every runtime implementing Node-API 8. |

For example, replace a synchronous error assertion on an async call with a
rejection assertion:

```js
import assert from 'node:assert/strict'
import { doubleAsync } from './dist/index.mjs'
await assert.rejects(doubleAsync('not a number'), {
  code: 'ERR_INVALID_ARG_TYPE'
})
```

See [runtime errors](runtime.md#errors), [classes](runtime.md#classes-and-failure-boundaries),
[declarations](compiler.md#interoperability-limits), [developer workflow](ux.md)
and [package contents](packaging.md) for the complete contracts.

### Reuse existing Go code

An importable package with ordinary supported function signatures needs no
gonapi dependency or annotations when selected with `-import` and
`-include`. Package resolution uses the application's Go module and workspace
including build tags and local replacements. Ordinary Go types, named
scalars/containers and exported foreign records can cross the boundary;
private record fields are not projected. The helper
[napi package](../napi/napi.go) is optional and must match the CLI revision
when used. It provides explicit typed views and application error codes;
[napi.Stream](../napi/stream.go) supplies a bounded owned-value queue.

Not every Go API is a supported direct signature:

- Arbitrary interfaces (including io.Reader/io.Writer), recursive data,
  unsupported field types and class handles nested in containers or tuples
  need an explicit concrete adapter. Private invariants may also require
  an adapter even when the exported record fields are representable.
- Generic algorithms remain ordinary Go. Export a concrete wrapper and
  a named local alias where required, not a generic function.
- A scoped synchronous callback uses `func(T) (R, error)` with supported
  data. It may not retain JS access after its active invocation or use a
  different thread. Promise-returning callbacks and unrestricted async JS
  callbacks are unsupported. Use a bounded cancellable pull stream for
  application events.
- `[]byte` inputs and results are owned copies across the boundary. A final
  direct synchronous typed view can be borrowed only where the generator
  knows no later operation can reenter JavaScript; never retain it.
  Asynchronous and nested inputs are snapshots.
- A leading context enables cooperative asynchronous cancellation. It
  cannot interrupt an ordinary blocking I/O operation or undo its effects.
  Native classes serialize use of the same instance, not all application
  goroutines. Applications own resources and producer lifetimes.
- The source must build as an importable Go package for each selected
  target. Existing cgo/native-library dependencies can need a compatible
  system compiler or sysroot; the managed Zig backend is not a universal
  native dependency distribution. Ordinary Go 1.27.5 packages targeting
  Darwin can also require SDK libraries missing from managed Zig 0.14.1.
  Use the native macOS toolchain and the
  [multi-host release procedure](release.md#release-rehearsal-artifacts).

See the [compiler contract](compiler.md), [existing package example](recipes.md#export-existing-functions),
[io.Reader adapter](recipes.md#adapt-an-existing-ioreader) and
[bounded event streams](runtime.md#bounded-event-streams).

## Stable surfaces to exercise

| Surface | Upgrade check |
| --- | --- |
| Selection and naming | Preserve `export`, `class`, `constructor` and `method` under the `//napi:` and `//gonapi:` prefixes, explicit names and initialism handling. An include list selects package functions by Go name and bypasses annotation aliases. |
| CLI/config and build | Use matching Go releases for the CLI and source toolchain. Keep unknown TOML keys as errors; explicit tags and include flags replace their configured lists. Test on the host target. Exercise doctor, the generated scaffold, nested configs, local replacements, offline managed builds and edited output protection. Restart Node after replacing a native binary. |
| JavaScript/TypeScript | Verify CommonJS, named ESM exports, ESM default binding, declarations for both NodeNext consumer modes and the stream subpath. `int64` and `uint64` use BigInt; `int` and `uint` use safe numbers. Integer ranges and fixed array lengths still need runtime validation. |
| Cancellation and ownership | Exercise application errors, invalid async arguments, saturation, cancellation, retained class references, busy locks, disposal and Worker cleanup. Preserve `AbortError` and `ABORT_ERR`. Abort does not roll back side effects. |
| npm distribution | A single package contains its binary. A split loader pins every platform dependency to the exact loader version. Check CJS, ESM, types, manifest contents and actual installation with optional dependencies enabled. |

The runtime targets 64-bit Node-API 8. The
[earlier Native CI](https://github.com/mkusaka/gonapi/actions/runs/52786967394)
passed with Node 22, 24 and 26 on Linux x64 glibc, and Node 24 on Linux arm64
glibc, macOS arm64 and Windows x64. Those results are historical, not a
claim about the changed candidate. The reference development environment
uses Go 1.27.5, Node.js 24 and managed Zig 0.14.1; declaration tests select
TypeScript 6.0.3 and Node types 24.19.5. Keep toolchain versions and dependency
checksums with each candidate.

## Historical preview changes

The [earlier review](https://github.com/mkusaka/gonapi/compare/3b139a6...b055d53)
recorded CRLF normalization on Windows and clearer split-loader diagnostics.
When recovering a missing platform dependency, do not extract a path or
match Node's former message text. A dependency inside a resolved module may
also raise `MODULE_NOT_FOUND`; inspect the dependency before assuming it was
omitted. See [loader recovery](recipes.md#recover-a-missing-platform-package).

Async modules capture the Promise constructor and optional resolver factory
when loaded. They fall back to the constructor if `Promise.withResolvers`
is absent or non-callable; replacement after loading has no effect. A
throwing or malformed factory may fail synchronously. See the
[resolver tests](../tests/promise.cjs).

The [41353bcc comparison](https://github.com/mkusaka/gonapi/compare/e6e5821...41353bcc)
introduced selective synchronous byte staging and stripping Windows release
debug data in the managed Zig backend; it did not extend borrowed lifetimes.
Its [historical native matrix](https://github.com/mkusaka/gonapi/actions/runs/52845432335)
passed. Refresh old binary digests and verify new builds independently.

## Remaining release evidence

- Repeat the native matrix and verification suite for the changed candidate.
  Preserve [lifecycle evidence](../verification/README.md) for the exact
  candidate, including an uninterrupted 24-hour run and original log.
  Short/count-only profiles cannot satisfy that gate.
- Compare independent clean archive builds with reuse disabled, verify
  actual target-host installations and review the
  [release rehearsal](release.md#release-rehearsal-artifacts).
- Compare matched ownership and validation policies in repeated performance
  measurements. Record slower cases and limits rather than generalizing
  a favorable result.
- Review [package contents](packaging.md), the application dependency
  inventory, [project license](../LICENSE), bundled [Node-API header license](../internal/codegen/assets/LICENSE)
  and Go SDK notices. Generated packages include bundled component notices;
  the application's own license and dependencies require separate review.
- Record changes and open gates before obtaining maintainer approval to
  tag or publish. This review does not assert P7 or P8 completion.
