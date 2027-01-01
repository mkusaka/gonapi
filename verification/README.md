# Verification

For release evidence, use the [continuous qualification supervisor](qualification.md) to check the process lifetime, binary identity and raw log.

The proof checks the production identifier classifier, the allocation helpers
that the generator embeds into each addon's Go wrapper, and the bounded stream
ring index. The script stages the three sources in one package, adjusting only
package clauses.
Gobra runs with overflow checking enabled. The v26.09 image is pinned by digest.

Run from the repository root.

```sh
bash verification/prove.sh
python3 verification/mutate.py
python3 -B verification/arena_mutation.py
FUZZ_SECONDS=15 bash verification/fuzz.sh
go test -race ./...
```

The proof script uses Docker by default. Alternatively set GOBRA_JAR and Z3_EXE
to absolute file names for a local Gobra and Z3 installation. No solver is needed
to build or use gonapi.

## Scope

- For each possible byte, the first identifier character belongs to ASCII
  letters, dollar sign or underscore. Later characters may additionally be
  decimal digits. Both predicates exclude NUL and non-ASCII bytes. Reserved
  words and complete strings are tested separately in the compiler.
- A successful allocation size is exactly the product of a nonnegative count
  and a positive width and fits in a signed 32-bit byte count. Rejected input
  returns a zero size and a false status. The proof uses Gobra's 64-bit int mode.
- The Go arena cursor advances by the smallest multiple of eight covering
  the requested bytes. The proof checks that the cursor stays in bounds
  and keeps eight-byte alignment if it was aligned initially. A failure
  leaves it unchanged. Capacity and size are bounded by the maximum signed
  32-bit byte count. The corresponding C allocator remains outside the proof.
- For any positive signed-int ring capacity and valid head/offset, the
  production ring index lies in the ring and wraps exactly once when needed.
  The helper never adds two values unless the sum is below capacity, including
  capacities that are possible for zero-sized Go values.
- These contracts do not establish memory safety of C pointers, V8 lifetimes,
  concurrent cleanup or any external runtime. Those require integration tests.

## Regression checks

The mutation runner creates a disposable module for the exact three sources,
executes the unmodified tests, then changes one expression at a time. A mutant
counts as killed only when the selected test fails. A stale search pattern,
surviving change or compilation failure fails the run. The score covers this
curated mutant set only.

The C arena has a separate deterministic property test covering thousands of
variable-width allocations, aligned and disjoint live ranges, retained data,
arithmetic rejection, the async input budget and disposal. Its mutation
runner checks inline/overflow cursor advancement and budget accounting.
CI additionally runs the C control under AddressSanitizer and
UndefinedBehaviorSanitizer. This is native testing, not a formal C proof.

The byte classifier is checked exhaustively. A deterministic property test
compares size calculations to arbitrary-precision arithmetic, including inputs
near the legal allocation limit. Set FUZZ_SECONDS when running the mutation
runner to fuzz both allocation helpers. A separate pool oracle uses
bit masks for rounding and checks exact-fit, overflow and empty cases.
The compiler also compares its complete
identifier parser with a regular expression and round-trips parsed directives.
Each CI run has a short fuzz budget. Scheduled runs use a longer budget.

The native matrix loads real addons on each runner. Benchmarks are diagnostic
because shared runners introduce timing variance. Compare repeated samples
on a fixed host before changing performance-sensitive code.

## Native lifecycle

Build the basic addon, then run the smoke or full profile.

```sh
go run ./cmd/gonapi build -source ./examples/basic -out ./dist
node --expose-gc verification/stress.cjs
node --expose-gc verification/stress.cjs --full
```

After warmup, the full profile runs at least ten rounds of one million
synchronous calls, 100,000 promises in batches of up to 64 and 100 worker
terminations in groups of four. Each round checks cancellation, a class
instance shared between multiple wrappers, disposal, record-vector conversion,
buffer copying and subsequent async progress. Warmup and each
round have separate 120-second watchdogs. Each completed round records
cumulative workload counts, per-stage durations for diagnostics, and post-GC
process memory in bytes.

