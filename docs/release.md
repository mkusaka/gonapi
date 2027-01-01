# Release and maintenance checklist

## Compatibility surface

Review the [compatibility and migration matrix](compatibility.md) and the
Go API, directives, CLI options and configuration, JS exports,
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
7. Require a passing [release rehearsal workflow](../.github/workflows/release-rehearsal.yml).
   It compares versioned archives across independent builds and runs the
   transferred artifacts on each target. Review the manifest and SHA-256
   digests from the actual archives. Re-run for changes to the final version,
   source, compiler or included files.
8. Record evidence and unresolved limitations in the release notes. Obtain
   maintainer approval before tagging or publishing. These workflows produce
   expiring CI artifacts only.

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

## Release rehearsal artifacts

The rehearsal uses a prerelease label. Its managed Zig build job repeats
the basic fixture cross-build and the Linux/Windows advanced fixture builds
in a second worktree. Both builds use explicitly fresh, separate Go and
Zig build caches; the release workflow does not restore the default Go
build cache. The advanced Darwin build uses the system SDK on a macOS runner,
repeating the build from another worktree with an independent Go cache. Managed Zig lacks some Darwin
SDK libraries required by ordinary Go imports; the
[multi-host packaging procedure](packaging.md#multi-host-packaging-when-the-macos-sdk-is-required)
describes why the advanced fixture uses this lane.
The assembly job combines previously verified native tarballs with the
full loader archive generated on Linux. It checks that package metadata,
shared files and declarations agree across lanes and does not re-pack the
native archives. Each build compares archive inventories including SHA-256,
npm integrity, package metadata and native binary digests. The CLI job builds unsigned version-stamped
executables for four targets from separate source copies and Go caches,
packages the same license and component notices with each binary, and
compares complete deterministic tar.gz archives.

The destination jobs verify the archive digests before installation. They
install the basic and advanced archives through a local registry fixture
with the normal optional-dependency graph and exercise CJS, ESM, TypeScript,
lockfile recovery and advanced native calls. The version command and help
of the transferred CLI archive also run on the destination, and the revision
of both artifact sets must agree with the workflow checkout. Both the native
host and transferred-artifact matrices test Node 22 and 24 on the four
hosts, plus Node 26 on Linux x64. A green host matrix alone does not
establish that the centrally cross-built
archive runs on its advertised platform.

From a clean reviewed checkout the local CLI rehearsal can be run with:

```sh
python3 verification/release_cli.py --version v0.1.0-preview.0 --out .gonapi-cli-archives
node tests/release-cli.cjs .gonapi-cli-archives
```

The workflow retains its artifacts for 14 days. Preserve the final
candidate's verified archive inventory and hashes in longer-lived approved
storage. Production signing and publication are distinct decisions.

## Build interruptions and recovery

By default multi-target packaging uses one or two bounded target workers,
depending on available CPU capacity. Set `-jobs 1` for serial execution
or choose an explicit positive limit. For multi-target packaging, the default `auto` compiler selects managed Zig
consistently across the requested targets. A single-target build normally
prefers the host compiler. The compiler environment is prepared before target
work starts, and a target failure cancels the remaining work.
Each target builds in a separate generated source directory. The entire
output is staged before any previous output is replaced.

A sibling directory named after the output with suffix `.gonapi-lock`
reserves that output for builds and cleanup. It must not be removed while a
command is running. If an interrupted replacement leaves a reservation,
first establish that the owning process has stopped. Preserve the contents
of the reservation. If the output is missing and the reservation contains
`previous`, inspect its manifest and move that previous directory back to
the output location. If the output already exists, inspect both copies
before choosing which to retain. Remove the empty reservation only when
the recovery is complete. Generated stage directories and reserved source
directories left by an interrupted process should be inspected separately.
The CLI never automatically destroys recovery data.

## Opt-in local native reuse

Unchanged development builds can set `-cache` (or `[build] cache = true`)
to reuse the native binary in the previous unmodified output directory.
The default is off. `-cache=false` opts out on any invocation. This option
does not skip Go package loading or declaration generation, and it does
not use a shared remote cache. Automatic compiler selection chooses managed
Zig for this mode. Reuse is declined for debug builds, external compiler
overrides, custom C/linker flags or nonstandard native dependencies.

The receipt key covers Go dependency BuildIDs, module and workspace inputs,
selected compiler settings, the target, the generator binary and generated
wrapper files. The binary hash and output ownership manifest must also match.
The builder rechecks the key after a native link before saving a receipt.
This relies on an immutable installed Go SDK and managed Zig distribution,
and on normal local builds where inputs are not changed during linking.
If this assumption is not appropriate, leave cache reuse disabled. An
unsupported or changed input causes a normal build rather than claiming a
cache hit. Progress reports `cache-hit` or `cache-disabled` where applicable.

The cache receipt is local metadata, excludes plaintext source paths and
settings, and is not included in the npm archive. Use uncached independent
clean builds for release reproducibility and qualification evidence.

## Durable qualification

The original 24-hour gate remains separate from these archive checks.
Use a maintainer-approved dedicated Linux host that can run for at least 25
hours. A terminal disconnection must not terminate the supervisor. Use an
independently monitored service or job with automatic restart disabled and
durable storage for the four output files described in
[the qualification procedure](../verification/qualification.md). Review the
recorded revision, binary digest, original JSONL, wall and monotonic times
and successful supervisor exit together. A restarted process begins a new
qualification attempt.

The public GitHub workflows run on hosted runners and keep only the shorter
count profile's raw JSONL, exit status and checker summary. They do not use
public-repository pull requests to schedule a private persistent runner.
Do not treat joined logs, a canceled hosted run or a progress sample as
24-hour release evidence.
