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