Each worker calls eight five-minute waits, starts an async method on an
aliased class instance, disposes both wrappers and sends a readiness message.
The waits exceed the round watchdog so a delayed parent should still find
pending work. Both fulfillment and rejection handlers increment a shared
atomic counter. After receiving readiness, the parent terminates the worker
and requires exit code 1 and a zero counter. This checks that no settlement
handler ran before termination. It cannot establish when each native job
started or whether all resources were reclaimed.

The run fails if a worker throws, exits before signaling, misses the
30-second readiness deadline or settles work early. A startup failure
retains its original diagnostic even if cleanup finds the worker already
gone. Capture stderr separately from the JSONL and check the process exit
status. A partial log can contain valid samples from before a failure.

Run `node --test verification/stress.test.cjs` to check the driver without
a native addon. Each case uses real worker threads and a temporary JavaScript
fixture. The controls cover a successful teardown, startup exceptions, early
exit, missing readiness, immediate fulfillment and immediate rejection. Only
the missing-readiness fixture shortens the startup deadline.

The default RSS growth budget is 256 MiB above the warmup sample. Override
MAX_RSS_GROWTH_MIB to investigate a tighter limit. RSS includes allocator
retention, native memory and the Go runtime. Forcing JavaScript GC does
not force the Go collector. Review the trend and repeat outliers before
attributing growth to a particular component.

Native lifecycle runs the full profile nightly and on main when the runtime,
basic example, stress driver or workflow changes. Manual runs offer up to
four hours on hosted runners. For a continuous 24-hour qualification,
use a dedicated host with no CI job time limit and a trusted revision.
Keep the same Node process running and retain every sample.

```sh
SOAK_SECONDS=86400 node --expose-gc verification/stress.cjs --full > lifecycle.jsonl
```

Check the exit status, final elapsed time, peak and final RSS growth.
Shorter runs do not establish continuous 24-hour stability.

### Review local evidence

Use the offline checker on the unmodified JSONL from a successful full
run. It requires no addon, Go compiler, npm dependencies or network.

```sh
node --test verification/candidate.test.cjs
node verification/candidate.cjs lifecycle.jsonl
```

The default profile requires at least 24 hours on the driver's elapsed
clock, which includes warmup. To check the shorter full run for counts
and memory only, use `node verification/candidate.cjs --counts-only lifecycle.jsonl`.
The short profile cannot satisfy the duration gate. Both profiles require
at least ten consecutive rounds with the expected cumulative counts for
sync calls, promises and workers. The checker requires valid memory
samples and independently recomputes RSS growth against a fixed 256 MiB
budget at every round. It rejects gaps above 120 seconds between samples,
allowing 240 seconds for the first sample including warmup.

A passing check prints the input SHA-256, profile, counts and sampled
memory summary. A failed check returns a nonzero status. Preserve the
original log, exit status, revision, platform, toolchain versions and
supervisor timestamps together. A digest identifies the bytes supplied.
The checker cannot establish authenticity, verify a clean process exit,
detect every edit or prove that one uninterrupted process produced the
samples. Confirm those facts independently before release.

### Worker termination with unresolved promises

For a focused comparison on Linux, build the basic example and run the
following command in a fresh process.

```sh
MALLOC_ARENA_MAX=2 node --expose-gc verification/pending.cjs
```

The probe warms up with 24 Workers. Each of four phases terminates another
96 Workers, alternating between no work and 2,048 pending native waits per
Worker. All phases share the same main process. Compare changes during the
two loaded phases with the adjacent controls. Running this probe on an
idle host reduces scheduling noise.

`rss` and `heapUsed` are process and JavaScript memory in bytes. On Linux
`heapKiB` is the resident size of the process's main heap mapping from
procfs, or null if unavailable. It excludes separate allocator mappings
and Go heap segments. Both allocator retention and leaks can increase RSS.
This diagnostic has no fixed pass threshold and does not replace the full
lifecycle or continuous soak requirements.
