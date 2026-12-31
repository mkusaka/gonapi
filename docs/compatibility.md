# Preview compatibility and onboarding review

The native preview has a verified path from Go source to an
installed package on the [tested hosts](roadmap.md#distribution-checks).
Keep stable distribution pending the [release checks](release.md).
This review does not authorize a tag, publication or a compatibility guarantee.

## Scope and changes

Reviewed [`b055d53`](https://github.com/mkusaka/gonapi/commit/b055d53178ae9b04ec21e41478075c0704e727055564f83a0b161780f9ba00e1)
against [the earlier development snapshot](https://github.com/mkusaka/gonapi/compare/3b139a6...b055d53).
Neither is a published compatibility baseline. The subsequent documentation
revision `0d628ea` changed the roadmap and benchmark notes only.

No public Go declarations, annotation syntax, CLI options, configuration keys,
TypeScript signatures, package layout or version floors changed in that
comparison. Windows template generation now normalizes CRLF. The split loader
reports missing platform packages and missing native binaries with a clearer
message. A resolved module's own initialization error still propagates.
The glibc diagnostic now applies to a failed native library load.

**Migration for error handlers.** Stop matching Node's former message text
or extracting a filesystem path. Check `error.code`, retain the original
error for diagnosis and inspect the dependency before suggesting a reinstall.
A dependency inside a resolved module may also raise `MODULE_NOT_FOUND`.
The code alone does not identify an omitted platform dependency.
See the [recovery procedure](recipes.md#recover-a-missing-platform-package).

## Changes after the reviewed revision

The package generator now includes `THIRD-PARTY-NOTICES.txt` at the root of
every npm package. Update downstream archive allowlists for this extra file.
The `generated/` source inventory is unchanged. The application license
field remains unset. See [package contents](packaging.md) for the expected
files and notice review. Repeat the native matrix for changes after
`b055d53` before carrying its results forward.

Async modules capture the Promise constructor and the available resolver
factory when loaded. If `Promise.withResolvers` is absent or non-callable,
the runtime uses the constructor. Replacing the factory later has no effect.
A throwing or malformed factory can fail a call synchronously. Run the
[resolver tests](../tests/promise.cjs) if the host changes its Promise
implementation. This fallback alone provides no additional host coverage.

## Onboarding findings

1. **Build from a checkout.** The module and scaffold specify Go 1.27.5.
   Use a matching Go executable for export data. From the repository root,
   `go run ./cmd/gonapi doctor` checks tool discovery. The [first add-on](../README.md#first-add-on)
   uses `go install` and assumes its executable directory is on PATH.
   Discovery alone cannot establish that a compiler can link the target.
2. **Choose a writable, importable source package.** Use `new` for an empty
   project or `init` inside an existing module. Keep generated output separate
   from source files. Use `explain` to review declarations before building.
   `gen` still compiles the input for type information. A native build needs cgo
   and a C toolchain. The managed compiler is Zig 0.14.1. Offline use requires
   a populated module cache and a suitable compiler already available.
3. **Run both sides of the boundary.** The [CLI smoke test](../tests/examples.test.cjs)
   creates a project with spaces in its name, checks configuration and flag
   precedence, replaces generated output with a working add-on, invokes Node
   and checks that cleanup refuses edited files. It runs on Linux x64 with
   Node 24. For an existing library start with the [import example](recipes.md#export-existing-functions).
4. **Test the archive consumers receive.** The [platform test](../tests/platform.cjs)
   checks manifest constraints, archive contents, omitted dependencies,
   lockfile recovery, both JS loaders and strict TypeScript consumers.
   End users need a matching prebuilt binary. Installing a package with
   optional dependencies disabled can leave the loader without one.

## Compatibility surface to preserve

| Surface | Current behavior and upgrade checks |
| --- | --- |
| Go API | The public [napi package](../napi/napi.go) declares `BufferView` and ten typed-array slice types. Ordinary signatures need no import. A module using these types must resolve the matching gonapi dependency. Keep the CLI and library revisions aligned. |
| Selection and naming | Preserve `export`, `class`, `constructor` and `method` under the `//napi:` and `//gonapi:` prefixes, including explicit names and initialism handling. An include list selects package functions by Go name and bypasses annotation aliases. Review [field tags and signature rules](compiler.md) before changing them. |
| CLI and configuration | Keep `[package]`, `[build]` and `[exports]` in `gonapi.toml` aligned with flags. Unknown keys fail. Flags such as `-tags` and `-include` replace their configured lists. `test` requires a host target. Rebuild after changing configuration and restart the Node process to load a replacement binary. |
| JavaScript and TypeScript | Preserve CommonJS, named ESM exports and the ESM default binding. Check `index.d.ts` with both NodeNext consumer modes. `int64` and `uint64` use BigInt. `int` and `uint` use safe numbers. Nullable pointers and optional input fields differ. TypeScript cannot enforce all integer ranges or fixed lengths. |
| Ownership | `[]byte` is copied in and returned as an independent Buffer. Only a final direct synchronous view is eligible for borrowing. Never retain it. Nested and asynchronous inputs are snapshots. An ownership change can affect correctness even if declarations stay identical. |
| Errors and lifetime | Synchronous Go errors throw. A leading `context.Context` produces a Promise, but argument checks and queue saturation can still throw synchronously. Application errors reject. Non-variadic async calls accept a trailing signal option. Cancellation is cooperative. Preserve `AbortError` and `ABORT_ERR`. Serialize methods on one instance to avoid a busy error. |
| npm distribution | Keep the `types`, `import` and `require` conditions in order. A single package contains its binary. A split loader pins each platform package at the same exact version. Test both configurations after changing the manifest, ABI or loader. |

The runtime targets 64-bit Node-API 8. [Native CI](https://github.com/mkusaka/gonapi/actions/runs/52786967394)
passed with Node 22, 24 and 26 on Linux x64 glibc and Node 24 on Linux arm64
glibc, macOS arm64 and Windows x64. Node 22 is the earliest tested line in
this matrix. No minimum for other environments follows from the ABI number.
Declaration tests use TypeScript 6.0.3 and Node types 24.19.5.
The root module pins its Go dependency in [go.sum](../go.sum).
Keep the exact toolchain versions and dependency checksums with each candidate.

## Remaining release evidence

- Repeat the matrix for any changed source. Preserve the [lifecycle evidence](../verification/README.md)
  for the exact candidate, including a continuous 24-hour run and the original
  log. The count profile alone cannot rule out slow leaks.
- Compare independent clean builds. Recheck the fix for
  [Windows metadata differences](design.md#repeated-cross-build-measurements).
  Verify performance on a quiet host with matching ownership policies.
- Review notices before publishing. The source includes the [project license](../LICENSE)
  and [Node-API header license](../internal/codegen/assets/LICENSE). Check
  these and the Go SDK text in each package's notice file. Inventory the
  application's own dependencies and license separately.
- Record any further behavior changes with concrete migration instructions.
  Obtain maintainer approval before tagging or publishing.

## Compatibility update for `41353bcc`

The [changes since `e6e5821`](https://github.com/mkusaka/gonapi/compare/e6e5821...41353bcc)
require no changes to existing application signatures, compiler directives,
CLI options, npm file lists or Node-API version. The advanced example adds
transfer fixtures. The notice file and Promise behavior described above
remain part of this revision.

- A direct synchronous `[]byte` input can skip temporary staging when every
  following argument is numeric or Boolean. Go still receives an owned copy.
  Large synchronous typed-array results still use independent JavaScript
  storage. Neither optimization extends a borrowed view's lifetime.
- Windows release builds using the CLI's Zig backend now strip debug data at
  the final link. Refresh any digest recorded for an older binary. The
  measured Windows x64 comparison used Zig 0.14.1 on Linux x64. It does not
  cover debug builds, system compilers or arbitrary native dependencies.

[Native CI for this revision](https://github.com/mkusaka/gonapi/actions/runs/52845432335)
passed on the same host and Node matrix listed above. See the
[candidate review](candidate.md) for the separate build comparisons,
workload results and remaining release checks.
