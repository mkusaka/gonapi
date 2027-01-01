# Native benchmark samples — 2027-01-01

Built from the exported [core revision](https://github.com/mkusaka/gonapi/commit/33e90229d35f5c32c1cb2110a09c730e344410bdc0683aac553fedd3f2b6445e) without Git metadata. Linux x64, AMD EPYC 9V74 (shared development host, nine logical CPUs visible), Node 24.24.0, Go 1.27.5 (`GOMAXPROCS=2` for both Go variants), Rust 1.101.0, napi-go 0.1.0 and napi-rs 3.18.0. System C compiler for Go. No downloads in timed runs. Other activity on the shared host and runtime GC remain measurement limitations.

| Binary | SHA-256 | Bytes |
| --- | --- | ---: |
| gonapi | `cf9b03bfb445fa03cb536b6c5cf5c419ba25a3ada49b16405a776f55d36877a7` | 1,709,616 |
| napi-go | `538f3781f81f67e496f96c3873dd5fc323c589e04be18cbc6b46624bb4d866dc` | 2,742,864 |
| napi-rs | `01f8d7cc2c0d625e91e1904faaa9fe01f4c12f96a96c2c80216c40333922de69` | 1,182,952 |

## Synchronous operations

Five independent runs per mode, each case nine timed batches. Each number is the median of the per-process batch medians (nanoseconds per call). Interleaved processes load all three libraries; isolated processes load only one and rotate process order. Lower is better. Differences between modes are material, especially for buffer allocations and large workloads. They should not be read as a stable ranking across machines.

| Operation | Interleaved gonapi | napi-go | napi-rs | Isolated gonapi | napi-go | napi-rs |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| noop | 132 | 156 | 61 | 112 | 278 | 130 |
| add | 176 | 218 | 157 | 212 | 269 | 175 |
| echo16 | 219 | 287 | 270 | 272 | 592 | 334 |
| echo1024 | 1,396 | 2,003 | 1,115 | 1,008 | 2,376 | 761 |
| echo65536 | 52,274 | 78,787 | 43,030 | 63,563 | 81,571 | 50,760 |
| copyBytes | 77,539 | 48,002 | 45,315 | 76,251 | 71,933 | 105,440 |
| copyView | 11,573 | 36,365 | 33,732 | 18,435 | 15,344 | 84,287 |
| read | 1,507 | 3,195 | 1,021 | 1,156 | 2,785 | 846 |
| makeUser | 1,368 | 3,528 | 1,071 | 2,200 | 3,451 | 986 |
| readMany64 | 66,105 | 148,304 | 58,523 | 79,271 | 170,134 | 68,986 |
| makeMany64 | 115,424 | 278,821 | 98,020 | 74,233 | 236,496 | 76,618 |
| readMany1024 | 940,643 | 2,340,850 | 944,533 | 1,538,989 | 2,035,441 | 1,514,512 |
| makeMany1024 | 1,387,966 | 3,483,793 | 1,255,257 | 1,434,772 | 3,877,788 | 1,669,631 |
| xor65536 | 77,641 | 100,671 | 29,775 | 36,410 | 160,073 | 196,017 |
| xor1048576 | 1,083,076 | 1,413,081 | 216,375 | 1,046,729 | 817,536 | 3,905,633 |
| xorInPlace65536 | 5,029 | 3,100 | 2,809 | 2,456 | 1,675 | 1,377 |
| xorInPlace1048576 | 78,900 | 39,595 | 36,057 | 52,456 | 34,129 | 18,485 |

Gonapi had lower medians than napi-go in 14/17 interleaved and 12/17 isolated cases; against napi-rs, 3/17 and 8/17 respectively. The record conversions consistently favor gonapi over napi-go. Rust has a smaller native binary and is usually faster for simple scalar calls; neither buffer allocation nor in-place application arithmetic shows universal gonapi dominance. The XOR case includes the application algorithm and memory ownership, not just boundary overhead.

## Async and startup

Five isolated process runs per implementation (seven timed throughput batches and 128 event-loop probes per process); nine cold subprocess load samples. Median across processes. For event-loop latency the value is the median of each process’s p95; it is not the p95 of pooled samples.

| Metric | gonapi | napi-go | napi-rs |
| --- | ---: | ---: | ---: |
| Async 1 in flight (ns/call) | 51,493 | 52,718 | 58,107 |
| Async 64 in flight (ns/call) | 5,044 | 4,534 | 9,029 |
| setImmediate p95, 64 in flight (ns) | 526,121 | 274,873 | 817,639 |
| Ready after load and first call (ms) | 4.868 | 6.643 | 2.717 |
| RSS growth after load, first call and GC (bytes) | 3,104,768 | 4,362,240 | 1,323,008 |

The asynchronous arithmetic operations and outputs match, but the Go and Tokio schedulers have different defaults and cancellation contracts. The startup comparison includes the generated loader for gonapi and binary loads for both baselines. No single metric establishes end-to-end application throughput.

## Raw data

- [Interleaved JSONL](interleaved.jsonl)
- [Isolated JSONL](isolated.jsonl)
- [Async JSONL](async.jsonl)
- [Startup JSONL](startup.jsonl)

The rows contain only benchmark metadata and numeric measurements. Use `node benchmarks/report.cjs < benchmarks/results/2027-01-01/interleaved.jsonl` or the isolated file to reproduce the synchronous summaries. See the [fixture instructions](../../napi-rs/README.md). These are exact measurements of the core revision above, not the final release-candidate qualification. Do not use them as portable performance guarantees.
