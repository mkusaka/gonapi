# Delivery and evidence

The target is a native Node-API package that accepts ordinary Go code,
minimizes cross-language transfers, and ships without a compiler on the
consumer machine. The Go command and a native toolchain remain build-time
requirements. A managed compiler handles the common cross-build path.

| Phase | Implementation | Acceptance and evidence |
| --- | --- | --- |
| P0 · Native prototypes | Compared specialized C and minimal cgo plus purego | [Trade-offs](design.md) recorded. Native backend selected. |
| P1 · Project foundation | Module, CI, source fixtures and verification | Local Go tests, race tests and vet. Workflows pinned with pinact and checked by actionlint. |
| P2 · Compiler | Go package loading, typed intermediate representation, C and Go generation, TypeScript declarations | Basic CJS and ESM calls verified on Linux x64. Go and TypeScript negative tests check the binding surface. |
| P3 · Conversion | Checked numeric ranges, strings, bytes, typed views, records, arrays, maps, optional fields and concrete generic aliases | [Benchmark](../benchmarks/README.md) and generated-input tests. Record paths consistently improved in the sample. String and byte rankings vary by run. |
| P4 · Tooling | Scaffolding, configuration, diagnostics, source generation, build, watch, tests, toolchain manager and packaging | Six local CLI and example scenarios passed, including a fresh project with spaces in the name and protection for edited output. |
| P5 · Lifecycle | Per-environment dispatch, bounded queues, class handles, cancellation and cleanup | Basic and advanced suites passed eight and eleven tests respectively on Node 24 Linux x64. Capacity test covers rejection at 4,096 outstanding calls and recovery. |
| P6 · Distribution | Single package and per-platform npm packages with typed ESM and CJS consumers | All four target hosts passed offline installation and runtime verification. P6 complete on revision `e6e5821`. |
| P7 · Hardening | Expanded typed API, Go asset reuse, class/callback/stream lifetime, queue controls, build cache, property/fuzz/mutation/Gobra checks and measured three-way optimization | Full count profile and all 11 Native CI jobs pass at the final candidate. Continuous 24-hour qualification remains open. See [verification](../verification/README.md). |
| P8 · Release preparation | Compatibility policy, independent CLI and native archive builds, multi-host SDK packaging, actual destination consumer matrix and upgrade guidance | All 13 release rehearsal jobs pass at the final candidate, including independent archives and every destination consumer. [Release review](release.md) still requires continuous soak. Publication itself has been explicitly deferred; no public release is implied by a commit. |

The [current candidate review](candidate.md) tracks the newer matrix, build digests, benchmark comparisons and remaining qualification work.
The [production-readiness plan](hardening.md) tracks the expanded P7/P8 work.

## Distribution checks

