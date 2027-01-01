# Worker teardown: outstanding native resources

Run `python3 -B verification/lifecycle_probe.py --workers 12` from a clean
checkout with the repository's Go toolchain, a working host C compiler and
Node.js. It generates the **basic** wrapper into a new temporary directory,
instruments that copy and builds a separate host addon. The test removes the
temporary directory on completion and doesn't use or modify `dist/addon.node`.

Each Worker starts eight waits and one class method on an aliased instance.
The parent observes nine additional live jobs and one additional registered
instance **before** termination. All five process-wide counters must rise, the
Worker must exit by termination with none of those nine Promises settled, and
the counters must return to the main isolate's baseline. Alternating Workers
dispose the two JS class wrappers explicitly or leave them reachable until
shutdown. The parent makes another successful async call at the end, polls
for the same baseline and reports the matching sample. Polling is bounded by
a 30-second deadline; a final async call that doesn't settle also times out.
Run `node --test verification/lifecycle_probe.test.cjs` for the small
dependency-free polling-logic checks.

| Counter | What the diagnostic measures |
| --- | --- |
| `probeCBlocks` | Successful `malloc`/`calloc` calls minus non-null frees in the basic wrapper's generated C and frame arena |
| `probeReferences` | Successful explicit Node-API reference creations minus successful deletes |
| `probeHandles` | Go runtime/cgo handles created by the generated dispatcher/class paths minus deletes |
| `probeJobs` | Entries in the generated process-wide Go cancellation registry |
| `probeInstances` | Distinct Go instances in the generated class registry, not the JS wrapper count |

Positive controls catch e.g. a Worker loading a second copy of the addon
instead of exercising the counters read by the parent. Treat a build failure
after wrapper changes as a stale probe, not a detected leak or a pass.

These are object counts, not retained bytes or a census of Node/V8, Go's
allocator, thread stacks, user code or libc. The counters are sampled in
sequence, not as one atomic snapshot. Equal totals do not prove that every
individual allocation was returned. A cancellation entry disappears during
`goClose` before the corresponding goroutine necessarily exits, so the job
count must not be read as a count of executing goroutines. The C owner is
freed in the JS-side thread-safe-function finalizer, but the counter does not
measure the internal allocations made by that function. This workload waits
for counts to recover after each single Worker; it does not reproduce four
simultaneous Workers, the full fixture's abort-listener and large codec
allocations, or competing ordinary async traffic. A successful run narrows the
investigation; it does not establish which component accounts for RSS growth,
rule out other leaks, or satisfy the unmodified candidate's 24-hour gate.
Do not publish or qualify the instrumented binary.

## First host check

On Linux x64 with Go 1.27.5 and Node 24.24.0, the 12-Worker probe against
the basic wrapper generated from revision
`f608ee85921c378443ac8b57712f76f2abb4afee3a48e564cc7bf3efbb9f95c8`
passed. In table order, the main isolate's baseline was `2, 3, 1, 0, 0`;
the last Worker while occupied showed `22, 24, 4, 9, 1`. After **each** of
the 12 terminations the counts returned to baseline. None of the 108 pending
Promises settled before termination. This result applies only to the
instrumented host build and workloads above.

A second run with `--workers 256` also returned to baseline after all 256
terminations (2,304 pending Promises); the baseline, last occupied sample and
final counts matched those above. These earlier native results used the probe
before its explicit final-async baseline assertion, but its reported final
counts already matched the initial baseline. The strengthened polling logic
was tested separately; this does not add a native run to the historical record.
