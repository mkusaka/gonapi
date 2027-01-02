# Bare Workers: what falls after idle and what persists

**With no addon loaded**, about 25 MiB of resident memory was released
after eight idle seconds. Another component grew inside a fixed amount of
virtual space and did not shrink during 20 idle seconds. These are different
effects. Neither is duration credit or a measurement of gonapi's class fix.

[Run 53220159621](https://github.com/mkusaka/gonapi/actions/runs/53220159621/job/164808604078)
at [825d9444](https://github.com/mkusaka/gonapi/commit/825d94444b3680fc002dc37257a76dc842f07148c97e69f396d0cde7174be9a4):
Ubuntu 24.04 Linux x64, glibc 2.39, Node 24.24.0, V8 13.6.233.17-node.66.
The [diagnostic](../../../diagnostics/rss/worker-smaps.md) terminated
two warmup and 40,000 measured Workers in groups of four. The work took
370.045 s. There was a parent GC per round, but no explicit GC or trim in
the idle window. Reading memory maps itself affects the measurement.

## Work phase

Ordinary least-squares slopes in **bytes per Worker**. Use the 30 samples
at rounds 110, 120, …, 400, or ten samples per subinterval. The early
subinterval is quite different from the next two; don't extrapolate the
whole-run slope. V8 statistics cover the parent isolate only.

| Metric / disjoint mapping group | All 30 | R110–200 | R210–300 | R310–400 |
|---|---:|---:|---:|---:|
| Process RSS | 1,109.35 | 2,772.27 | 537.17 | 490.55 |
| smaps Anonymous / Private Dirty | 1,109.33 | 2,762.29 | 533.85 | 507.18 |
| Total virtual Size | 609.06 | 2,114.11 | 87.63 | -49.85 |
| Anonymous `rw-p` RSS, 64–256 KiB | 701.43 | 2,104.28 | 25.79 | 133.93 |
| Anonymous `rw-p` RSS, 256 KiB–1 MiB | 332.11 | 387.26 | 389.94 | 318.17 |
| Anonymous `rw-p` RSS, 1–4 MiB | 59.75 | 256.71 | 38.16 | 84.73 |
| Anonymous `rw-p` RSS, ≤64 KiB | 11.43 | 17.48 | -0.40 | 0.40 |
| Parent V8 physical bytes (overlapping metric) | 199.89 | 396.92 | 34.73 | 2.41 |

A second **overlapping** classification groups adjacent private anonymous
mappings with alternating writable and inaccessible permissions. Four
spans above 64 MiB contributed a combined 832 MiB at every sample in the
fitted interval. There is no individual allocation identity in these logs.

| In this category | R110 (MiB) | R400 (MiB) | R110–400 (B/Worker) | Three ten-point slopes (B/Worker) |
|---|---:|---:|---:|---|
| Combined Size | 832.000 | 832.000 | 0.00 | 0 / 0 / 0 |
| `rw-p` Size | 83.102 | 96.047 | +470.55 | +499.39 / +457.49 / +449.22 |
| `---p` Size | 748.852 | 735.906 | -470.55 | -499.39 / -457.49 / -449.22 |
| `rw-p` RSS | 12.828 | 28.336 | +501.56 | +683.98 / +487.37 / +533.94 |

Writable size increased at the expense of inaccessible space. Of 29
changes between samples, 25 were multiples of 64 KiB.

## Idle phase

Changes in **MiB** from the final work sample. Ordinary runtime tasks and
GC can still run while the application is idle.

| Actual idle (s) | Process RSS | Total virtual Size | 64–256 KiB anonymous `rw-p` RSS | Large alternating span `rw-p` RSS | Parent V8 physical |
|---:|---:|---:|---:|---:|---:|
| 0.000 | 0 | 0 | 0 | 0 | 0 |
| 2.000 | +0.875 | +1.250 | 0 | 0 | +0.348 |
| 5.999 | +0.906 | +1.250 | 0 | 0 | +3.547 |
| 7.999 | -23.703 | -25.652 | -24.961 | +0.164 | +4.879 |
| 10.001 | -23.453 | -25.379 | -24.961 | +0.164 | +9.828 |
| 12.001 | -23.750 | -25.723 | -24.961 | +0.164 | +13.176 |
| 20.007 | -23.500 | -25.449 | -24.961 | +0.164 | +13.449 |

At about eight seconds the anonymous 64–256 KiB writable group lost 109
mappings and exactly 109 × 256 KiB of virtual size. This fits V8's
[delayed release of regular pages](https://github.com/nodejs/node/blob/v24.24.0/deps/v8/src/heap/page-pool.cc#L43-L74).
The large mixed-permission group had **not** fallen by 20 seconds.

## Why compare Node versions?

[V8 fixed a per-isolate builtin dispatch handle leak](https://github.com/v8/v8/commit/188ccbc3fc5c562612fe50f102cc902be38bc159).
Node 24.24.0 normally builds Linux x64 with
[leaptiering enabled](https://github.com/nodejs/node/blob/v24.24.0/tools/v8_gypfiles/features.gypi#L91-L95)
and [static roots disabled](https://github.com/nodejs/node/blob/v24.24.0/tools/v8_gypfiles/features.gypi#L158-L167),
which selects [non-static dispatch handles](https://github.com/nodejs/node/blob/v24.24.0/deps/v8/src/common/globals.h#L138-L151).
In Node 24.24.0's [non-static path](https://github.com/nodejs/node/blob/v24.24.0/deps/v8/src/execution/isolate.cc#L7794-L7839),
the builtin handles are allocated in a [shared read-only heap's space](https://github.com/nodejs/node/blob/v24.24.0/deps/v8/src/heap/read-only-heap.cc#L45-L69).
[Ordinary isolate teardown](https://github.com/nodejs/node/blob/v24.24.0/deps/v8/src/execution/isolate.cc#L4797-L4803)
instead frees the isolate's own dispatch space. The
[28 builtins](https://github.com/nodejs/node/blob/v24.24.0/deps/v8/src/roots/roots.h#L266-L314)
times [16 bytes per entry](https://github.com/nodejs/node/blob/v24.24.0/deps/v8/src/common/globals.h#L561-L571)
predict **448 bytes per new isolate** before segment rounding. The late
writable-size slopes above are close. [Node 26.15.1's non-static path](https://github.com/nodejs/node/blob/v26.15.1/deps/v8/src/execution/isolate.cc#L8172-L8192)
uses the ordinary per-isolate space. Version 22.24.0 predates this initializer.

This is a source-level explanation to test, not direct ownership evidence
for any anonymous mapping. A [separate comparison](../../../diagnostics/rss/README.md#runtime-reservations)
tracks a more specific 256 MiB reservation pattern on the same host
across the three Node versions. A difference between versions alone is
not a single-patch experiment.

## Evidence

[Artifact 18434447805](https://github.com/mkusaka/gonapi/actions/runs/53220159621/artifacts/18434447805):
ZIP SHA-256 `5500f25a3c5d5f10cb024a0935c1e2b3a4a9dec6bcdfeb17ded09b6f44e3109e`;
aggregate JSONL SHA-256 `23b27837d2a25c0c4352b36949e7a9da3ac825e299dac47744b3ec6f898f598b`.
Verified 51 records, all expected round and idle samples, totals and
category sums. Fit `workers` against each byte counter. Missing complete
mapping groups count as zero; unavailable optional fields remain unknown.
