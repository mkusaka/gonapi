# Package contents and notice inventory

The generator places [`THIRD-PARTY-NOTICES.txt`](../internal/pack/THIRD-PARTY-NOTICES.txt)
at the root of the single
package, the split loader and each native platform package. It includes the
gonapi MIT text, the Node.js MIT text for the bundled headers and the Go SDK
BSD text. The application's npm `license` field is unset by default. Set
`license`, `description`, `repository`, `homepage` and `author` in the
`[package]` section for your application. This metadata does not replace
review of the actual application license and additional dependencies. Set
`license_file = "LICENSE"` in the same section (or supply `-license-file`)
to copy the application's chosen license into every package as `LICENSE`.
The source filename is never placed in the package metadata. Choose a valid
SPDX expression or a suitable `SEE LICENSE IN LICENSE` declaration.

## Source files to inspect

| Source | What the reviewer will find |
| --- | --- |
| [Project license](../LICENSE) | MIT text with a 2026 mkusaka copyright line. |
| [Bundled header license](../internal/codegen/assets/LICENSE) | Separate MIT text with a 2021 Node.js copyright line. |
| [Code generator](../internal/codegen/generate.go) | Embeds the assets in the CLI. Emits the header license as `NODE-API-LICENSE` alongside the generated sources. |
| [Native build](../internal/build/build.go) | Compiles a temporary Go main package and C wrapper. Copies `addon.node` into the package. Source retention is a separate option. |
| [npm manifest generator](../internal/pack/pack.go) | Sets the file lists and loader conditions. The platform manifest selects the binary, OS, CPU and Linux libc where applicable. |
| [Go module](../go.mod) and [checksums](../go.sum) | Identify the CLI's TOML dependency. The [benchmark module](../benchmarks/baseline/go.mod) separately declares its comparison dependency. Neither list inventories the user's compiled application. |

The source output from `gen` or `build -emit-c` has these eight files under
`generated/` for a single target.

- `binding.go`, `binding.c` and `wire.h`
- `node_api.h`, `node_api_types.h`, `js_native_api.h` and `js_native_api_types.h`
- `NODE-API-LICENSE`

The code generator normalizes line endings. It does not copy the package-level
notice file into `generated/`. The generated main package imports the
application and can import [the view types](../napi/napi.go). The wrapper
resolves Node-API functions from the host at runtime.

## Expected archive contents

For `examples/basic` on Linux x64 with version `0.0.0`, compare the actual
archive contents with the lists below. The single and split outputs represent
alternative layouts for the same package name.

| Input directory | Package | Expected files |
| --- | --- | --- |
| `dist` | `basic` | `package.json`, `index.js`, `index.mjs`, `index.d.ts`, `stream.cjs`, `stream.mjs`, `stream.d.cts`, `stream.d.mts`, `addon.node`, `THIRD-PARTY-NOTICES.txt` |
| `npm/main` | `basic` | `package.json`, `index.js`, `index.mjs`, `index.d.ts`, `stream.cjs`, `stream.mjs`, `stream.d.cts`, `stream.d.mts`, `THIRD-PARTY-NOTICES.txt` |
| `npm/linux-x64-gnu` | `basic-linux-x64-gnu` | `package.json`, `addon.node`, `THIRD-PARTY-NOTICES.txt` |

To repeat the inspection after generating these outputs, run the following
commands from the project root. Substitute the target directory for each
platform in the candidate.

```sh
npm pack ./dist --dry-run --json --offline --ignore-scripts
npm pack ./npm/main --dry-run --json --offline --ignore-scripts
npm pack ./npm/linux-x64-gnu --dry-run --json --offline --ignore-scripts
```

The [single-package test](../tests/basic.test.cjs) and
[split-package test](../tests/platform.cjs) pack real archives and check
their exact file lists. Every package declares Node 22 or later in
`engines.node`. The single package and each native platform package declare
OS, CPU and, on Linux, glibc constraints. The split loader has no host
constraints because its native dependency is selected when installed.
A libc or platform mismatch has a separate diagnostic from an omitted
optional dependency.

The [archive helper](../tests/archives.cjs) records SHA-256 and npm integrity
for each exact archive, including the native binary digest. The platform
test serves those archives from a read-only registry fixture on loopback.
The application installs only the main package by name and exact version,
letting npm resolve the matching optional native dependency. The test verifies
the selected package, omitted-dependency diagnostic, absence of other native
targets, exception forwarding, and offline lockfile restoration. Both CJS
and ESM consume the installed package and its `./stream` subpath, and
strict TypeScript checks both declaration resolution modes. When a license file is supplied, the expected files also
include `LICENSE`. No package is published or fetched from a public registry by
this fixture.

