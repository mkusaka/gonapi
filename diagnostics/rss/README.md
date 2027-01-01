# Is the Worker RSS trend specific to the addon?

This is a diagnostic, not a qualification threshold. In the earlier
[separate-runner controls](https://github.com/mkusaka/gonapi/actions/runs/53138455144),
400 rounds completed per mode on Linux x64 with Node 24.24.0. The fitted RSS
slopes over rounds 101–400 were 451 B/Worker (plain JS), 429 B/Worker (require
the addon) and 533 B/Worker (terminate with pending native work). Promise-only
traffic was 0.394 B/**result**, not per Worker. RSS growth on plain Workers
is real in that experiment. Dividing 451 by 533 does **not** identify the
fraction of memory leaked by either Node or the addon: these are different
processes on different runners, not an accounting of live allocations.

Over the [same 300 samples](../../benchmarks/results/2027-01-02-rss/README.md), anonymous RSS slopes were 451, 428 and
533 B/Worker respectively. Main-isolate heap-used slopes were only 1.05,
1.00 and 2.01 B/Worker and the file-backed RSS slope was zero. Anonymous
pages include more than live objects; compare with the [native resource
probe](../../verification/native-lifecycle.md) rather than attributing them
to the addon. Node's [memory usage documentation](https://github.com/nodejs/node/blob/v24.24.0/doc/api/process.md#a-note-on-process-memoryusage)
also distinguishes process-wide RSS from per-thread fields.

## Compare on one host

Build the ordinary `examples/basic` addon. Use the same binary in all native
arms; the runner checks its digest before every process and at the end.
From the repository root:

```sh
go build -trimpath -o gonapi ./cmd/gonapi
./gonapi build -compiler zig -source examples/basic -out dist
node --test diagnostics/rss/compare.test.cjs
node diagnostics/rss/compare.cjs --addon dist/addon.node --out .gonapi-rss-smoke --profile smoke
node diagnostics/rss/compare.cjs --addon dist/addon.node --out .gonapi-rss-full --profile full
```

Use a new output directory each time. The four arms run serially in fresh Node
processes, first in the order below and then in reverse. They have identical
worker count and group size (four simultaneous Workers). No workers or
processes are reused between arms. Avoid running other benchmarks on the same
host. Do not start this job alongside qualification on the same machine.

| Arm | Parent | Workers |
|---|---|---|
| bare | JS only | idle message ports, no addon |
| parent-load | addon loaded | identical to bare |
| require-only | addon loaded | load addon, no calls |
| pending-mixed | addon loaded | 8 waits and one aliased class wait pending when terminated |

The driver originates from the [diagnostic branch](https://github.com/mkusaka/gonapi/blob/7ed421a4a3ea5c9643ef761834c60ef1c999e45928e9e2494f732cb7acfbef57/diagnostics/rss/retention.cjs).
Each arm performs a separate warmup, confirms Worker exit and checks explicit
GC samples in the main isolate. GOMAXPROCS=2 and Node's expose-gc flag are
fixed for children; NODE_OPTIONS is cleared. Record Go, Zig, libc, allocator
settings and host load alongside the result when sharing comparisons.

- **Smoke** runs 2 rounds of 4 measured Workers per process and checks wiring.
  No slope is reported.
- **Pilot** (the default) runs 25 rounds of 8 per process, discards the first 5
  rounds for slopes, and is for checking instrumentation, not attribution.
- **Full** runs 400 rounds of 100 per process, fits slopes after round 100 and
  measures 320,000 Workers across eight processes, plus warmups.

`plan.json` pins the binary and driver, order, runtime, and settings.
Per-process JSONL keeps the observations. `summary.json` appears **only after
all eight runs succeed**; it reports each slope and the three adjacent signed
differences for each pass, not just their average. RSS and JS heap slopes are
bytes/Worker. Anonymous RSS uses Linux smaps when readable; otherwise its
slope is null. The slopes describe the observed interval, not indefinite
growth. Disagreement between forward/reverse differences warrants repeats
on an idle host and allocation/lifetime counters, not a runtime change.
Nothing here relaxes, restarts or counts toward the uninterrupted 24-hour
[qualification](../../verification/qualification.md).

## Hosted run

The [paired control workflow](../../.github/workflows/rss-controls.yml) runs
the smoke profile for changes to these scripts or the workflow on main.
For a full measurement, either dispatch `full` manually or include
`[paired-rss:full]` in the head commit message of such a push. Only these
explicit requests run the long comparison. One Linux runner builds its
own managed-Zig addon, finishes building and testing, then runs the entire
comparison sequentially. This tests the checked-out code, **not** a
downloaded release-rehearsal artifact. There are no release permissions or
schedule. If a runner times out, the comparison is incomplete; do not
splice in another runner's results.

If all arms pass, the artifact contains the checked-out revision, toolchain
versions, plan, per-pass summaries, and digests of the eight transcripts.
Raw child output stays on the runner. Repeat independently to assess
host-to-host variation before attributing a reproducible change in slope.

## Separate Linux allocator controls

Question: is the growth visible in the parent V8 heap, in anonymous memory,
in glibc's allocator counters or in the separate Go runtime? Run this on
an otherwise idle Linux host (glibc 2.33+, Node 24, Go, Python and a system
C compiler) **away from** any qualification attempt:

```sh
node --test diagnostics/rss/*.test.cjs
bash diagnostics/rss/run-allocator.sh /tmp/gonapi-memory-smoke smoke
# A new output directory; 40,000 measured Workers per arm, plus warmups.
bash diagnostics/rss/run-allocator.sh /tmp/gonapi-memory-full full
```

Dispatch the `allocator` profile, or use `[allocator-rss:full]` in the
head commit message of a diagnostic push, for this full comparison on one
hosted runner. The `allocator-smoke` profile checks just the wiring. It
exercises two rounds of four Workers per arm. The same workflow saves only
the five summaries, toolchain versions, revision and digests, not executable
binaries or raw logs.

This experiment deliberately uses two **system-compiler** builds of a
single generated basic package. Neither is the managed-Zig release artifact.
The instrumented copy adds only a memory accessor. Never load both Go
runtimes together. The script uses five serial, fresh Node processes:

1. No gonapi in the parent or Workers. The parent still loads the glibc
   measurement sidecar, so this is not the completely addon-free control.
2. Plain gonapi in the parent and Workers, require only.
3. Plain gonapi with unsettled operations at Worker termination.
4. The same pending-work case with the Go memory probe enabled.
5. The require-only case with the Go memory probe enabled.

The parent samples each round, after the same JS GC as the paired test.
The probe records glibc `mallinfo2` (arena space, used and free portions,
and mmap bytes) in all arms. In the last two arms it also calls
`runtime.ReadMemStats` and `runtime.NumGoroutine` in the addon. Go's
`HeapIdle` includes released memory; `HeapReleased` is not extra live
memory. Stack/heap, glibc, parent V8 and process RSS are neither disjoint
nor simultaneous. `ReadMemStats` can perturb the workload; compare the
plain arms before attributing a difference to Go.

`summary/*.json` reports medians and least-squares slopes for rounds 101–400
and three fixed 100-round subintervals, with units. Missing or short
intervals have null slopes rather than zero. For each arm the last measured
sample is retained, followed by 12 seconds idle plus JS GC, then a single
`malloc_trim(0)` in that disposable process. The last two observations
measure changes after quiescence and possible allocator page return.
Neither a drop nor an unchanged reading proves or rules out a leak.
The trim is never run inside measured rounds, the product, the paired
tests, or the 24-hour gate. A failed arm makes the comparison incomplete.

## Isolating class transfer from async teardown

Use `bash diagnostics/rss/run-allocator.sh /tmp/gonapi-split split` or the
hosted `allocator-split` profile (`[allocator-rss:split]` on a matching push).
This compares 14 fresh processes on a single runner, 200 rounds of 32 Workers
per arm. Each arm's prespecified slope uses rounds 101–200. A local
`split-smoke` uses two rounds of four Workers and reports no slope.

The regular generated addon is compared with a disposable build in which
only the private class-transfer token changes. The latter uses a short-lived
JavaScript object and strict identity during construction, instead of passing
the address of a C transfer to an external. Both builds must return distinct
aliases of the same counter and leave the second one usable after disposing
the first. Neither library is a release artifact.

The controls separate pending JS from native waits, completed native calls
from canceled calls, and construction alone from an alias return. They vary
the number of aliases from one to nine and change the token representation
for nine aliases, nine pending class calls or one alias mixed with eight
non-class waits. The grouping and termination assertions are the same for
both token variants. The output retains the request and class counts to
check this distinction. Alias count dependence plus reversal in the identity
variant would isolate a cost of the token path. It would not explain a
slope common to all Workers or establish a particular upstream failure.
