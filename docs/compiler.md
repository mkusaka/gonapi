# Compiler contract

## Input

The source must be an importable package. Its ordinary Go build, including platform filters and build tags, determines the binding surface. The frontend calls `go list -export`, parses only the selected root source files for annotations, and reads Go's compiled type information with `go/importer`. This accepts source that uses cgo internally and avoids type checking the same dependency graph twice. The CLI and the Go executable should use matching compiler versions.

The frontend normalizes declarations into a package IR shared by the native binding generator and the TypeScript emitter. Fields preserve declaration order. Exported functions are visited in filename order and then source order. The IR contains module import paths but does not include build directories.

## Export rules

Put an annotation on the declaration's Go doc comment. The `//gonapi:` prefix is also recognized. Only exported, non-generic Go functions are eligible.

| Annotation | Effect |
| --- | --- |
| `//napi:export` | Export a package function. `FetchURL` becomes `fetchURL`, `URLForID` becomes `urlForID`. |
| `//napi:export name=parse` | Select an explicit JavaScript identifier. |
| `//napi:class` | Give an exported struct a JavaScript class identity. Its fields stay private. |
| `//napi:constructor` | Supply the one synchronous function returning `*Class` or `(*Class, error)`. |
| `//napi:method` | Bind a method on an annotated class. Supports `name=` like package functions. |

An explicit nonempty include list instead selects only the named Go package functions. No source annotations are required in that mode. Unknown or duplicate entries are errors.

Use ASCII identifiers for JS exports, with a letter, underscore or dollar sign at the start. Use `name=` when a Go name would be reserved in JavaScript. The compiler diagnoses collisions after conversion. Struct properties can contain printable Unicode and punctuation. A `napi` field tag overrides the `json` tag. Use `-` to skip a field. Fields marked `optional`, `omitempty` or `omitzero` may be absent on input. The native encoder always writes them on output. Embedded fields use their declared name without flattening.

## Signature rules

| Go type | JS or TypeScript representation |
| --- | --- |
| `bool`, `string`, `float32`, `float64` | `boolean`, `string`, `number`, `number` |
| Signed and unsigned integers up to 32 bits | `number`, checked against the Go range |
| `int`, `uint` | Safe integer `number`, unsigned values must also be nonnegative |
| `int64`, `uint64` | `bigint` |
| `[]byte` | `Uint8Array` input, Node Buffer result |
| `napi.BufferView`, named napi typed arrays | `Uint8Array` or the corresponding JS typed array |
| `*T` | `T \| null` |
| Direct `*Class` | Instance of the annotated class, or `null` outside constructors |
| Direct synchronous `func(T) (R, error)` | A synchronous JavaScript callback `(value: T) => R` |
| `[]T`, `[N]T` | Array with length checked at runtime for fixed arrays |
| `map[string]T` | Object with string keys |
| Exported record | TypeScript interface with one field per selected Go field |
| Exported named scalar or container | Its underlying supported representation |
| `time.Time` | A JavaScript Date, with millisecond precision in UTC |
| `time.Duration` | Signed 64-bit bigint in nanoseconds |
| `...T` | Rest parameter, including `...byte` as separate numbers |

Each function may return zero or more values followed by an optional built-in
`error`. Multiple values return a JavaScript array with a TypeScript tuple
type in Go declaration order. A first `context.Context` parameter is implicit
and changes the return type to a Promise. Non-variadic asynchronous functions
accept a trailing optional options object with an AbortSignal. Standard
asynchronous argument, setup and capacity failures reject that Promise.
If its construction itself fails, the call can still throw.

Go type aliases resolve to their target. Unsupported declarations fail before
wrapper generation. Examples include generic functions, recursive value
types, arbitrary interfaces, non-string map keys, and class handles nested
inside containers or result tuples. An annotated class must have one
constructor. Other exported functions and methods may take direct nullable
class pointer parameters and return direct class pointers, including from
async methods. The native runtime preserves shared identity and does not
run the constructor again when returning an existing pointer. The generated
class declaration includes a private nominal brand and an idempotent
`dispose()` method. Both names are reserved for the binding.

