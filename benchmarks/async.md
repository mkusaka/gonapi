# Async boundary and event-loop responsiveness

Run this optional measurement separately from the synchronous comparison on an idle host with Node 24. It needs only the generated basic addon. From the repository root, build it once if `dist` is missing or out of date.

```sh
go run ./cmd/gonapi build -source examples/basic
node benchmarks/async.cjs
```

The command checks that `doubleAsync` returns a Promise, validates signed results and verifies the order and values of a 64-call batch. Each throughput trial also checks the sum of all results. Failed checks exit with a nonzero status. The output is JSON Lines for this benchmark alone. Keep it separate from input to `benchmarks/report.cjs`.

## End-to-end cost

The Go function doubles an integer. With little application work, the timed operation includes argument conversion, Go scheduling, delivery on the Node thread, Promise handling and JavaScript loop overhead.

- **Width 1** awaits each result before submitting the next call. The average cost per call includes a full round trip.
- **Width 64** submits 64 calls and drains `Promise.all` before starting the next batch. The per-call value measures amortized throughput cost. Individual requests can take longer.

Each mode warms up once. Seven measured trials of 1,024 calls alternate mode order. Each row reports the median nanoseconds per call and the individual trial means. For throughput in calls per second, divide one billion by `medianNsPerCall`.

## Event-loop probe

A separate pass queues a `setImmediate` callback immediately before submitting a burst of 0, 1 or 64 requests. The callback records elapsed nanoseconds from scheduling to execution. The harness waits for both the callback and all results before the next probe. It repeats this sequence 128 times per width and reports nearest-rank p50, p95 and maximum delays. Width 0 is the idle control.

The callback can run before the batch completes. Its delay includes time submitting work and scheduling the callback. It does not measure Promise settlement time, continuous saturation or a timer deadline. Compare runs with the same machine, Node and Go versions and CPU allocation. Repeat in fresh processes and keep garbage collection enabled. Shared runners can show substantial scheduling noise, especially in the upper tail. These results are diagnostic and have no pass/fail threshold.
