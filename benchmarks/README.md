# Native boundary benchmark

Use a Linux x64 host, Go 1.27.5 and Node 24. From the repository root, build
the generated package and the isolated napi-go v0.1.0 fixture with trimming
and release flags. Only the nested benchmark module depends on napi-go.

```sh
go run ./cmd/gonapi build -source examples/basic
(cd benchmarks/baseline && go build -trimpath -buildmode=c-shared -ldflags='-s -w' -o ../baseline.node .)
for run in 1 2 3 4 5; do
  node benchmarks/run.cjs benchmarks/baseline.node
done | node benchmarks/report.cjs
```

Each process validates representative results, alternates the order of the two
implementations, discards three warmup batches and records nine timed batches.
The report uses the median batch time per operation from each process, then
the median across processes. A ratio above one favors gonapi. Inspect the
raw JSON Lines for dispersion before drawing conclusions. Keep the host and
toolchain fixed, leave both garbage collectors enabled, and avoid other builds.

## Ownership

The napi-go synchronous byte decoder borrows input memory. For the owned-input
case its adapter calls `bytes.Clone` to match ordinary gonapi `[]byte` semantics.
The borrowed case uses napi-go's default and gonapi's explicit `BufferView`.
Both return an independent 64 KiB Buffer. A comparison of both defaults alone
would charge only one implementation for an extra copy. Strings are ASCII
identity calls, including the opportunity to reuse an unchanged string.
This is a boundary microbenchmark. Transforms, large nested structures,
asynchronous work and real applications require separate measurements.

## Development measurements

The implementation in `3b139a6` was sampled on Linux x64, Node 24.24.0,
Go 1.27.5, Intel Xeon Platinum 8573C, with the system C compiler. Five fresh
Node processes ran on a shared host with concurrent builds. These are
diagnostic results. The last column gives the minimum and maximum within-run
ratios. It is not a confidence interval.

| Operation | gonapi ns | napi-go ns | Ratio of medians | Run range |
| --- | ---: | ---: | ---: | ---: |
| No-op | 348 | 660 | 1.90 | 1.37–2.25 |
| Two numbers | 466 | 804 | 1.73 | 1.06–1.73 |
| String 16 B | 1,921 | 1,976 | 1.03 | 1.00–1.46 |
| String 1 KiB | 2,129 | 5,554 | 2.61 | 0.65–3.77 |
| String 64 KiB | 256,588 | 482,057 | 1.88 | 0.96–1.94 |
| Owned input 64 KiB | 271,786 | 327,347 | 1.20 | 0.60–1.59 |
| Borrowed input 64 KiB | 21,861 | 48,972 | 2.24 | 0.43–9.11 |
| Five-field input | 4,578 | 9,141 | 2.00 | 1.57–3.40 |
| Five-field result | 3,205 | 11,350 | 3.54 | 1.87–4.39 |

Record conversion, no-op and two-number calls favored gonapi in all five
runs. The string and byte results changed order across runs. Borrowed inputs
were especially noisy. Repeat these cases on a quiet machine with larger
sample sizes before treating the differences as a reliable advantage.
The fixture does not establish a general ranking against napi-rs or measure
production application speed. See the [async measurements](async.md) for a
separate scheduling benchmark.

## Repeat under a different host load

A second five-process sample used the same Linux x64 binaries and benchmark
script during the continuous lifecycle exercise, after the heavy cross builds
finished. This sample is also subject to contention.

| Operation | gonapi ns | napi-go ns | Ratio of medians |
| --- | ---: | ---: | ---: |
| No-op | 181 | 226 | 1.25 |
| Two numbers | 244 | 364 | 1.49 |
| String 16 B | 501 | 704 | 1.41 |
| String 1 KiB | 1,802 | 3,218 | 1.79 |
| String 64 KiB | 102,726 | 130,986 | 1.28 |
| Owned input 64 KiB | 180,237 | 126,292 | 0.70 |
| Borrowed input 64 KiB | 15,124 | 13,339 | 0.88 |
| Five-field input | 1,495 | 4,858 | 3.25 |
| Five-field result | 1,761 | 5,455 | 3.10 |