Callbacks must be direct synchronous parameters with the specific Go
signature `func(T) (R, error)`, where both types are supported data (not
callback or class handles). The TypeScript parameter uses the output
projection of `T` and the input projection of `R`. The runtime rejects calls
after the originating synchronous binding returns or on a different
thread. A JavaScript exception is propagated unchanged to the original
caller. See [runtime ownership](runtime.md#scoped-synchronous-callbacks).
There is no unrestricted JavaScript handle or async callback API.

## Checks

Run `go test ./internal/compiler` for IR, declaration, directive and property tests. Fuzz targets are `FuzzName` and `FuzzDirective`. To check the generated declarations against the basic example, install TypeScript and Node types as development dependencies, build the example, then run `bash tests/types.sh dist`.

## Binding an existing package

From a Go module, select an import path and name the functions to expose. This command wraps two standard library functions without source changes.

```sh
go run ./cmd/gonapi build -import strings -include TrimSpace,HasPrefix -out dist
node -e "const {trimSpace,hasPrefix}=require('./dist'); console.log(hasPrefix(trimSpace('  Go  '),'G'))"
```

The source module must already resolve the import path. The same restrictions as any Go client apply to internal packages. The include list uses Go names and bypasses function name overrides. To rename a function or adapt a signature, add a local wrapper.

## Generic algorithms

The [generic example](../examples/generic/generic.go) exposes a concrete instantiation through an ordinary wrapper and names the record with `type IntBounds = Bounds[int32]`. The compiler needs the exported local alias in each signature to generate a stable TypeScript name. A raw `Bounds[int32]` result has no such name. Generic function exports and parameterized aliases remain unsupported.

```sh
go run ./cmd/gonapi build -source ./examples/generic -out dist
node -e "const {measure,contains}=require('./dist'); console.log(contains(measure([1,4]),3))"
```

## Interoperability limits

A module cannot export a function named `then`, as dynamic import would treat the namespace as a thenable. The names `globalThis`, `__esModule` and `$gonapi` are reserved for type declarations and module interoperability. Methods live in separate namespaces, but a class method also cannot bind as `then`: Promise resolution treats callable `then` properties as thenables and would not deliver the class object. Use `name=...` to rename such methods. Locally declared types such as `Record` are valid. In that case the emitter qualifies the corresponding TypeScript built-in through `globalThis`.

Records must use supported field types, even inside a generic alias.
Exported scalar, container and record types from ordinary imported packages
are supported without application wrappers. Imports used by generated Go
receive deterministic aliases. Foreign record TypeScript names include
the declared package name and a suffix if needed to avoid collisions.
Private fields and omitted fields are never projected. These are data
records, so library types with private invariants may need an explicit
adapter. Fixed array lengths and integer ranges are runtime checks.

Input records permit optional fields to be omitted and accept `Uint8Array`
for owned bytes. When output types differ, the declaration file also
includes a result interface, with a name derived from the input name and
`Result`. Required output fields are present and owned byte results are
typed as Node Buffers even when nested. Unchanged record shapes share the
same interface. Date conversion rejects an invalid JavaScript Date, drops
Go sub-millisecond precision on output, and rejects dates outside the
JavaScript range.

## Matching the build context

Set `tags = ["custom", "feature"]` in the `[build]` section of `gonapi.toml` or pass `-tags custom,feature`. The flag replaces the configured list. The selected Go files, generated bindings, native compilation and `gonapi test` use the same tags. `test` runs on the host target. For a foreign target, use `pack` and run Node tests on a matching host.

Use `-offline` for a pre-populated Go module cache and an installed compiler. This disables Go module and toolchain downloads during package loading, tests and compilation. User test code can still access the network.
