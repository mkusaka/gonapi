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

1. Record the revision, dependency checksums, compiler versions, runner
   targets, Node versions and build options. Start with an empty output directory.
2. Require successful Native CI for the revision. Check the actual runtime
   matrix, including installation of the single-platform archive. Only list a
   target as supported after running it on its target host.
3. Run the [verification suite](../verification/README.md), including the
   full lifecycle run. Review a continuous 24-hour soak before promoting a
   stable candidate. Record peak memory and final growth after warmup.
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
