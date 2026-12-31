# Release and maintenance checklist

## Compatibility surface

Review the Go API, directives, CLI options and configuration, JS exports,
error behavior, ownership, cancellation, TypeScript declarations and npm
package layout against the previous candidate. Document changes to minimum
Go, Node, platform and toolchain versions. Internal packages, generated C
identifiers and cache formats are implementation details.

Use semantic versions. Before 1.0, call out incompatible changes in release
notes and include migration examples. For stable versions reserve major
increments for incompatible changes, minor increments for compatible
features and patch increments for compatible fixes. Deprecate a public name
with a documented replacement before removing it. Keep all platform
packages and the loader on the same version.

## Candidate review

See the [native preview evidence](candidate.md) for the current rehearsal.

Use the [Linux qualification supervisor](../verification/qualification.md) for the continuous run. Record a failure or interruption even when the earlier samples met all count and RSS checks.

1. Record the revision, dependency checksums, compiler versions, runner
   targets, Node versions and build options. Start with an empty output directory.
2. Require successful Native CI for the revision. Check the actual runtime
   matrix, including installation of the single-platform archive. Only list a
   target as supported after running it on its target host.
3. Run the [verification suite](../verification/README.md), including the
   full lifecycle run. Review a continuous 24-hour soak before promoting a
   stable candidate. Run `node verification/candidate.cjs lifecycle.jsonl`
   on the original log. Record the summary and separately verify exit status,
   revision, timestamps and uninterrupted single-process execution.
4. Compare repeated benchmarks on a fixed machine. Investigate regressions
   and check that ownership and validation semantics match.
5. Rebuild twice from clean worktrees with the same toolchains and options.
   Compare SHA-256 digests of distributable files and investigate differences
   before making reproducibility claims.
6. Run the platform dry run below. Inspect each package manifest, archive
   file list, binary metadata and license. Check CJS, ESM and declaration
   resolution in an offline consumer. Keep generated artifacts out of Git.
7. Record evidence and unresolved limitations in the release notes. Obtain
   maintainer approval before tagging or publishing. These workflows publish
   nothing.

### Platform dry run

Run on Linux x64 with Node 24 from a clean checkout. Use the TypeScript
versions pinned in Native CI.

```sh
npm install --no-save --no-audit --no-fund --ignore-scripts --package-lock=false typescript@6.0.3 @types/node@24.19.5
go run ./cmd/gonapi pack -source ./examples/basic -out ./npm
node tests/platform.cjs
```

## Maintenance

Review scheduled CI and dependency updates weekly. Recheck action and solver
digests, supported Node lines and native targets for each release. Preserve
regression cases from failed fuzz or stress runs with synthetic, sanitized
inputs. For a broken release pause distribution, communicate affected
versions and advise users to reinstall the last verified version. Publish
a corrected version only after repeating candidate review. Never overwrite
versioned artifacts. Follow [the security policy](../SECURITY.md) for private
reports.

### Reproducibility checks

The Go linker records the generated package's import path in build metadata.
A randomly named package directory made this path vary even with
`-trimpath`. An experiment with a virtual overlay failed because cgo
needed a real working directory. The builder now exclusively creates
`.gonapi-build-<target>` under the source directory. Builds for distinct
targets use separate directories. For a second build of the same target,
wait for the first one to finish. If a previous build was interrupted,
inspect any leftover directory and preserve user files before retrying.

After both host builds, run `node verification/artifacts.cjs`. It checks
the files for the current checkout, home and runner temporary paths, then
prints SHA-256 digests of the single and split native binaries. CI requires
those digests to match on Linux. The check detects build-mode drift on a
single host. Stronger reproducibility claims require independent clean
builds and an explicit compiler and platform matrix.
