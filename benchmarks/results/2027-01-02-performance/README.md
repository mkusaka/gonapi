# Repeated native benchmark samples — 2027-01-02

A dedicated [GitHub-hosted runner](https://github.com/mkusaka/gonapi/actions/runs/53274517400/job/164982710165) completed the serial benchmark job successfully. The measured source is [825d9444](https://github.com/mkusaka/gonapi/commit/825d94444b3680fc002dc37257a76dc842f07148c97e69f396d0cde7174be9a4), with the class-transfer fix. The [measurement revision](https://github.com/mkusaka/gonapi/commit/cdd98fd1edf27dc80923e8ddb09f1903775f3fcf9fa94b46b73ad193776af7e9) adds only a dedicated workflow and two diagnostic scripts.

All three implementations use the same Linux x64 AMD EPYC 7763 runner (four logical CPUs and four in the current affinity mask), Node 24.24.0, Go 1.27.5, Rust 1.101.0, napi-go 0.1.0, napi-rs 3.18.0, GCC 13.3.0, glibc 2.39, and GOMAXPROCS=2 for both Go implementations. Fixtures, dependency locks and timing scripts are byte-identical to the [preceding 33e9022 comparison](../2027-01-01/README.md). Builds, installs and correctness checks completed before timing; there were no concurrent jobs in the benchmark workflow. This uses the system C compiler for comparison with the previous procedure, not the managed-Zig release candidate's exact native bytes.

| Native binary | SHA-256 | Bytes |
| --- | --- | ---: |
| gonapi | `dd1b5acfc3278d53bdc3942a2b727534488b574c9ae2c959838e4e251f3540ea` | 1,717,824 |
| napi-go | `fc0e2e495ab2399031e3f07860b828acb0f172e784cf2b4cc16a838a7967da8e` | 2,755,392 |
| napi-rs | `e6da711bc8711782fee93884a1258921937901568bbda0de5778858610a5f427` | 1,182,144 |

## Synchronous calls

Nine fresh interleaved processes and nine ordered sets of fresh isolated processes (one runtime per process). Each of 17 operation cases retains the original operation count, three untimed batches and nine timed batches, with matched observable outputs and ownership checked before timing. There are 20,021,742 timed calls across all three implementations per mode, 40,043,484 across both modes (not counting warmup and preflight). Each number is a median of per-process batch medians, ns/call; lower is better.

| Operation | Interleaved gonapi | napi-go | napi-rs | Isolated gonapi | napi-go | napi-rs |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| noop | 94 | 112 | 52 | 94 | 113 | 54 |
| add | 132 | 155 | 124 | 124 | 152 | 116 |
| echo16 | 167 | 223 | 172 | 166 | 235 | 169 |
| echo1024 | 571 | 996 | 528 | 562 | 1,071 | 496 |
| echo65536 | 18,744 | 27,110 | 18,832 | 18,255 | 28,108 | 20,007 |
| copyBytes | 14,384 | 16,060 | 33,589 | 38,856 | 38,328 | 33,290 |
| copyView | 6,491 | 6,972 | 29,273 | 6,117 | 6,355 | 33,176 |
| read | 838 | 1,997 | 878 | 799 | 1,939 | 830 |
| makeUser | 888 | 2,481 | 839 | 890 | 2,455 | 870 |
| readMany64 | 44,644 | 112,400 | 46,351 | 43,685 | 108,822 | 46,160 |
| makeMany64 | 53,437 | 144,480 | 51,811 | 52,029 | 144,479 | 52,201 |
| readMany1024 | 729,311 | 1,793,880 | 774,559 | 701,375 | 1,732,829 | 773,136 |
| makeMany1024 | 852,911 | 2,317,316 | 837,017 | 835,031 | 2,295,042 | 845,316 |
| xor65536 | 15,507 | 14,850 | 8,163 | 14,877 | 12,977 | 34,333 |
| xor1048576 | 256,297 | 562,447 | 107,252 | 236,221 | 219,882 | 478,725 |
| xorInPlace65536 | 2,927 | 2,478 | 1,860 | 2,900 | 2,102 | 1,950 |
| xorInPlace1048576 | 44,321 | 29,372 | 24,468 | 44,649 | 31,017 | 25,988 |

Gonapi had a lower median than napi-go in **14/17** interleaved cases and **12/17** isolated cases; against napi-rs, **7/17** and **10/17**, respectively. For all six single/bulk record input/output cases, gonapi beat napi-go in all nine process comparisons in both modes (ratios of medians ~2.38–2.79). Several comparisons with napi-rs are close to parity; the mode-dependent result for owned bytes and XOR makes a broad ranking unjustified. The in-place 64 KiB and 1 MiB XOR cases favored both baselines in every paired process. Those include application arithmetic, not only binding overhead. The shape of the comparison varies from the previous EPYC 9V74 shared-host measurements; don't treat a cross-host change in ns/call as an implementation speedup.

## Async and startup

Nine independent isolated async processes per implementation, seven timed batches of 1,024 results per width and 128 separate event-loop probes per width (0, 1, 64). This gives 387,072 timed fulfilled async arithmetic results and 10,368 event-loop probes across the three implementations, excluding warmup. Each value is a median of per-process medians (or a median of per-process percentiles), not a pooled percentile. Startup runs nine fresh subprocesses per implementation, including first invocation and JS GC for the RSS observation.

| Metric | gonapi | napi-go | napi-rs |
| --- | ---: | ---: | ---: |
| Async, 1 in flight (ns/call) | 27,697 | 25,870 | 32,656 |
| Async, 64 in flight (ns/call) | 3,116 | 2,574 | 5,400 |
| setImmediate p95, no pending work (ns) | 11,242 | 10,179 | 53,030 |
| setImmediate p95, 1 in flight (ns) | 26,750 | 26,570 | 84,389 |
| setImmediate p95, 64 in flight (ns) | 279,014 | 133,110 | 342,387 |
| Ready after load and first call (ms) | 2.797 | 2.442 | 0.993 |
| RSS growth after load, first call and GC (bytes) | 5,500,928 | 5,902,336 | 3,256,320 |

For these widths, gonapi's async per-call median was lower than napi-rs and higher than napi-go. The event-loop service p95 followed the same direction. Startup was slower than both baselines, with a smaller native binary and sampled RSS growth than napi-go but not napi-rs. Go/Tokio runtimes and loader/transfer strategies differ; these cases check matched results but do not establish equal scheduler or allocator semantics.

## Runner load

Before and after each measurement phase, record aggregate Linux CPU ticks, load averages, and CPU pressure; these observations don't interrupt timed loops. Extra five-second quiet intervals after all builds and after all timing showed 99.40% and 99.55% idle CPU ticks; observed steal was zero in every interval. During timing the machine-wide percentages also include the benchmark's own work:

| Phase | Interval seconds | CPU busy excluding steal (%, range) | CPU PSI some (%, range) |
| --- | ---: | ---: | ---: |
| Pre idle | 5.03 | 0.55 | 0.05 |
| Interleaved | 29.98 | 27.42–44.13 | 0.35–0.92 |
| Isolated | 30.20 | 27.56 | 0.39 |
| Async | 9.21 | 30.58 | 3.99 |
| Startup | 2.76 | 16.96 | 1.70 |
| Post idle | 5.03 | 0.45 | 0.03 |

The quiet intervals and low synchronous CPU pressure support that this run did not exhibit sustained CPU saturation; they cannot prove zero co-tenant interference, per-operation noise or stable CPU frequency. CPU PSI some was higher (about 3.99%) in the async phase. Report all nine runs, not a selected quiet subset.

## Evidence and recheck

- [Artifact 18456299291](https://github.com/mkusaka/gonapi/actions/runs/53274517400/artifacts/18456299291), time-limited, ZIP SHA-256 49888a177037770435360e5e456a3bb5355b3edbbae7f6ef5fafc3bbf8e27f93.
- [Metadata](metadata.json), [machine load](host-load.jsonl), [interleaved](interleaved.jsonl), [isolated](isolated.jsonl), [async](async.jsonl), [startup](startup.jsonl): exact exported files. [Checksum manifest](sha256.txt) covers all eight files (including the two generated summary tables).
- Checked the independent ZIP digest, CRCs, all manifest entries, 13 source fixture and dependency-lock hashes, required counts, individual batch medians and summary medians, sample order and load-counter deltas. The reported binary hashes are build-side measurements; binary files were not exported.
- Reproduce the measurements via the pinned [diagnostic script](https://github.com/mkusaka/gonapi/blob/cdd98fd1edf27dc80923e8ddb09f1903775f3fcf9fa94b46b73ad193776af7e9/benchmarks/repeat-hosted.sh), on an idle host with the pinned toolchain. The branch root is the measurement revision, not main. Recompute synchronous summaries from the stored data with the existing report.cjs script. Recheck archive or directory using the accompanying reader.

~~~sh
cd benchmarks/results/2027-01-02-performance
sha256sum -c sha256.txt
python3 -B verify_benchmark.py . --source-repo ../../..
~~~

This is a repeatable comparison for the fixed source and workloads, not a production performance SLA or a profiling report. It awards no part of the 24-hour qualification gate.