Both byte cases favored napi-go in the repeat. Across the ten individual
processes each byte case favored gonapi five times. This makes a general
Buffer speedup claim unjustified. Separate input allocation, Node buffer
allocation and result copy costs on an isolated machine before selecting
further fast paths. Preserve the ownership guarantees in the process.

## Hosted runner

The [Linux x64 CI run](https://github.com/mkusaka/gonapi/actions/runs/52786967394/job/163390066465)
used Node 24.22.3 on an AMD EPYC 9V74. The table gives one process's
nine-batch median per implementation. Treat these as a separate observation
from the two local series above.

| Operation | gonapi ns | napi-go ns | Ratio |
| --- | ---: | ---: | ---: |
| No-op | 78 | 95 | 1.22 |
| Two numbers | 92 | 121 | 1.32 |
| String 16 B | 149 | 176 | 1.18 |
| String 1 KiB | 484 | 827 | 1.71 |
| String 64 KiB | 15,364 | 23,628 | 1.54 |
| Owned input 64 KiB | 11,716 | 12,402 | 1.06 |
| Borrowed input 64 KiB | 5,631 | 6,369 | 1.13 |
| Five-field input | 795 | 1,935 | 2.43 |
| Five-field result | 625 | 2,072 | 3.32 |

All nine medians favored gonapi on this runner. Only four of nine paired
owned-input batches favored gonapi, reinforcing the need for a separate
Buffer performance investigation.

## After the Promise ownership change

[The follow-up CI job](https://github.com/mkusaka/gonapi/actions/runs/52816715194/job/163491883792)
ran the same synchronous comparison on Linux x64 and Node 24.22.3 at
revision `e6e5821`. The asynchronous lifecycle changes are covered by a
[separate job](https://github.com/mkusaka/gonapi/actions/runs/52816715143).

| Operation | gonapi ns | napi-go ns | Ratio |
| --- | ---: | ---: | ---: |
| No-op | 74 | 90 | 1.22 |
| Two numbers | 93 | 127 | 1.37 |
| String 16 B | 145 | 170 | 1.17 |
| String 1 KiB | 535 | 857 | 1.60 |
| String 64 KiB | 15,551 | 24,191 | 1.56 |
| Owned input 64 KiB | 10,779 | 10,729 | 0.995 |
| Borrowed input 64 KiB | 5,336 | 5,659 | 1.06 |
| Five-field input | 676 | 1,670 | 2.47 |
| Five-field result | 709 | 2,001 | 2.82 |

The second hosted run confirmed the direction of the record results.
Owned bytes took about 0.47% longer here. The borrowed byte result was
about 6% faster by ratio. Both byte cases remain sensitive to host load.

## Additional transfer cases

The [transfer benchmark](transfers.md) exercises an owned byte slice before
scalar arguments and a typed view returned from Go. The generated code can
now avoid staging those bytes in a separate C allocation on eligible paths.
A later property getter still forces an input snapshot. The initial local
timings changed direction under contention. The eliminated copy is a
structural improvement without a measured universal latency guarantee.

## Hosted comparison at 41353bcc

The [Linux x64 job at 41353bcc](https://github.com/mkusaka/gonapi/actions/runs/52845432335/job/163589434258)
recorded lower median times for gonapi in all nine cases. Both this job
and the [earlier job at e6e5821](https://github.com/mkusaka/gonapi/actions/runs/52816715194/job/163491883792)
used Node 24.22.3 on AMD EPYC 9V74 runners. Each job measured one process
with nine timed batches per implementation.

Times are nanoseconds per operation at `41353bcc`. Each ratio divides
napi-go v0.1.0's median by gonapi's median within the same job. Wins count
paired batches in which gonapi took less time at `41353bcc`.

| Operation | gonapi ns | napi-go ns | Ratio 41353bcc | Ratio e6e5821 | Wins |
| --- | ---: | ---: | ---: | ---: | ---: |
| No-op | 97 | 116 | 1.196 | 1.216 | 9/9 |
| Two numbers | 123 | 161 | 1.309 | 1.366 | 9/9 |
| String 16 B | 191 | 244 | 1.277 | 1.172 | 9/9 |
| String 1 KiB | 624 | 1,071 | 1.716 | 1.602 | 8/9 |
| String 64 KiB | 19,565 | 31,298 | 1.600 | 1.556 | 9/9 |
| Owned input 64 KiB | 11,920 | 14,786 | 1.240 | 0.995 | 5/9 |
| Borrowed input 64 KiB | 5,778 | 6,059 | 1.049 | 1.061 | 9/9 |
| Five-field input | 953 | 2,182 | 2.290 | 2.470 | 9/9 |
| Five-field result | 817 | 2,594 | 3.175 | 2.822 | 9/9 |

Record conversion favored gonapi in all nine pairs for both directions.
Owned bytes favored gonapi in only five pairs, up from four in the
earlier job. The absolute time for gonapi's owned input rose from 10,779
to 11,920 ns while napi-go's rose from 10,729 to 14,786 ns. The higher
ratio alone cannot establish an improvement between revisions.

The two byte cases each take one input and return a Buffer. The paths for
an owned slice followed by a scalar and for typed-array results require
the [separate transfer benchmark](transfers.md).

## Comparing against napi-rs

The [Rust fixture](napi-rs/README.md) supplies the same public operations
using the napi-rs 3 macro and Node-API 8. Its locked dependencies and
equivalence preflight make the comparison repeatable. The runner also
supports bulk records and owned byte transformations. Separate scripts
measure Promise scheduling, initial load and resident memory.

An initial local three-way run against the pre-hardening Go implementation
used Node 24.24.0, Go 1.27.5, Rust 1.101.0, napi-go v0.1.0 and napi-rs
3.18.0. The shared development host was also running builds. These single
process medians identify investigation targets and must be repeated.

| Operation | gonapi ns | napi-go ns | napi-rs ns |
| --- | ---: | ---: | ---: |
| No-op | 125 | 181 | 76 |
| Two numbers | 247 | 410 | 171 |
| String 16 B | 274 | 382 | 242 |
| String 1 KiB | 1,291 | 5,610 | 2,390 |
| String 64 KiB | 97,078 | 143,826 | 75,446 |
| Owned input 64 KiB | 148,924 | 105,292 | 101,714 |
| Borrowed input 64 KiB | 14,944 | 56,184 | 17,470 |
| Five-field input | 2,024 | 7,911 | 1,899 |
| Five-field result | 2,614 | 8,533 | 1,665 |

The Rust fixture had lower medians for seven of these cases. The Go fixture
had lower medians for the 1 KiB identity string and borrowed Buffer.
A ranking on this shared host cannot establish general superiority.

The [2027-01-01 core-revision measurements](results/2027-01-01/README.md)
include raw samples and exact binary digests for 17 synchronous operations
in both interleaved and isolated modes, repeated asynchronous throughput
and event-loop service, and startup measurements. The result supports a
strong record-conversion improvement over napi-go, not universal domination
of either implementation. Use the isolated and interleaved results together
before changing a codec or claiming a performance benefit.

## Overflow arena experiment

The original frame allocator uses an inline 1 KiB arena and allocates an
individual native block on each overflow. A prototype groups small overflow
requests into 4 KiB blocks and advances the Go-side cursor directly using
the verified alignment helper. Five interleaved process runs compared
otherwise identical generated add-ons. Larger record-vector output fell
from 1,029,618 ns to 813,721 ns (about 21 percent); vector input fell from
846,543 ns to 791,131 ns. The 64 KiB owned Buffer case was slower in this
sample (34,096 vs 41,076 ns); the large Buffer transform varied in both
directions. These are shared-host measurements. The C property test
checks aligned, disjoint, retained allocations and arithmetic rejection
while the Go proof remains limited to size and cursor contracts.

Two variants attempted to decode short strings into spare overflow-block
capacity rather than query UTF-8 length first. Across seven and five paired
processes respectively, the 1,024-record input was about 1 percent slower
in both variants and the short identity string was roughly 11 to 12 percent
slower. The 64-record input moved in the opposite direction. Retain the
existing inline string path rather than increasing hot-path branching for
an inconclusive result. The retained arena tests cover mixed-length Unicode
inside record vectors and allocation-budget accounting.

A separate application-only Go benchmark compared a scalar loop, eight-byte
word processing and the standard library XOR routine in 4 KiB chunks.
For 1 MiB the median application times from three runs were 1.577 ms,
0.462 ms and 0.188 ms. Both Go benchmark variants now share the optimized
standard-library operation. This gain concerns the application's algorithm,
in addition to the separately measured binding costs.

## Scalar and string experiments

A dedicated frame-free ABI for synchronous floating-point functions was
prototyped with the same error boundary and real C-to-Go entry. Five
paired-process measurements did not show a repeatable gain. The no-op
median was 208 ns with the original frame and 234 ns with the scalar
prototype. Addition was 187 ns and 184 ns respectively. Retain one
generated frame convention instead of adding a second micro-ABI.

A separate lossless string-identity prototype reused the original JS
handle even for short inputs. The 16-byte median fell from 281 ns to
222 ns across five paired processes, with every paired median lower.
The 128-byte and 1 KiB results were inconsistent. Use short reuse only
when the returned Go string has the same backing pointer and length and
does not contain U+FFFD. Keep the existing large-input direct path, and
test named string types and unmatched UTF-16 surrogates.

## Async, startup and build measurements

The same host ran separate processes for immediately resolved asynchronous
arithmetic. Medians per call for concurrency 1 and 64 were 29,972 and
3,510 ns for gonapi and 44,956 and 7,023 ns for napi-rs. The napi-go adapter
used its actual Async1 API and measured 30,552 and 3,808 ns on this host.
Event-loop latency varied. These runs use different Go and Tokio schedulers, check equal
results and are not a full async application comparison.

Nine subprocess samples for each add-on measured load plus a first call.
The medians were 6.76 ms gonapi, 5.79 ms napi-go, and 3.48 ms napi-rs.
Resident-memory growth after load, first call and JS GC was 2,854,912,
4,427,776 and 1,380,352 bytes. The release-mode binary sizes were 1,648,016,
2,718,224 and 1,180,712 bytes. These measurements predate the later
application and runtime changes; they include the Go loader for gonapi and
direct binary loading for the baselines.

Run `node benchmarks/build-time.cjs` with the needed dependencies already
available. It builds the CLI once outside the measured interval and uses
independent temporary compilation caches. The fresh/unchanged build times
on the shared host were 21.275/1.346 s for gonapi, 18.069/0.138 s for
napi-go and 30.630/0.043 s for napi-rs. Downloads were excluded. The
warm-build gap motivates investigating conservative artifact reuse keyed
to the actual Go build inputs. An unverified cached binary must never
count as an independent release build.

With the managed Zig toolchain already installed, add `--managed-cache`
to measure the opt-in native reuse path separately. The benchmark checks
that the unchanged rebuild reports an actual cache hit, then forces a
fresh link and compares all three native digests. It does not compare this
same-source warm-cache experiment to independently populated release
build caches.

In a later development run with the same dependency versions, the basic
example took 26.198 s for the fresh managed-cache build, 1.131 s for the
verified cache hit and 1.274 s for an unchanged fresh link, with matching
native digests. The same run measured system gonapi builds at 25.698 and
1.415 s, napi-go at 18.705 and 0.324 s, and napi-rs at 41.158 and 0.086 s
(cold/warm). The cache avoids linking but still discovers and verifies
dependencies; its benefit depends on link cost and module size. These single
measurements on a shared host do not establish a universal build speedup.