Each target requires an actual package installation and invocation. Binary
format inspection alone never qualifies a host. The CI job exercises the
loader, offline tarball installation, strict declarations, Worker teardown
and native results. See [Native CI](https://github.com/mkusaka/gonapi/actions/runs/52816715194) for the jobs on revision `e6e5821`.

| Target | Runtime evidence |
| --- | --- |
| Linux x64, glibc | Node 22, 24 and 26 passed in CI. Node 24.24.0 also passed locally. The single package, split package and separate source copy produced identical native binaries using the same local toolchain and Go cache. |
| Linux arm64, glibc | Node 24 passed in CI. |
| macOS arm64 | Node 24 passed in CI. |
| Windows x64 | Node 24 passed in CI. |

Historical managed Zig builds of the basic fixture produced all four Node-API modules. Header, target
architecture, package name, platform metadata and entry point name checks
passed. The Linux x64 Zig module also executed in Node.js locally. These
checks complement host CI. They do not qualify Windows or macOS by themselves.
The expanded advanced fixture requires the Apple system SDK for its Darwin
link. Its [multi-host distribution](packaging.md#multi-host-packaging-when-the-macos-sdk-is-required)
must independently qualify archives produced on Linux/Windows and macOS
build lanes at their actual destination hosts.

The same Linux x64 add-on passed offline installation as both an unscoped
package and a scoped prerelease. Removing the optional dependency or the
native file produced the expected diagnostic. A clean install using npm's
lockfile restored the native package. The loader preserved an exception
raised by a package that was present but failed to initialize.

## Review log

- A Windows cross build exposed a collision with Winsock's shutdown symbol.
  Prefix the generated cleanup hook and inspect PE machine type in CI.
  A previous Windows runner also exposed an unexpanded API declaration
  marker. Normalize embedded CRLF templates and check all assets against LF.
- A Linux arm64 cross build included Zig debug paths even with Go trimming.
  Remove ELF debug sections and reject release outputs with known local
  locations. Do not publish debug builds.
- Build and pack initially disagreed when the temporary import path was
  random. Reserve a stable directory per target. Verify a deterministic
  digest on Linux. Same-checkout comparison is weaker than two clean builds.
- The original Buffer comparison measured different ownership policies.
  Split it into owned and borrowed cases and preflight output independence.
- A worker startup timeout occurred during concurrent cold builds. A shorter
  100-worker profile passed after increasing readiness timeout from five to
  thirty seconds. Preserve timeout and memory failures as test failures.
- Gobra checks identifier classification, byte-count bounds and aligned
  arena advancement. It does not verify the whole runtime, C allocation,
  garbage collection or JavaScript concurrency. The [proof job](https://github.com/mkusaka/gonapi/actions/runs/52816715194/job/163491884003) passed. All 14 targeted mutations
  were detected. This is a count of selected mutants, not a coverage claim.

## Lifecycle results

A full local run on the Linux x64 release-mode fixture finished in 338.284
seconds with exit status zero. Ten rounds exercised 10 million synchronous
calls, one million Promise results, and 1,000 Worker terminations with queued
jobs. Peak sampled RSS was 39.32 MiB above warmup. Final growth was 31.69
MiB against the 256 MiB budget. The counts and memory checker accepted the
transcript. A portion was copied from the console, so it is not an original
release log. The separate 24-hour check rejected this short run as expected.
The result does not rule out slow leaks.

## Outstanding work for stable distribution

1. Re-run all native jobs for any source change after the verified revision.
   Preserve lockfile repair and missing-platform tests.
2. Repeat the full stress profile in a continuous 24-hour run, inspect
   memory trends and repeat benchmarks on a quiet host.
3. Review the exported API, packaging and licensing. Compare artifacts from
   two independent clean builds before tagging any release.
4. Track secondary work separately. Candidates include more flexible queue
   limits, expanded native-library discovery and broader architecture support.

## Measurement environment

Local validation used Go 1.27.5, Node 24.24.0, TypeScript 6.0.3 and Node
declarations 24.19.5 on Linux x64. The managed cross compiler was Zig
0.14.1. The references above distinguish local results from GitHub Actions.
A queued or cancelled job provides no positive platform evidence.

The [hosted lifecycle run](https://github.com/mkusaka/gonapi/actions/runs/52816715143)
also passed the count profile on revision `e6e5821` in 21.384 seconds, with peak
sampled RSS growth of 43.48 MiB. The original Windows DLL [metadata difference](design.md#repeated-cross-build-measurements) was resolved in subsequent managed Zig release builds. A continuous
24-hour qualification has yet to be performed.

## Continuous qualification attempt

The first extended Linux x64 run stopped after 505 complete rounds
(8,296.839 seconds). It had completed 505 million synchronous calls,
50.5 million promises and 50,500 worker terminations. Peak sampled RSS
growth reached 85.80 MiB, below the 256 MiB guard. The next round failed
because a worker had already exited when the parent tried to terminate it.
The failure occurred before the 24-hour gate. It is not a passing soak.

The old fixture used 500 ms native waits. Under scheduling delays the work
could finish before the parent acted. The fixture now uses waits longer
than the whole round watchdog, checks early settlement through shared memory
and preserves startup errors. The observed exit alone cannot identify its
cause. The [pending Promise comparison](../verification/README.md#worker-termination-with-unresolved-promises)
led to explicit resolver ownership and cleanup. In the matched termination
experiment total RSS growth fell from 12.88 MiB to 0.88 MiB.

See [compatibility review](compatibility.md) and [packaging review](packaging.md)
for the preview's public surface and archive inventory.

## Requalification after the ownership change

Both workflows passed on [the revised implementation](https://github.com/mkusaka/gonapi/commit/e6e582191b3d820997a383cfe6b3264d794ecf9f466df676bfd0f7758a77a878).
The matrix checked the updated archive allowlists and the new Promise path.
The hosted lifecycle run validated the complete ten-round transcript against
the count and memory limits. Its final RSS increase was 43.24 MiB.

A second continuous run used the revised fixture and native binary. The host
went offline before completion. No successful process exit or complete
24-hour transcript was available. This is an interrupted run, not evidence
of either a runtime failure or 24-hour stability. Do not concatenate runs.
Qualification requires a host that can retain the same process for a full
day and preserve its output. Stable publication remains pending.
