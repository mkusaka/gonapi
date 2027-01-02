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