The [release rehearsal workflow](../.github/workflows/release-rehearsal.yml)
builds and compares the basic fixture archives on Linux using managed Zig.
The advanced fixture uses managed Zig for Linux and Windows but builds on
macOS with the native system SDK for Darwin. It generates a full-target
loader and assembles exact native archives from the independently verified
lanes. The destination jobs install the actual transferred archives and
exercise advanced bindings. This adds cross-compiled and native SDK artifact
evidence alongside the existing native host builds. Passing the new workflow is required to claim
the new cross-compiled artifact coverage. Neither test evaluates the terms
for an application.

## Multi-host packaging when the macOS SDK is required

Managed Zig includes a partial Darwin system library set, not the complete
Apple SDK. Ordinary Go imports such as `fmt` and `os` can reach
`internal/syscall/unix`, whose Go 1.27 Darwin code requests `-lresolv`.
The managed Zig 0.14.1 release does not provide that library's SDK stub.
This is a toolchain limitation, not a gonapi binding limitation. A `netgo`
tag does not remove the unconditional standard-library linker directive.
No resolver substitution or SDK download is performed by gonapi.

Use a native macOS host with the system SDK and `-compiler system` for
SDK-dependent Darwin targets, or supply a suitable, properly licensed SDK
and cross-compiler. A target failure leaves existing output unchanged. Use
the same exact revision, package names, versions, license, build tags and
declaration surface on every host. The release rehearsal demonstrates the
following repeatable procedure with its fixture scripts.

1. On Linux, use `pack -compiler zig -target linux-x64-gnu,linux-arm64-gnu,win32-x64`
   to build those three target packages. Use `gen -all -compiler zig` with
   the same options to generate the full loader and platform metadata
   without final native linking. Generation still resolves Go export data
   and can require a full SDK if an application has native dependencies.
2. On macOS arm64, use `pack -compiler system -target darwin-arm64` with
   the same source and metadata.
3. Pack and check each lane with `node tests/archives.cjs PACK_DIR ARCHIVES_DIR`.
   Pack the full loader from the generation directory with
   `node tests/archives.cjs --loader GEN_DIR LOADER_ARCHIVES`.
4. Transfer the checked archive sets without rewriting them, then run
   `node tests/assemble.cjs LOADER_ARCHIVES OUT_DIR LINUX_ARCHIVES DARWIN_ARCHIVES`
   from the reviewed gonapi checkout. This repository's rehearsal helper is
   not part of the Go CLI. It rejects missing/duplicate targets, different
   target manifests, mismatched loader declarations and shared files,
   mismatched notice/license bytes, or changed tarball digests. It copies
   the original native tarballs and the full loader tarball unchanged.
5. Install the completed versioned archive set through the destination
   checks rather than publishing a partial native dependency graph.

The same process can be adapted for other licensed SDKs and native dependencies.
Do not advertise a target until its actual transferred archive runs on that
target. The basic example's all-Zig cross build does not demonstrate that
every Go application's complete Darwin dependency graph can be linked.

## Candidate reviewer checklist

- [ ] Record the candidate revision, package names, versions, target IDs and
  the actual archives under review. Track CLI binaries, generated sources,
  single packages and split packages separately.
- [ ] Collect the application's own license and notice files alongside the
  packaged notice file. Verify all three notice texts against their sources,
  including the SDK license from the Go toolchain used for the build.
  Record the origin and version of bundled
  headers, the Go runtime, Go dependencies, native libraries and any
  application data embedded in the binary. Check target-specific inputs.
- [ ] Compare the reviewer's approved file list and package metadata with
  each final archive. Record the disposition of any missing or extra file.
  The generator does not infer an application's license from the repository.
- [ ] Inspect release binaries and declarations for unintended local paths
  or private data. The release build checks known source, home, Go cache,
  Zig cache and explicit temporary/toolchain paths; it cannot recognize
  every hostname, external replacement directory or arbitrary value
  deliberately embedded by an application. Review those inputs separately.
  Exclude debug builds, generated source trees, local manifests and build
  caches from the standard npm layout.
- [ ] If the intended archive contents change, update the associated file
  assertions and repeat the [offline installation checks](release.md#platform-dry-run)
  against the final artifacts. Keep any separate staging work outside the
  generated directories so it does not invalidate their cleanup manifests.
- [ ] Attach the inventory and outstanding decisions to the candidate review.
  This inspection records file contents only. Publication remains a separate
  maintainer decision.
