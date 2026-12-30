# Package contents and notice inventory

The generator places [`THIRD-PARTY-NOTICES.txt`](../internal/pack/THIRD-PARTY-NOTICES.txt)
at the root of the single
package, the split loader and each native platform package. It includes the
gonapi MIT text, the Node.js MIT text for the bundled headers and the Go SDK
BSD text. The application's npm `license` field is intentionally unset.
Review the application's own license and additional dependencies separately.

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
| `dist` | `basic` | `package.json`, `index.js`, `index.mjs`, `index.d.ts`, `addon.node`, `THIRD-PARTY-NOTICES.txt` |
| `npm/main` | `basic` | `package.json`, `index.js`, `index.mjs`, `index.d.ts`, `THIRD-PARTY-NOTICES.txt` |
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
[split-package test](../tests/platform.cjs) also pack real archives and check
their exact file lists. Neither test evaluates the terms for an application.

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
  or private data. Exclude debug builds, generated source trees, local
  manifests and build caches from the standard npm layout.
- [ ] If the intended archive contents change, update the associated file
  assertions and repeat the [offline installation checks](release.md#platform-dry-run)
  against the final artifacts. Keep any separate staging work outside the
  generated directories so it does not invalidate their cleanup manifests.
- [ ] Attach the inventory and outstanding decisions to the candidate review.
  This inspection records file contents only. Publication remains a separate
  maintainer decision.
