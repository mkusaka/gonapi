# Native release-candidate review

## Current engineering candidate

**Continuous qualification is still open.** The [class-transfer fix](https://github.com/mkusaka/gonapi/commit/825d94444b3680fc002dc37257a76dc842f07148c97e69f396d0cde7174be9a4)
uses a private, scoped object identity instead of a Node-API External.
[The original comparison](../benchmarks/results/2027-01-02-rss/allocator.md#separating-construction-transfer-and-pending-work)
found glibc used-memory slopes of 466.95 vs 8.57 bytes per Worker for
nine synchronous alias returns. [Remeasuring the integrated fix](../benchmarks/results/2027-01-02-rss/allocator.md#remeasurement-after-integrating-object-identity)
found 16.87 bytes per Worker for that case, down from 466.95 before
integration. This is not a fix for all Worker RSS growth.
In a [bare Worker comparison](../benchmarks/results/2027-01-02-rss/reservations.md),
one Node 24.24.0 reservation gained 448.046 resident bytes per Worker
without loading gonapi. This is a separate risk to the continuous run,
not a budget adjustment or a prediction of the final result.

| Gate at `825d9444` | Result |
| --- | --- |
| [Native CI](https://github.com/mkusaka/gonapi/actions/runs/53220159596) | 11/11 jobs passed, including alias and disposal regressions |
| [Archive rehearsal](https://github.com/mkusaka/gonapi/actions/runs/53220159637) | 13/13 jobs passed, including transferred package consumers |
| [Lifecycle counts](https://github.com/mkusaka/gonapi/actions/runs/53220159633) | Passed; a short, separate build, not a duration attempt |
| [Independent standalone builds](https://github.com/mkusaka/gonapi/actions/runs/53220159602) | All 11 files identical, each build passed all 16 consumer tests |
| [Continuous qualification](../verification/qualification.md) | Open. Requires one 86,400-second run; 256 MiB maximum sampled RSS growth |
| Publication | Deferred |

The counts-only transcript from Node 24.22.3 covers 10 million synchronous
results, one million Promise results and 1,000 Worker terminations in
14.157 s. Peak sampled growth was 50.758 MiB. Replaying the original log
with the duration checker correctly rejected it as too short.

The [standalone candidate pins](../verification/candidates/825d9444-linux-x64.json)
identify **Node 24.24.0**, not the short test's runtime. On Linux x64,
Go 1.27.5 and managed Zig 0.14.1 produced a 1,854,592-byte `addon.node`
with SHA-256 `cecc89a93b2eef5fbd9669441a650f0723e342656021350c64fca1f1ee681062`.
The same native bytes appeared in both standalone builds and in the
rehearsal's Linux x64 basic package (tarball SHA-256
`26bf8c6ddb4930677f25f7adfa141a69ffcfa22f0d7fb289fe6b5fbc1d6efa86`,
artifact 18434621312). The standalone and split **packages** have
different layouts. Matching one binary is not a package identity check.

The [transfer check](../verification/qualification.md#verify-the-received-standalone-archive)
matched all 14 ZIP members, the independent rebuild receipts and the trusted
revision's qualification inputs. The manifest is
`5d100d46bd974de1a2f6d87f4895663d17990b4d897432ef85444d4517bb1a3f`.
Use the unmodified supervisor and stress workload. Do **not** credit any
time, observations or pass result from an older build or a different host.
No tag or npm publication is implied.

### Public interface and runtime compatibility

The [source comparison](https://github.com/mkusaka/gonapi/compare/5ae6b05b59f07526e68758369c176a452a1399f1b704044e03a78a9e0e90a02c...825d94444b3680fc002dc37257a76dc842f07148c97e69f396d0cde7174be9a4)
has one production-runtime change, in `internal/codegen/assets/classes.inc`.
The Go helper API, compiler/type mapping, generated declaration emitter,
CLI/configuration, and loader/packaging code are unchanged. There is no
new public migration for this fix; rebuild the addon using the matching
CLI and module revision as before.

The private transfer checks strict object identity, the active class and
the unconsumed frame handle. It restores the previous transfer after
construction, and retains frame ownership until wrapping succeeds. A
nil result remains `null`. A non-nil class result creates an independent
JS wrapper sharing the instance and lock. Disposing a wrapper is
idempotent and does not close the remaining aliases or already retained
in-flight native work.

The [Linux x64 Node 24 job](https://github.com/mkusaka/gonapi/actions/runs/53220159596/job/164808603945)
passed the basic alias/disposal and constructor-input regression, advanced
factory and class lifetime tests, scoped callback and stream tests, strict
TypeScript checks, and the registry/lockfile/CJS/ESM consumer checks.
The [actual transferred archive matrix](https://github.com/mkusaka/gonapi/actions/runs/53220159637)
also checks class aliases through both CJS and ESM package entry points.
The [later Native CI](https://github.com/mkusaka/gonapi/actions/runs/53228330670)
and [archive rehearsal](https://github.com/mkusaka/gonapi/actions/runs/53228330647)
passed after diagnostic and evidence-tool updates without changing the
production source. The native matrix covers Node 22 and 24 on Linux x64
and arm64 (glibc), macOS arm64 and Windows x64, plus Node 26 on Linux x64.

The [end-to-end examples](../tests/examples.test.cjs) build and run six
ordinary Go use cases (unmodified standard-library functions, concrete
generics, CSV, gzip, digests compared with Node crypto, and an io.Reader
adapter), plus a fresh CLI project. The [matched Rust fixture](../benchmarks/napi-rs/README.md)
uses the actual pinned napi-rs dependency; it implements equivalent
benchmark operations, rather than porting the upstream napi-rs example
or test corpus. No third-party application port is qualified by this
matrix.

This remains the 64-bit Node-API 8 preview described in the
[compatibility](compatibility.md), [compiler](compiler.md) and
[runtime](runtime.md) contracts. Arbitrary interfaces and generic function
exports still need concrete adapters; callbacks are scoped and synchronous;
borrowed views must not outlive their invocation; cancellation is
cooperative; the macOS SDK limitation still applies. The Gobra proof job
and lifecycle count tests are scoped evidence, not whole-runtime memory
safety or 24-hour qualification.

### Test and proof scope

The [candidate quality job](https://github.com/mkusaka/gonapi/actions/runs/53220159596/job/164808603821)
passed vet/race, deterministic property tests and C arena ASan/UBSan checks.
It killed all 17 selected Go mutations and six C mutations, and completed
873,191 fuzz executions across seven targets without a failure. These
curated mutations and bounded fuzz runs are not coverage percentages or
exhaustive input guarantees. The [verification procedure](../verification/README.md)
records the property-test and mutation/oracle scopes.

The [dedicated statement-coverage run](https://github.com/mkusaka/gonapi/actions/runs/53274832465/job/164983727768)
on Go 1.27.5, Linux amd64, and the exact corrected source used
`go test -count=1 -covermode=set -coverpkg=./... -coverprofile=... ./...`.
The root Go module covered 1,921/2,840 unique statements (67.64%;
`go tool cover -func` reported 67.6%). Excluding examples,
the `cmd`, `internal` and `napi` packages covered 1,878/2,650 (70.87%).
Compiler coverage was 546/624 (87.50%), code generation 426/536 (79.48%),
CLI 401/719 (55.77%), build 290/485 (59.79%), and toolchain 48/108 (44.44%).
These are Linux Go unit-test results, not aggregate native/JavaScript
coverage: generated wrappers and Go text templates, C, JS, Node-only
end-to-end paths and nested benchmark modules are excluded. The
[time-limited coverage artifact](https://github.com/mkusaka/gonapi/actions/runs/53274832465/artifacts/18456233011)
contains the raw profile, function summaries and package counts.

The [Gobra job](https://github.com/mkusaka/gonapi/actions/runs/53220159596/job/164808603567)
reported zero errors with overflow checking and all 15 postconditions of
five production helpers: `IsIdentStart`, `IsIdentContinue`, `checkedSize`,
`nextOffset` and `ringIndex`. The [proof script](../verification/prove.sh)
stages the actual sources. Whole-project proof coverage is not quantified;
generated C/Go interop, V8 lifetimes and concurrent cleanup are not proved.

### Distribution and notice readback

At `825d9444`, [release rehearsal 53220159637](https://github.com/mkusaka/gonapi/actions/runs/53220159637)
passed all 13 jobs, including independent builds and nine transferred
CLI/addon consumer jobs. Independent read-only inspection of the delivered
ZIPs matched their GitHub artifact SHA-256 digests:

- Addons 18434621312: `eeeaf0eb15fc22acc1bfdac45b25e48f1c65eecb6f42d60be34ebc4c7ce76432`
- CLI 18433771769: `b78a06394367f950c8f8d78e0f1e88cfcfd20633a443229bc8018d41208204e6`

All ten npm tarballs (basic/advanced loaders and four native targets each)
and four CLI archives passed file-inventory, manifest and hash checks. npm
SHA-1/SHA-512 integrity, exact optional dependency versions,
`engines.node >=22`, target OS/CPU/libc metadata and binary architectures
agreed. All packaged licenses/notices matched the reviewed source bytes.
The complete MIT and BSD texts matched the project, bundled headers,
installed Go 1.27.5 SDK and, for CLI notices, the go-toml/v2 v2.4.3
module-cache license (whitespace-normalized comparison). Static Go build
metadata confirmed Go 1.27.5 throughout, no additional imported Go modules
in the eight fixture addons, and only go-toml/v2 v2.4.3 in the four CLI
executables. The standalone candidate also has the exact notices; omitting
an application license is the intentional default.

The scope is Linux x64/arm64 glibc, macOS arm64, and Windows x64, not arbitrary
targets or applications. Exact upstream provenance for every copied Node-API
header remains unconfirmed. The four bindings headers are byte-identical
to those first bundled in
[`1cce19a`](https://github.com/mkusaka/gonapi/commit/1cce19a0ff32adc81f52e4fa76db22449da6962715db9b421de3e8d81da847a7).
Compared with
[Node 24.24.0](https://github.com/nodejs/node/tree/v24.24.0/src), the bundled
`node_api.h` and `node_api_types.h` match byte for byte. The other two
headers retain the stable declarations; a line-by-line comparison finds
only removal of experimental declarations or preprocessor branches (and
one blank line added in `js_native_api_types.h`). That comparison does not
establish the original copied revision. Application-specific native-library
and license inventory and embedded-data review remain the publisher's
responsibility. These checks do not establish legal clearance.

[Recovery](recipes.md#recover-a-missing-platform-package) and
[maintenance](release.md#maintenance) document restoring matching,
previously verified versions and lockfiles, installing optional
dependencies, restarting Node and rebuilding changed addons. Offline
lockfile restoration passed in the consumer matrix; production rollback,
signing and publication were not exercised. Preserve verified archives
beyond their CI expiry. No prior stable version is implied.

### Repeated final-source performance comparison

[Run 53274517400](https://github.com/mkusaka/gonapi/actions/runs/53274517400)
repeated the matched three-way fixtures on the corrected source. Its
[raw evidence](https://github.com/mkusaka/gonapi/actions/runs/53274517400/artifacts/18456299291)
ZIP SHA-256 is
`49888a177037770435360e5e456a3bb5355b3edbbae7f6ef5fafc3bbf8e27f93`.
All nine archive members and thirteen fixture hashes matched, and the timed-batch
medians were independently recomputed. The isolated Linux x64 hosted job
used one AMD EPYC 7763 runner (four logical CPUs), Node 24.24.0,
Go 1.27.5, Rust 1.101.0, gcc 13.3, glibc 2.39, GOMAXPROCS=2 and the locked
napi-go 0.1.0 and napi-rs 3.18.0 releases. Build steps finished before
timing. Idle intervals before/after measured 99.40%/99.55%; observed steal
time was zero. Shared infrastructure and GC still introduce variability.

Nine independent repetitions per synchronous mode measured 17 cases, nine timed batches
per implementation and 40,043,484 calls across the two modes. Gonapi
had lower medians than napi-go for 14/17 interleaved and 12/17 isolated
cases; versus napi-rs, 7/17 and 10/17 respectively.

| Metric | gonapi | napi-go | napi-rs |
| --- | ---: | ---: | ---: |
| Async, 1 in flight (ns/call) | 27,697 | 25,870 | 32,656 |
| Async, 64 in flight (ns/call) | 3,116 | 2,574 | 5,400 |
| Ready after load and first call (ms) | 2.797 | 2.442 | 0.993 |

The fixtures compare observable results and ownership before measuring.
The diagnostic binary uses the system C compiler, not the pinned managed
Zig release binary. These are measured performance observations for the
candidate source, not a universal ranking or qualification of the archived
binary. Microbenchmarks, allocation sampling, A/B optimizations and
memory/lifecycle diagnostics are documented; the separate CPU sampling follow-up below does not yet establish a profile-guided
production optimization.

See the [preserved data, detailed tables and independent reader](../benchmarks/results/2027-01-02-performance/README.md).

### Hosted duration preflight (failed, no duration credit)

The [dedicated preflight run 53272302290](https://github.com/mkusaka/gonapi/actions/runs/53272302290)
used the exact standalone candidate and Node 24.24.0, Linux x64, glibc
2.39, GOMAXPROCS=2, the original full workload, and an unchanged 256 MiB
RSS-growth bound. It planned 20,400 seconds, not a qualification attempt.
The [original diagnostic artifact](https://github.com/mkusaka/gonapi/actions/runs/53272302290/artifacts/18457849563)
ZIP SHA-256 is
`1e7364bbef004017bbd7c801dd1c6dd04465adc79a513ff2e633b18cf9526501`.
All six members passed CRC validation, all candidate identity pins matched
the transferred archive and the original inputs matched again at exit.

The attempt started at 2027-01-02 08:38:51.897 UTC and ended at
10:00:25.842 UTC. The original JSONL SHA-256 is
`a682a09438c9013dc42ac927bf47d9e285373f61b28b1636ba7d6e4f9cde89bb`.
It contains one warmup and 2,723 strictly consecutive, complete round
records, with all elapsed times, work counts and RSS deltas checked.

| Last completed round | Value |
| --- | ---: |
| Elapsed seconds | 4,893.846 |
| Synchronous results | 2,723,000,000 |
| Promise results | 272,300,000 |
| Worker terminations | 272,300 |
| Peak sampled RSS growth | 256.015625 MiB |
| Child exit after supervisor stop | -9 |

The first sample above the budget was the final one (round 2723;
round 2722 was 255.1328125 MiB). The supervisor recorded the explicit
RSS-budget failure and stopped the child, rather than reporting a timeout
or assuming an external OOM kill. The transcript has no normal final result.
Its verdict is `diagnostic-failed`, qualification `not-run`; no portion
may be added to a later attempt.

The RSS trend includes two large heap-total increases (round 490 to 491,
+32 MiB reported heap capacity and +25.73 MiB RSS; round 2138 to 2139,
+64 MiB and +25.79 MiB respectively). In three near-constant heap-total
segments (rounds 101–400, 601–2050 and 2201–2723), RSS slopes were
460.40, 445.57 and 450.43 bytes per Worker, close to the separate
[bare-Node reservation observation](../benchmarks/results/2027-01-02-rss/reservations.md).
At the end, main-isolate heap total had grown 126.5 MiB but heap used
only about 0.51 MiB; the reported external allocation grew 0.063 MiB.
Heap total is not a measure of the resident bytes of those mappings.
These are separate diagnostic observations, not a proof of Node/V8
attribution, not a comparison across identical hosts and not evidence
that the class-transfer fix increased retention. The 24-hour gate remains
open at the original limit.

### Same-runner Node-version contrast (incomplete control)

[Run 53283179957](https://github.com/mkusaka/gonapi/actions/runs/53283179957)
ran the exact same pinned native binary, package, source and full stress
workload in two sequential, independent processes on one Linux x64 runner
(glibc 2.39, GOMAXPROCS=2). Each arm kept the 256 MiB RSS guard, a maximum
of 7,200 seconds and a target of 2,723 complete rounds. The
[artifact](https://github.com/mkusaka/gonapi/actions/runs/53283179957/artifacts/18462132834)
ZIP SHA-256 `1fb21437f6be5042530adabda7491a21d1f5a747997cd809e479748be61d3020`
was independently checked, as were the original JSONL, process-memory
receipts, same-boot and non-overlap checks, and both arms' start/end pins.

| Runtime | Complete rounds / Workers | Elapsed seconds | Peak RSS growth | Result |
| --- | ---: | ---: | ---: | --- |
| Node 24.24.0 | 444 / 44,400 | 567.083 | 114.602 MiB | Next round timed out in async phase |
| Node 26.15.1 | 2,723 / 272,300 | 1,944.620 | 85.242 MiB | Controlled stop at target |

The Node 24 transcript is complete through round 444. Its 21-byte stderr
digest matches the original `round timeout: async\n` watchdog label.
The 120-second watchdog covers the entire next round, not exclusively
the async stage. Its stop is an unexpected/interrupted diagnostic result,
not an RSS failure. The comparison job correctly failed rather than
accept an incomplete control. Node 26 recorded zero stderr and a
deliberate target stop, with 83.25 MiB final growth. It did not run for
24 hours and is not the qualification runtime.

The original common prefix at 44,400 Workers shows final RSS growth of
113.777 MiB (24) vs 81.918 MiB (26), peak 114.602 vs 83.707 MiB.
In rounds 101–332 (excluding the large heap-capacity step), the RSS
slopes were 454.51 and 78.31 bytes/Worker respectively. On Node 26 alone
the later 501–1000, 1001–1500, 1501–2000 and 2201–2723 intervals measured
9.64, 1.00, 2.46 and 2.13 bytes/Worker. These observations support a
large Node-version-specific component of the retention; the fixed
execution order, incomplete control and unobserved in-process memory
owners limit causal attribution. The async stall is a separate unresolved
failure. This diagnostic neither changes nor closes the Node 24.24.0
24-hour gate.

### Upstream example port (independent consumer check)

The [readFileAsync experiment](https://github.com/mkusaka/gonapi/actions/runs/53280644825/job/165002344514)
passed on Node 24.24.0, Linux x64, Go 1.27.5 and Rust 1.101.0. The
[diagnostic branch](https://github.com/mkusaka/gonapi/commit/5062d020aa39327ab38097355ef42e768f5ceb7d756d4ca568d176230e48bda2)
adds only the workflow to the candidate. It extracted and checked five
upstream source/fixture/license blobs at napi-rs
[`ec8c3c76`](https://github.com/napi-rs/napi-rs/commit/ec8c3c76b1c627fb13798eb76e0fe1b7acfbe598),
compiled the unmodified
[`read_file_async`](https://github.com/napi-rs/napi-rs/blob/ec8c3c76b1c627fb13798eb76e0fe1b7acfbe598/examples/napi/src/async.rs#L7-L25)
function against that revision's source crates and implemented the Go
analogue with `context.Context` and `os.ReadFile`. Both actual native
addons were packed and installed into a disposable offline npm consumer.

The unmodified upstream
[test body](https://github.com/napi-rs/napi-rs/blob/ec8c3c76b1c627fb13798eb76e0fe1b7acfbe598/examples/napi/__tests__/values.spec.ts#L2593-L2605)
passed its three assertions for each implementation through a deliberately
small AVA-assertion adapter. Added checks passed Promise and Buffer identity,
the actual upstream package.json fixture's bytes, cross-implementation
equality and the expected missing-file error prefix. Strict TypeScript
6.0.3 with Node types 24.19.5 accepted the `Promise<Buffer>` return and
rejected a numeric path in both packages; the Rust declaration was the
upstream generated declaration excerpt and the Go declaration was generated
by gonapi. The [diagnostic artifact](https://github.com/mkusaka/gonapi/actions/runs/53280644825/artifacts/18459838403)
contains the source, test body, native binary digests, declarations, resolved
diagnostic Cargo.lock and MIT license. This is one actual upstream example
and original test case, not a port of the whole napi-rs example suite, use
of its full AVA harness or CLI packager, or proof of arbitrary application
compatibility.

### CPU profiling follow-up

[Run 53280912072](https://github.com/mkusaka/gonapi/actions/runs/53280912072/job/165003188723)
completed on the corrected source. On the same runner, the original
gonapi/napi-go/napi-rs system-compiler builds took median 44.958/28.778/21.949
microseconds per 1 MiB in-place XOR and 83.5/103.9/41.5 ns per no-op
(five process repetitions, nine timed batches apiece). The separate
symbol-retaining diagnostic Go builds reversed the XOR ranking
(28.493/45.594 microseconds), a build-dependent effect, not a production
optimization. The same arithmetic function dominated inside-Go timing,
and the separation persisted across four tested Buffer offsets and
33-transform calls. A fixed bridge cost or input alignment alone does
not explain the observations; the causal build/layout difference
remains undetermined.

Go CPU profiles of the test-only builds resolved the XOR arithmetic leaf
in 200/218 and 343/369 samples; no-op samples include Go/cgo transitions
and substantial unresolved leaves. Separate V8 inspector profiles of the
three unmodified system builds produced nonzero JS-isolate-visible
samples. They do not provide a complete native/Go/JS cost partition.
User-only process-scoped perf was unavailable or not permitted; no native
perf samples or exact managed-Zig binary profile are claimed.
[Sanitized sample counts, timings and independent reader](../benchmarks/results/2027-01-02-cpu-profile/README.md)
document the diagnostic and its limits. No performance improvement was
applied to the production code.

## Previous engineering candidate (5ae6b05b)

The production code and release verification workflow at
[`5ae6b05b59f0`](https://github.com/mkusaka/gonapi/commit/5ae6b05b59f07526e68758369c176a452a1399f1b704044e03a78a9e0e90a02c)
include the narrowly scoped Windows managed release-link reproducibility fix.
The [diagnostic branch baseline](https://github.com/mkusaka/gonapi/actions/runs/53113240315)
reproduced the failure with fully independent Go and Zig caches. All PE code
and data outside the optional build ID and PE reproducible-build metadata
matched; a local pair differed in 86 bytes. Removing the optional Go linker
ID in that target's stripped release mode, retaining `--strip-all,-Brepro`,
made the [patched diagnostic](https://github.com/mkusaka/gonapi/actions/runs/53113873990)
pass byte-identical default-versus-cold and independent cold/cold native
archive comparisons. Go module metadata and the Node-API registration entry
remain intact. Debug and other target builds retain their prior linker flags.
Both actual Windows destinations executed the exact transferred archive
successfully in the final rehearsal.
See [design](design.md#repeated-cross-build-measurements).

| Gate | Evidence | Status |
| --- | --- | --- |
| Native CI | [Run 53114492525](https://github.com/mkusaka/gonapi/actions/runs/53114492525) | Passed all 11 jobs |
| Lifecycle count profile | [Run 53114492629](https://github.com/mkusaka/gonapi/actions/runs/53114492629) | Passed |
| Archive reproduction and actual destination consumers | [Run 53114492555](https://github.com/mkusaka/gonapi/actions/runs/53114492555) | Passed all 13 jobs |
| Continuous qualification | [Supervisor](../verification/qualification.md) | Open. Separate attempts below; neither an observation nor a partial run can close this gate. |
| Publication | No tag, GitHub release or npm upload | Deferred |

All 72 qualification input files were read again from this exact commit and
verified against the exported source. The source manifest is now
`041be77d3dcdfb6095e794a94864c7b80d4eacdc9ecee61a9a6f33cd6ec2521b`.
The primary and two independently populated native build caches and source
copies produced the same Linux x64 basic binary as the preceding candidate.
Each independent copy passed the npm file-allowlist and Node result checks.

| Item | SHA-256 |
| --- | --- |
| Primary and both independent Linux x64 basic addons | `cadb870c5d69e4fee90119a45939c1b8d5d62ba8eeda08f950304ffbd970536c` |
| Primary package manifest | `35e362bea7827619d938f70df3181e6eac7aae8ef8637d5a8ac20bac964cf525` |
| Qualification supervisor | `8b7dbae86d34e9ba0a1b1463fdce6d9715fc2b1166cdff3832407ff25c77631f` |

The exact revision's hosted count profile passed ten rounds (10 million sync,
one million promises and 1,000 Worker terminations) in 15.293 s, with
50.08203125 MiB peak RSS growth and 50.06640625 MiB final growth. Transcript
SHA-256: `986c42efe3682a48a31d5167b419bd715de657bcc5bba6892d4185aa7dc1b1a0`.
The native binary is unchanged, but the source manifest changed; therefore
the 24-hour supervisor was restarted with `GOMAXPROCS=2` for the new revision.
Only the new uninterrupted process and its successful final result can close
the duration gate.

All three hosted workflows finished successfully at this exact revision.
Native CI and the transferred archive rehearsal each covered Linux x64
(Node 22, 24, 26), Linux arm64 (22, 24), macOS arm64 (22, 24), and Windows
x64 (22, 24). The rehearsal additionally passed independent cold-cache
archive comparisons of the managed Zig lane, the Apple system SDK lane
and all four CLI targets, plus the archive assembly job. The nine destination
jobs checked the archived native packages and CLI revision before installation
and runtime tests. Final `pinact run -u` and `actionlint` both succeeded
without changing the workflows. These results close the hosted and archive
gates; they do not close the continuous qualification gate.

The exact final quality job reported 1,814,264 fuzz executions across seven
targets, all 17 selected Go mutants and six selected C mutants killed, and
passing Go vet/race tests and C arena property tests under ASan/UBSan. The
Gobra job checked 15 postconditions with overflow checking and reported zero
errors. Its scope is ASCII identifier classification, bounded allocation
arithmetic, aligned arena advancement and modular stream ring indexing, not
the entire C/Go/Node runtime or concurrent cleanup.

The rehearsal's verified Linux x64 basic archive contained a native binary
with SHA-256
`b70d4b91c8b68a9d77da9c2bbe9c3c37522471f99306b3486932e66315a5c5ee`.
The artifact ZIP, archive manifest and extracted binary digests were checked.
The two independent CI builds matched each other, and both independent local
builds matched the local qualification binary. The CI and local ELF binaries
are exactly 1,854,688 bytes each; all 79 differing bytes are confined to the
optional `.note.go.buildid` metadata section. Every other byte matches. Thus
the exact-source qualification uses a locally independently reproduced
release-mode binary, not the byte-identical hosted archive. Reproducibility
here is scoped to the recorded build environment, and cross-host byte identity
is not established. A future decision to qualify that particular hosted
archive byte-for-byte would require its own uninterrupted run.

### Continuous-run observation (not a qualification result)

In the attempt started on 2027-01-01 at 08:43:35 UTC, after 588 rounds
(3,312.154 seconds), the process had handled
588 million sync calls, 58.8 million Promise results and 58,800 Worker
terminations. The sampled peak RSS growth was 81.72265625 MiB, below the
256 MiB guard, but the block medians (successive 100-round blocks, with an
88-round partial block) were 43.74, 49.38, 55.59, 59.70, 65.23 and 70.63
MiB. Median main-isolate JS heap used rose only from 7.341 to 7.433 MiB;
external memory stayed about 3.911 MiB. This trend needs investigation if
it continues; it is neither a leak attribution nor a passing soak. The
source review found matching release paths for the dispatcher, jobs,
Promise references, TSFN owner, class handles and native frames. Keep the
running process and thresholds unchanged. If the test fails or is
interrupted, run isolated fresh-process controls for Promise-only traffic,
plain JS Worker churn, addon load without work, synchronous calls, pending
waits and pending class calls. Compare native allocation/finalization counts,
Go heap/goroutine/stack metrics, V8 metrics and aggregate allocator and
anonymous RSS measurements. Only change the implementation after attributing
the growth; keep the original failure or interruption and requalify any
modified candidate. Do not substitute a relaxed budget or combined durations.

After 2,269 complete rounds (13,150.977 seconds), the process remained
running. It had processed 2.269 billion synchronous calls, 226.9 million
Promise results and 226,900 Worker terminations. Peak growth reached
157.08984375 MiB, with successive 100-round block medians rising roughly
four to six MiB per block while the main JS heap median stayed near 7.44
MiB. This is a material stability concern: continuation at this slope
would exceed the limit before 24 hours. To avoid disturbing qualification,
isolated controls can run on a separate CI diagnostic branch in parallel.
The measurement alone cannot identify which workload or allocator owns the
retained memory. These are historical samples. No final receipt for the 08:43:35 attempt
was available at handoff; do not infer that it is still running or failed.

### Independent rebuild and Worker controls (not a duration result)

Two further Linux x64 checkouts of the same `5ae6b05b` revision built the
basic package independently with Go 1.27.5 and Zig 0.14.1, separate Go build
and Zig caches and the build cache disabled in gonapi. Their entire `dist`
directories matched. Each passed all eight basic Node 24.24.0 tests, including
offline installation. The [new pair's pins](../verification/candidates/5ae6b05b-linux-x64-cf8685f1.json)
are distinct from the [earlier local pair's pins](../verification/candidates/5ae6b05b-linux-x64.json).
Against the verified hosted rehearsal binary above, each new ELF differs
in 79 of 1,854,688 bytes, all inside `.note.go.buildid`. The source manifest
and supervisor are unchanged. Only use a pin set with its matching attempt;
a new attempt starts at zero. Nothing here establishes the other host's status.

A deliberate interruption of a disposable supervisor after 10 full rounds
(131.391 s, 10 million synchronous results, 1 million Promises, 1,000 Worker
terminations) on this rebuild reached 40.457 MiB peak RSS growth and 38.195
MiB at the last sample. Its transcript digest was
`d814385076e1993f3edfca690ff7f06e2793f57cf1c33e0f560ec40431dfefe6`.
Counts-only validation succeeded, but the supervisor exited nonzero and both
duration and completed-bundle checks rejected it, as required.

At 2027-01-01 22:05:09 UTC, a **separate** uninterrupted attempt on this
rebuild began from zero with an [independent local observer](../verification/qualification.md#independently-recheck-local-observer-evidence).
The observer records boot and process identities every minute. It cannot
guarantee host availability. Require the original successful result, matching
pins and independent process history before any conclusion. Neither this
start record nor a terminal run on another host is evidence of success here.

The [Worker controls](../diagnostics/rss/README.md) separate parent-only
loading, per-Worker loading and pending addon work from plain JS churn on
one runner, repeating in reverse order. The [ownership probe](../verification/native-lifecycle.md)
uses a separate, instrumented host build: all five measured resource counts
returned to baseline after each of 256 Worker terminations with nine pending
Promises per Worker. This is not a count of retained bytes, a finding about
other allocators, or evidence that the original 24-hour run has passed.

The [same-runner 320,000-Worker follow-up](../benchmarks/results/2027-01-02-rss/paired/README.md)
and [allocator controls](../benchmarks/results/2027-01-02-rss/allocator.md)
separate common Worker RSS growth from the extra cost of pending class
work. No diagnostic process contributes duration credit.

Two later rehearsals at [bc543505](https://github.com/mkusaka/gonapi/actions/runs/53206594502)
and [67bd4c66](https://github.com/mkusaka/gonapi/actions/runs/53210819560)
passed all 13 jobs each without changing this candidate's qualified inputs.
The candidate-addons artifacts (18428806166 and 18431366696) were independently
downloaded and their ZIP SHA-256 digests checked against GitHub. All 10 npm
archives and both archive manifests matched byte-for-byte between them. Only
the revision fields of the build record differed. Both Linux x64 basic
packages contained the same hosted binary shown above, not the other host's
standalone binary.

## First expanded candidate (superseded)

The expanded implementation is at commit
[`272df4bc9d29`](https://github.com/mkusaka/gonapi/commit/272df4bc9d2976d47bc3995e47f188b9b341da893dc2f0a25fd654f3b20e374c).
This review is for the code and workflows at that revision. Later documentation
updates only record evidence and do not change the qualification inputs.
The validation follow-up
[`a2420e55`](https://github.com/mkusaka/gonapi/commit/a2420e556ce4caabecd701aa17aa264937d0bd597a741db780d5abc9037529ce)
changes only two test harnesses: consumers execute in child processes so
Windows can delete pinned DLLs after process exit, and revision parsing
accepts both SHA-1 and SHA-256 Git repositories while retaining exact CI
revision equality. The qualified source manifest and binary are unchanged.
Tags, GitHub releases and npm publication are deferred. The test package
version does not imply a stable release.

The [hardening plan](hardening.md) explains the expanded user-facing changes,
review decisions, and acceptance criteria. The [compatibility](compatibility.md),
[developer workflow](ux.md) and [packaging](packaging.md) documents cover
migration, existing Go asset reuse and the multi-host Apple SDK boundary.

| Gate | Evidence | Status |
| --- | --- | --- |
| Native CI | [Run 53111986824](https://github.com/mkusaka/gonapi/actions/runs/53111986824) | Passed all 11 jobs after test-only fixes |
| Lifecycle count profile | [Run 53111265149](https://github.com/mkusaka/gonapi/actions/runs/53111265149) | Passed (10 million sync, one million Promise results, 1,000 Worker terminations) |
| Independent archive and destination rehearsal | [Run 53111986782](https://github.com/mkusaka/gonapi/actions/runs/53111986782) | Darwin and CLI independent builds passed; Windows archive mismatch in Linux managed lane; transferred consumer matrix not reached |
| Continuous qualification | [Supervisor](../verification/qualification.md) | Started 2027-01-01 08:14:22 UTC; interrupted for a source revision change; no duration credit |
| Publication | No tag, release or npm upload | Deferred |

The hosted lifecycle count run took 20.965 s, with peak RSS growth of
42.6796875 MiB against the 256 MiB budget. Its original count transcript
SHA-256 was `04507d45ffb98a7c402fc81c350cbfca0588da60c5e662d7257caeeee89d91f2`.
Passing this profile does not satisfy the continuous-duration requirement.
The preceding proof-refinement revision
[`3b0e2bba`](https://github.com/mkusaka/gonapi/commit/3b0e2bbac276251053c5e2fb8295761055690c50baeefd60546296834b81128b)
passed Gobra with no errors, including the new stream ring index. The original
candidate's Native CI run 53111265105 also passed Gobra, quality and all Linux
jobs. The Windows Node 24 functional tests passed but an example suite's
temporary directory cleanup failed because native Go libraries remain loaded
until process exit. The test harness was corrected without modifying native
ownership. The follow-up passed every native job on Linux x64 (Node 22, 24,
26), Linux arm64 (22, 24), macOS arm64 (22, 24) and Windows x64 (22, 24),
including onboarding. The quality job verified Go vet/race, native arena
sanitizers, property tests and all 23 selected mutations (17 Go, six C).
Seven fuzz targets ran 1,043,483 executions across their final counters,
without a failure. The exact follow-up Gobra job reported zero errors.

The release CLI archive job and the SDK-dependent Darwin native archive job
passed independent byte comparisons. The Linux lane's independently built
basic Windows x64 npm archive manifest differed, although the first build's
standalone-versus-split Windows comparison passed. The strict archive gate
correctly failed and skipped transferred consumer jobs. Investigate native
binary versus archive metadata differences before altering linker flags.
Passing tests on the destination's host-built addons do not substitute for
installation of the exact transferred archives.

### Exact qualification inputs

All 72 files covered by the qualification source manifest were independently
read from the exact GitHub commit and compared byte for byte to the exported
sources. Go 1.27.5, Node 24.24.0 and a managed Zig 0.14.1 Linux x64 release
build were selected, without native artifact reuse.

| Item | SHA-256 |
| --- | --- |
| Source manifest | `d3eb2e224933838c210221fa8399ac4277f04d21097d9c2e4d4ad32649f54387` |
| Primary Linux x64 basic addon | `cadb870c5d69e4fee90119a45939c1b8d5d62ba8eeda08f950304ffbd970536c` |
| Independent basic addon, build 1 and build 2 | `cadb870c5d69e4fee90119a45939c1b8d5d62ba8eeda08f950304ffbd970536c` |
| Primary package manifest | `35e362bea7827619d938f70df3181e6eac7aae8ef8637d5a8ac20bac964cf525` |
| Supervisor | `8b7dbae86d34e9ba0a1b1463fdce6d9715fc2b1166cdff3832407ff25c77631f` |

Two independent source trees with their own cold Go and Zig global caches
produced byte-identical natives matching the primary export. Both had the
same verified source manifest and passed package allowlist and basic Node
execution checks. The primary also passed the count profile in 79.290 s with
40.44140625 MiB peak sampled RSS growth. Its count transcript digest was
`d9f58fc49032674f4307275ea90eaf05978ae956a923d50a906e6600a07411d4`.

The continuous supervisor ran with `GOMAXPROCS=2` on the matching primary
binary. This attempt was deliberately interrupted after the Windows release
linker source change was approved and merged. The last complete record covered
265 rounds, with 265 million sync results, 26.5 million Promise results,
26,500 Worker terminations, 1,644.984 seconds elapsed, and 62.3046875 MiB peak
sampled RSS growth. The supervised command was interrupted without a successful
result file or exit. The run is incomplete and contributes no duration to the
new exact-source qualification. The execution host is not guaranteed persistent.
No partial run can be combined with another attempt.

### Performance observations

The [matched five-run comparison](../benchmarks/results/2027-01-01/README.md)
uses the exact pre-rehearsal core revision, with recorded binary hashes and
raw samples. Its interleaved and isolated process methods show why the result
cannot honestly be summarized as universal superiority over napi-go or
napi-rs. Record conversion favors gonapi consistently over napi-go; Rust
remains faster in many scalar calls and has a smaller native binary. Owned
Buffer and large transform results vary by process mode. Prior optimization
experiments and rejected designs are retained in the
[benchmark notes](../benchmarks/README.md).

The managed Darwin cross compiler can build the simple basic fixture but
cannot link every ordinary Go dependency graph against its bundled SDK
stubs. The revised rehearsal builds the advanced fixture with Apple's
system SDK on macOS and combines independently checked archives. The actual
transferred-package destination matrix, not binary headers alone, is the
acceptance criterion. No resolver stub or silent DNS behavior change is used.

---

## Historical native preview candidate review

Reviewed [41353bcc](https://github.com/mkusaka/gonapi/commit/41353bcc03f4f18c153d7d6b372f235c55969be53c2c8d60ec199b4fbccb09a9).
This review covers engineering readiness. Tagging, uploads and npm publication
are deferred. The example package version is a test input.

### User-visible changes

The [generated callback](wrapper.md) keeps property reads and checks on
the Node thread. A synchronous owned byte argument followed only by numeric or Boolean parameters can now
skip an intermediate allocation. Large typed results can copy directly
to newly allocated JavaScript storage. The [measurements](../benchmarks/README.md#hosted-comparison-at-41353bcc)
cover records and strings as well as owned and borrowed Buffer inputs.
Owned byte performance varied across runs. See [transfer cases](../benchmarks/transfers.md)
for the separate optimized signatures.

Windows release builds with managed Zig now strip debug information at
the final link. Existing Go exports, TypeScript declarations and npm loader
layout need no migration for this change. Review the earlier [compatibility
notes](compatibility.md) for error handling, Promise behavior and archive
allowlists. Consumers should use the matching loader and native package.
If a candidate fails, restore both packages from the last verified lockfile.

### Build and test inputs

Local builds used Go 1.27.5 on Linux x64, with Zig 0.14.1 for the managed
cross-builds. The source snapshot fixes the [module](../go.mod) and
[benchmark dependencies](../benchmarks/baseline/go.mod). SHA-256 of the
two checksum files in this snapshot follows.

| File | SHA-256 |
| --- | --- |
| go.sum | `d3aac89ef4ea1d17b96ff1eb7515abc2f8422e218999f04f1f20f0a35d1a1040` |
| benchmarks/baseline/go.sum | `c7cf086cdbe53db09149b24e4f5a5538f2ce476b31eb8e61c82a15d45f359d99` |

[Native CI](https://github.com/mkusaka/gonapi/actions/runs/52845432335)
passed on Linux x64 with Node 22, 24 and 26 and on Linux arm64, macOS
arm64 and Windows x64 with Node 24. The package checks use TypeScript
6.0.3 and Node declarations 24.19.5. See the [archive inventory](packaging.md)
for the expected contents and bundled notices. The host matrix verifies
installation and execution. Separate managed cross-builds checked format,
architecture and package metadata for all four targets.

The [quality jobs](https://github.com/mkusaka/gonapi/actions/runs/52845432335)
passed with all 14 selected mutations detected and zero Gobra errors.
[Proof scope](../verification/README.md) excludes the native ABI and
scheduler. The [workload job](https://github.com/mkusaka/gonapi/actions/runs/52845432296/job/163589432677)
passed 10 million synchronous calls, one million promises and 1,000
Worker terminations in 20.662 seconds. Peak sampled RSS growth was 44.05 MiB.

### Native build comparison

Independent Linux x64 builds of the basic example matched at SHA-256
`27337bdaacebc31aa28f9ff73f4719fd52a5a4695b561a2ec5e7037ef5a41748`.
The Windows x64 managed build and the corresponding platform package
matched at `edc4f12fddeca963127ec696d8755906059df9d9ab75b5b926a3b0a57b4b9804`.
The [linker experiment](design.md#repeated-cross-build-measurements) explains
why this depends on the build mode. These comparisons do not establish
byte identity across different compiler versions or for arbitrary packages.

### CLI reproducibility rehearsal

All four CLI executable pairs matched byte for byte. The input files matched
the reviewed export of [`41353bc`](https://github.com/mkusaka/gonapi/commit/41353bcc03f4f18c153d7d6b372f235c55969be53c2c8d60ec199b4fbccb09a9).
The table identifies development builds before release signing. No binary was uploaded.

| CLI target | Bytes | SHA-256 of each copy |
| --- | ---: | --- |
| Linux amd64 | 10,039,456 | `bb23b5709f14305fb2d689137e42ddf4fde026e20de3ff41b1aee7c3a4ebdb48` |
| Linux arm64 | 9,306,272 | `b103382ed8a613a3b195bc4095a5c128fb642b56ff0d59c08dd99fa4e0dacbd7` |
| macOS arm64 | 9,468,082 | `6a67201ed63f2e23c3eb121bfc6f9daec465141b55026c264346be4a2dba3872` |
| Windows amd64 | 10,325,504 | `0b784964e1bb44f80058e8f927597ade271fbf0898a05eacf6be0c957ce778b9` |

#### Method

Two isolated source copies on one Linux amd64 host used Go 1.27.5,
separate Go build caches and the same offline module cache. The two caches
were populated independently during a preliminary build. A change to the
Windows linker flags during the rehearsal prompted fresh source copies and
a repeat of all eight builds. Only the repeat appears above. The external
module was `github.com/pelletier/go-toml/v2` v2.4.3, with the checksum
`h1:GTRvJQutkOSftxIFD5xw9aepkYNuPWmVJpffdDPYVpY=` from go.sum.

The sorted input manifest had SHA-256
`5138b181f3548ac84442652cf45c7ecec69f91013dcce0ee52c09fb1404305ae`.
Recompute it on Linux using GNU tools from the source root.

```sh
find cmd internal napi go.mod go.sum -type f -printf './%p\0' |
  LC_ALL=C sort -z | xargs -0 sha256sum | sha256sum
```

For each source copy and target, select a separate build cache per copy
and an unused output name. Use `darwin` for macOS.

```sh
export GOMAXPROCS=1 CGO_ENABLED=0 GOWORK=off GOTOOLCHAIN=local GOPROXY=off
GOOS="$os" GOARCH="$arch" GOCACHE="$cache" go build \
  -trimpath -buildvcs=false -ldflags='-s -w' -o "$output" ./cmd/gonapi
go version -m -json "$output"
sha256sum "$output"
```

#### Checks and limits

Each pair passed `cmp`. The executable formats, Go architecture settings,
dependency version and module checksum matched the intended builds. Build
metadata showed path trimming enabled, cgo disabled and no VCS fields.
Byte scans found no matches for the tested checkout, home or temporary
directory paths, email patterns or common credential formats. These scans
cannot exclude every possible private string.

Only the Linux amd64 CLI was executed during this rehearsal. Its version
command reported `gonapi (devel) go1.27.5`. Recheck any version-stamped,
signed or archived deliverable after packaging. This comparison covers the
CLI on one build host. Native addons, generated source packages and npm
archives each need their own evidence. Building a native addon still uses
cgo and a C toolchain.

Before distributing CLI archives, review the [CLI notices](CLI-NOTICES.txt) for gonapi, bundled Node headers,
Go runtime and go-toml v2 notices together. The CLI links go-toml v2 and
its module contains a separate MIT license. Keep the CLI notice inventory
separate from the application's package notices.

### Continuous test

The [supervisor](../verification/qualification.md) used Node 24.24.0 on
Linux x64. The first attempt on this revision completed 36 rounds in
1,542.703 seconds. The next round hit the 120-second watchdog. The last
three complete rounds took 106, 106 and 101 seconds. A separate control
starting four empty Node Workers on the same busy host took 9.48 seconds.
Host scheduling could explain the timeout, but the control cannot rule
out other causes. The failed run contributes no time to qualification.
The 24-hour gate remains open.

A retry with GOMAXPROCS set to two and four CPUs available to the process
completed eight rounds in 115.320 seconds. A Worker then missed the 30-second
startup deadline. No previous samples count toward the next attempt.
