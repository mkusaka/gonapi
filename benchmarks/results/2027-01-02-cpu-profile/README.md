# Native boundary CPU diagnostic — 2027-01-02

[Diagnostic run](https://github.com/mkusaka/gonapi/actions/runs/53280912072/job/165003188723) completed successfully. The [diagnostic branch revision](https://github.com/mkusaka/gonapi/commit/d55791719de71645e1c417aace35363fa6777829b7d75386df2d93b2f2133d14) is based on [825d9444](https://github.com/mkusaka/gonapi/commit/825d94444b3680fc002dc37257a76dc842f07148c97e69f396d0cde7174be9a4), and adds only test files and a dedicated workflow. Linux x64, AMD EPYC 7763 (four visible logical CPUs), Node v24.24.0, Go 1.27.5, Rust 1.101.0, GCC 13.3.0, GOMAXPROCS=2. Serial fresh processes on one hosted runner, no parallel benchmark jobs.

This follows up the [same-source repeated benchmark](../2027-01-02-performance/README.md): 1 MiB in-place XOR favored both baselines, and no-op favored napi-rs. Distinguish the original release-mode **system builds** from the symbol-retaining test-only Go libraries. The latter add profiling exports and a few timing/alignment probes to the fixture on the disposable runner, and retain debugging symbols. Both explicitly use the same original application xor function, including the 4 KiB mask and crypto/subtle.XORBytes loop. A symbol-retaining test build can have a different binary layout, even without intentionally changing optimization flags.

| Binary | Bytes | SHA-256 |
| --- | ---: | --- |
| gonapi | 1,717,824 | `dd1b5acfc3278d53bdc3942a2b727534488b574c9ae2c959838e4e251f3540ea` |
| napi-go | 2,755,392 | `37aa301c6bb12c1406691f2e790e5969760276ccaa9310b5a17830a3e4d7e554` |
| napi-rs | 1,182,144 | `e6da711bc8711782fee93884a1258921937901568bbda0de5778858610a5f427` |
| gonapi-probe | 3,375,720 | `acbe8a23b29949fe83ff6e40abc2ac881f18e1e3f4db4af79d4e45273da21203` |
| napi-go-probe | 4,402,656 | `cc2d182a194d23616ecd8220670e89f2f4a4da244a74cd43642bef985fad9717` |

## Controlled timing: the build-dependent reversal

Before activating any profiler, five separate processes per implementation (25 processes in total) rotated their execution order. Each case discarded three warmup batches and kept nine timed batches. Unlike the primary benchmark's operation counts, this focused diagnostic uses 500,000 calls per no-op or borrow-only batch and 256 per 1 MiB XOR batch (8 calls × 33 transforms for the repeated control). Identical counts for every participant in each case. Preflight checks output, mutation parity and whole-buffer content; no profile is active during these measurements. Numbers below are medians of process medians.

| Build | No-op (ns) | 1 MiB XOR (µs/transform) | XOR process median range (µs) |
| --- | ---: | ---: | ---: |
| gonapi | 83.5 | 44.958 | 44.788–45.072 |
| napi-go | 103.9 | 28.778 | 28.607–28.950 |
| napi-rs | 41.5 | 21.949 | 21.669–22.025 |
| gonapi-probe | 89.3 | 28.493 | 28.207–28.513 |
| napi-go-probe | 103.5 | 45.594 | 45.059–45.692 |

**The Go ranking reverses** when the diagnostic exports and debugging symbols are added: the faster original napi-go build becomes the slower diagnostic build, despite the same original application xor implementation. This is not a measured production improvement. Neither the test-only APIs nor the diagnostic build options should be adopted as an optimization based on this reversal.

The borrowed-no-op control accepts a borrowed Buffer without transforming it. Its flat latency from an empty buffer to a 1 MiB buffer is evidence against a full 1 MiB copy in these diagnostic entry paths. The inside-Go timer measures only the same xor function through a new probe returning elapsed nanoseconds; the outside measurement includes that return conversion and timer overhead. The difference is not an exact original void-call FFI cost.

| Diagnostic build | Borrow empty (ns) | Borrow 1 MiB (ns) | Timed XOR outside (µs) | Timed XOR inside (µs) | Paired residual (µs) |
| --- | ---: | ---: | ---: | ---: | ---: |
| gonapi-probe | 125.0 | 123.7 | 28.318 | 27.859 | 0.473 |
| napi-go-probe | 303.8 | 303.6 | 45.394 | 44.476 | 0.950 |

Next select each of four common 64-byte cache-line offsets for the JS Buffer, verify the offset without recording the address, and compare single transforms, the inside timer and 33 transforms in one boundary call. The repeated control performs all 33 transforms and changes the buffer on each odd-count call. Times are µs/transform in the two diagnostic builds.

| Buffer offset | Gonapi single | napi-go single | Gonapi inner | napi-go inner | Gonapi 33/call | napi-go 33/call |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 0 | 28.266 | 45.253 | 27.833 | 44.489 | 27.860 | 44.507 |
| 16 | 28.031 | 45.376 | 27.749 | 44.696 | 27.615 | 44.575 |
| 32 | 27.918 | 45.489 | 27.661 | 44.679 | 27.728 | 44.564 |
| 48 | 28.267 | 45.202 | 27.823 | 44.518 | 27.859 | 44.580 |

The ~16–17 µs separation persists inside Go, with matched input alignment and amortized FFI. The controlled data therefore do **not** support explaining the large-buffer difference by a fixed per-call bridge cost or just the Buffer's cache-line alignment. They do not measure mask alignment, instruction placement, IPC or microarchitecture events. The original release-mode timing is the first table; the inner-timer contrast comes from different diagnostic binaries.

## Go CPU sampling (diagnostic binaries)

[Go's CPU profiler documentation](https://pkg.go.dev/runtime/pprof#StartCPUProfile) describes the SIGPROF handling needed in a C-shared, non-Go-host process. The test-only Go exports install that signal notification for the isolated profiling process, and stop it at the end. They are never present in the ordinary candidate or used simultaneously with the Node profiler. Build with symbols and decode the raw pprof locally against that binary. Each sampler process runs either 20 million no-ops or 80,000 transforms of 1 MiB after warmup. The raw pprof data are not published.

| Profile | Count-weighted Go samples | Top sampled leaf | Leaf share | Other/unresolved leaves |
| --- | ---: | --- | ---: | ---: |
| gonapi-probe-noop | 167 | `other-or-unresolved` | 43.7% | 73 |
| gonapi-probe-xor | 218 | `crypto/internal/fips140/subtle.xorBytes` | 91.7% | 4 |
| napi-go-probe-noop | 201 | `other-or-unresolved` | 33.3% | 67 |
| napi-go-probe-xor | 369 | `crypto/internal/fips140/subtle.xorBytes` | 93.0% | 6 |

The XOR profiles resolve the same function on both Go variants: 200/218 (91.7%) and 343/369 (93.0%) leaves are crypto/internal/fips140/subtle.xorBytes. Go 1.27.5's [amd64 assembler](https://github.com/golang/go/blob/go1.27.5/src/crypto/internal/fips140/subtle/xor_amd64.s) implements a 16-byte SIMD loop with loads from the input and XOR mask. The diagnostic profiles make the application arithmetic the observed hotspot, not the binding itself. They cannot explain why machine-code placement or data layout differs between these builds.

For no-op the gonapi profile has 20 runtime.cgocallbackg, 17 runtime.reentersyscall, 12 runtime.exitsyscall and 10 runtime.cgocallback leaves among 167 samples. The napi-go profile has 37 napi.dispatchTyped leaves among 201, plus runtime callback and syscall transitions. Unresolved or external leaves are substantial (73 and 67 respectively). Go sampling does not provide a complete causal accounting of C/Node time, and the cumulative stack counts overlap. The cheap no-op exposes process/boundary costs; the XOR case is dominated by application arithmetic.

## Node CPU sampling and native sampling limit

Six separate processes run [Node's inspector profiler](https://nodejs.org/api/inspector.html), on the original system-compiler release binaries after warmup, rather than with Go's SIGPROF takeover. The same 20 million or 80,000 operations are completed, with 1,000 µs sampling interval. The profile retains only fixed-name leaf categories and sample counts: no source URL, script path, address or raw stack.

| Workload | gonapi samples | napi-go samples | napi-rs samples |
| --- | ---: | ---: | ---: |
| noop | 1,743 | 2,050 | 916 |
| xor | 3,427 | 2,192 | 1,667 |

Most XOR samples in gonapi and napi-rs are unresolved by the JS profiler. For napi-go the V8 leaf is labeled xorInPlace even during the no-op workload, confirming that profiler display names of shared native callbacks do not establish which native operation executed. These are JS-isolate-visible profiles, not a C/Go/JS partition or an attribution of launch overhead.

The optional user-only process-scoped Linux perf preflight could not be used; the result says perf-unavailable-or-not-permitted, and there are no native perf samples. No permissions, sysctls or system-wide recordings were attempted. As a result no exact C/Node/Go boundary cost decomposition or native flamegraph has been established.

## Next controlled question

The build-dependent reversal is a real reproducible observation in this one same-host test, not an optimization claim. A narrow follow-up can separate retaining symbols from adding probe exports, inspect the XOR loop's relative alignment and instruction bytes, and measure mask placement separately from input alignment. A true same-source build with only the observed placement variable changed and independently repeated workloads would be stronger causal evidence. No change to production code follows from this experiment alone.

## Evidence and recheck

- [Artifact 18460851252](https://github.com/mkusaka/gonapi/actions/runs/53280912072/artifacts/18460851252) (expires), ZIP SHA-256 e6dd93d3002d4ced6148f92e039d4a856a01ed3a9094f903b936d70983483e3c.
- [Measurement data](measurements.jsonl), [Go workload](go-work.jsonl), [Go sample counts](go-profiles.jsonl), [Node sample counts](node-profiles.jsonl), [native availability](native-profiles.jsonl) and [build metadata](metadata.json) are the exact exported, sanitized measurements. The ZIP, all seven entries, six checksums, process counts/ordering, case schemas and nonzero sampler counts were checked. The raw private profiles were decoded on the runner, not independently re-symbolized from exported raw profile addresses.
- Use the [pinned diagnostic script](https://github.com/mkusaka/gonapi/blob/d55791719de71645e1c417aace35363fa6777829b7d75386df2d93b2f2133d14/benchmarks/profile/run.sh) only on a separate disposable Linux runner with the pinned toolchain, not on a qualifying or running host. The accompanying reader recomputes the reported counts and medians.

~~~sh
cd benchmarks/results/2027-01-02-cpu-profile
sha256sum -c sha256.txt
python3 -B verify_profile.py .
~~~

Neither the profile artifacts nor the unprofiled diagnostic timing contributes to the 24-hour qualification result. The exact managed-Zig release binary was not profiled.
