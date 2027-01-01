# gonapi

Compile Go functions into native Node.js packages with TypeScript declarations.
Write an ordinary importable Go package. The compiler generates specialized
Node-API 8 callbacks and a cgo entry point. Consumers install prebuilt npm
packages without a Go or C compiler.

[Why generate a C wrapper?](docs/wrapper.md) explains the call path, the
purego experiment and the build-time trade-offs.

**Development preview.** See the [roadmap](docs/roadmap.md) for platform
evidence and open release checks. No WebAssembly backend is included.

## First add-on

Use Go 1.27.5 and Node.js 24 for the reference development environment.
From a checkout, install the CLI and create an example project.

```sh
go install ./cmd/gonapi
gonapi new hello -module example.com/hello -name @example/hello
cd hello
gonapi doctor
npm run build
npm test
node -e "console.log(require('./dist').add(20, 22))"
```

The scaffold includes an ordinary Go module, Go and JavaScript tests,
an npm project, TypeScript type checking and development scripts. Run
`npm install` and `npm run typecheck` to check the generated declarations.
The generated project includes this function.

```go
package addon

//napi:export
func Add(a, b float64) float64 { return a + b }
```

Run `gonapi init` inside an existing module to write configuration without
replacing source files. To expose unmodified functions, run this from an
importable Go module.

```sh
gonapi build -import strings -include TrimSpace,HasPrefix -out strings-addon
node -e "console.log(require('./strings-addon').trimSpace(' hello '))"
```

See the [developer workflow](docs/ux.md) for monorepos, local module
replacements, compiler diagnostics, offline builds and watch configuration.

## Using Go from JavaScript

Functions returning `(T, error)` throw on failure. Put `context.Context` first
to return a Promise. Non-variadic calls also accept trailing `{ signal }`. Cancellation
is cooperative. Long-running functions should observe the context. Synchronous
calls block the JavaScript event loop.

```go
//napi:export
func Double(ctx context.Context, value int32) (int32, error) {
    return value * 2, ctx.Err()
}
```

```js
import { double } from './dist/index.mjs'
const controller = new AbortController()
console.log(await double(21, { signal: controller.signal }))
```

The compiler also supports named scalars and containers, concrete imported
records, multiple data results (TypeScript tuples), `time.Time` (Date) and
`time.Duration` (BigInt). Class bindings support independent handles to the
same instance and explicit `dispose()`. For typed synchronous JS callbacks,
bounded asynchronous work, and cancellable `for await` event streams, see the
[runtime contract](docs/runtime.md). The generated package exposes a
`./stream` subpath for the JS iterator helper. Go packages that use the optional
`napi` helpers should pin a matching gonapi module version; see the developer
workflow for preview usage.

Use ordinary `[]byte` for independent storage. To borrow the last direct synchronous input,
use `napi.BufferView` from `github.com/mkusaka/gonapi/napi`. Never retain a
borrowed view or pass it to a goroutine. Copy before retaining it. Async inputs
are snapshots. Outputs are independently owned. Use BigInt for 64-bit integers.

See [worked examples](docs/recipes.md) and the [compiler contract](docs/compiler.md) for directives, type mapping
and limitations. See [basic](examples/basic) for records, cancellation and
classes, [advanced](examples/advanced) for typed arrays, [generic](examples/generic)
for concrete aliases, and the [CSV](examples/csv), [compression](examples/compression)
and [digest](examples/digest) examples for library wrappers. The
[reader](examples/io) adapter shows how to reuse an ordinary `io.Reader`
with owned chunks, partial-result handling and explicit resource lifetime.

## Builds and distribution

```toml
[package]
name = "@example/addon"
version = "0.1.0"
source = "."

[build]
compiler = "auto"
napi_version = 8
targets = ["linux-x64-gnu", "linux-arm64-gnu", "darwin-arm64", "win32-x64"]
```

Save as `gonapi.toml`. The CLI uses a local host compiler when available.
Cross builds default to a managed, checksum-verified Zig download. Extraction
requires tar. Use `gonapi toolchain install` to prefetch, `-compiler zig` to
force Zig or `-compiler system` to use your configured compiler. For offline
work, populate the Go module cache and toolchain first, then pass `-offline`.
Dependencies requiring additional native libraries may need a custom sysroot.
Managed Zig's Darwin SDK coverage is incomplete: Go packages using even
ordinary `fmt` or `os` can require a system library missing from its bundled
stubs. Use a native macOS host with the system Apple SDK for those targets,
or an appropriately configured and licensed SDK cross toolchain. Follow the
[multi-host packaging procedure](docs/packaging.md#multi-host-packaging-when-the-macos-sdk-is-required)
to combine verified archives without changing Go networking semantics.

| Command | Result |
| --- | --- |
| `gonapi doctor [-check] [-json]` | Inspect the selected source and tools; optionally link and load the addon |
| `gonapi explain` | Print generated declaration surface |
| `gonapi gen` | Emit sources for inspection without linking |
| `gonapi build -emit-c` | Build a single package and preserve generated sources |
| `gonapi dev` | Rebuild on source, local dependency and workspace changes |
| `gonapi test` | Run Go tests, build and run Node tests |
| `gonapi pack` | Prepare a loader and configured or explicitly selected platform packages (host by default) |
| `gonapi pack -all` | Build all supported targets when the required toolchains are available |
| `gonapi clean -out dist` | Remove an unchanged output directory |

The watcher reads project configuration and discovers local dependencies.
Configure extra watch roots for build inputs outside the local Go graph.
Use separate output directories for local builds and package staging. Generated
directories are replaced only when their contents match the last manifest.
A build reserves a temporary package directory inside the source tree. Avoid
concurrent builds of the same target in that directory.

`pack` prepares directories under `npm`. Each native package is an exact-version
optional dependency of `npm/main`. Run `npm pack` in each prepared directory to
create archives. Keep optional dependencies enabled on installation. Linux
targets require glibc. Check each target on its own host before publishing.

## Development

- [Architecture and trade-offs](docs/design.md)
- [Developer workflow](docs/ux.md)
- [Compatibility review](docs/compatibility.md) and [package inventory](docs/packaging.md)
- [Benchmarks](benchmarks/README.md)
- [Verification and stress tests](verification/README.md)
- [Contributing](CONTRIBUTING.md) and [release procedure](docs/release.md)

MIT. Bundled Node-API headers retain their [upstream license](internal/codegen/assets/LICENSE).
