# Native boundary benchmark

Use a Linux x64 host, Go 1.27.5 and Node 24. From the repository root, build
the generated package and the isolated napi-go v0.1.0 fixture with trimming
and release flags. Only the nested benchmark module depends on napi-go.

```sh
go run ./cmd/gonapi build -source examples/basic
(cd benchmarks/baseline && go build -trimpath -buildmode=c-shared -ldflags='-s -w' -o ../baseline.node .)
for run in 1 2 3 4 5; do
  node benchmarks/run.cjs benchmarks/baseline.node
done | node benchmarks/report.cjs
```

Each process validates representative results, alternates the order of the two
implementations, discards three warmup batches and records nine timed batches.
The report uses the median batch time per operation from each process, then
the median across processes. A ratio above one favors gonapi. Inspect the
raw JSON Lines for dispersion before drawing conclusions. Keep the host and
toolchain fixed, leave both garbage collectors enabled, and avoid other builds.

## Ownership

The napi-go synchronous byte decoder borrows input memory. For the owned-input
case its adapter calls `bytes.Clone` to match ordinary gonapi `[]byte` semantics.
The borrowed case uses napi-go's default and gonapi's explicit `BufferView`.
Both return an independent 64 KiB Buffer. A comparison of both defaults alone
would charge only one implementation for an extra copy. Strings are ASCII
identity calls, including the opportunity to reuse an unchanged string.
This is a boundary microbenchmark. Transforms, large nested structures,
asynchronous work and real applications require separate measurements.
