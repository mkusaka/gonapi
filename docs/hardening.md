# Production-readiness implementation plan

The native preview at `1855e0d` has completed P0 through P6, with a passing
[host matrix](https://github.com/mkusaka/gonapi/actions/runs/52873531190).
P7 and P8 remain open. The maintainer expanded the remaining scope to include
developer experience, reuse of ordinary Go packages, and matched measurements
against napi-go and napi-rs. The release preparation must finish without
tagging or publishing.

## Work streams

| Stream | First implementation pass | Acceptance |
| --- | --- | --- |
| Developer workflow | Complete npm-ready scaffold, diagnostics, configuration discovery, workspace/test/watch controls | New and existing projects build and test with a managed compiler, including offline and paths with spaces. Verify failure diagnostics and explicit configuration. |
| Typed API | Named scalar/container types, external records, tuple results, precise declarations, time conversions, actionable errors | Strict declaration tests and real calls exercise each supported conversion, including invalid inputs and ownership. Handle cancellation, class lifetime and optional callback/event/stream adapters with explicit contracts. |
| Performance | Matched Rust and Go fixtures, batched data, async scheduling, build and startup measurements | Check identical results and independent output storage, separate borrowed and owned inputs, collect repeated samples with exact versions and host conditions. Analyze allocations, tails, runtime memory and size before tuning. |
| Distribution and verification | Parallel target builds, npm metadata and archives, cross-built binary tests on actual hosts, release rehearsal | Test the same managed artifacts at the destination and compare independently generated release archives, licenses and checksums. Retain evidence and verify the final candidate. |

Keep the [generated C wrapper](wrapper.md) unless measurements and correctness
support a different design. The build toolchain is managed for developers;
npm consumers need only a compatible Node runtime. WebAssembly is excluded.
Avoid adding generic reflection or serialization to the hot path. Review
the shared IR, generated C/Go codec boundaries and ownership when the broad
pass is complete before tuning individual cases.

## Completion criteria

- Complete each stream, including failure-path tests, and review the
  architecture again against maintainability, speed and safe ownership.
- Repeat the pinned CI matrix, Gobra checks, mutation runner, fuzz targets and
  property tests. Maintain an explicit scope for proofs; Go contracts alone
  cannot establish C/V8 memory safety.
- Compare actual gonapi, napi-go and napi-rs add-ons on the same host. Inspect
  repeated equivalent operations and representative workloads. Document any
  case that is slower or has different semantics.
- Run the [continuous qualification](../verification/qualification.md) for
  the exact final candidate. Require a single process for at least 24 hours,
  the workload and RSS limits, a complete transcript and a successful exit.
  Never combine partial attempts.
- Prepare and verify reproducible release archives, support documentation,
  compatibility, license inventories and rollback instructions. Run the
  candidate checks before any stable-release decision. Publication is deferred.

Keep unresolved findings and measurement limitations visible. Passing short
stress profiles or host-built packages alone does not close the remaining
gates.

## Architecture review after the implementation pass

The binding boundary remains a generated, typed ABI. The Go compiler resolves
ordinary named types and concrete external records; it does not need to
instrument the imported application package. Use adapters for interface and
resource contracts instead of reflecting arbitrary objects across the boundary.
Input and output declarations are separate where JavaScript omission and Go
zero values differ. Errors use stable codes in addition to messages.

Four areas required a second pass:

| Area | Decision after review | Main safety and usability evidence |
| --- | --- | --- |
| Lifetime | Shared Go instance identity with independent JS handles, explicit disposal and retained in-flight references | Alias/dispose, reentry, GC and terminating Worker tests; busy locks avoid blocking the Node thread |
| Schedulers | Per-environment bounded admission, optional concurrency and input-byte budgets, cancellable pulls | Reject invalid async calls through their Promise, expose queue stats, test saturation and recovery; retain the separate resolver ownership model |
| Reentry | Only direct synchronous typed JS callbacks; explicit scope and owning-thread checks | Reject retained/off-thread use, snapshot data before any JS reentry, preserve thrown JavaScript exceptions |
| Build output | Cache opt-in and sealed with a native digest; do not reuse release evidence | Include transitive compile IDs, module/workspace metadata, generated sources, CLI/toolchain identity; recheck after linking, test link-only module changes and exclude receipt from npm |

The expanded stream/event boundary uses a bounded Go queue and cancellable
pull operations. It deliberately does not launch a hidden Go producer or
retain a JavaScript callback from a worker goroutine. The JS async-iterator
adapter manages cancellation and disposal. Applications remain responsible
for cancellation of their own I/O and goroutines.

The performance review kept grouped overflow allocations and lossless
immutable string reuse. It rejected a separate scalar ABI and speculative
overflow-tail string reads because repeated measurements did not establish
their benefit. The [benchmark report](../benchmarks/README.md) records
these outcomes as well as workloads that favor Rust. Do not remove checks,
snapshot ownership or exception preservation to optimize an isolated score.

The first integration snapshot of the class, queue, and scoped callback
changes passed the local Go tests, basic/advanced JS suites, Promise tests
and ten full lifecycle rounds. It recorded 10 million synchronous results,
one million promises and 1,000 Worker terminations in 80.513 seconds, with
42.27 MiB peak sampled RSS growth. This is a development count profile, not
continuous qualification for the final candidate. The release rehearsal
must rebuild with the cache disabled and validate the exact resulting archives
on each destination host.

The usability pass also exercised a clean project with a scoped npm name,
independent Go module name, non-ASCII characters and spaces in its directory,
managed Zig with no system C compiler on PATH, and offline dependency caches.
It verified Go and JavaScript tests, TypeScript checking, link diagnostics,
the package allowlist and preservation of user-owned files. A missing toolchain
still needs a download or prefetch; the developer, unlike the npm consumer,
needs Go and a compatible native linker.

An expanded cross-build exposed an SDK limitation: the advanced Go fixture
imports packages that rely on Apple's resolver library. The managed Zig
Darwin stubs do not include it. Do not change the Go DNS implementation to
make a link pass. The release procedure independently builds that fixture
on macOS using the system SDK, assembles it with Linux/Windows archives
after checking the shared loader and declaration surfaces, and verifies
the transferred packages on actual destination hosts. The simple basic
fixture can still cross-build all four targets with managed Zig.
