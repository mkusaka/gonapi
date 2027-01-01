# Matched Rust benchmark fixture

This fixture uses napi-rs 3.18.0, napi-derive 3.9.0 and napi-build 2.8.0,
resolved in Cargo.lock. Rust 1.101.0 was used for the first measurements.
The Rust add-on targets Node-API 8. No benchmark dependency is needed to
use gonapi.

Build all three implementations on Linux x64.

```sh
go run ./cmd/gonapi build -source examples/basic -out dist
(cd benchmarks/baseline && go build -trimpath -buildmode=c-shared -ldflags='-s -w' -o ../baseline.node .)
(cd benchmarks/napi-rs && cargo build --release --locked)
cp benchmarks/napi-rs/target/release/libgonapi_napi_rs_benchmark.so benchmarks/napi-rs.node
for run in 1 2 3 4 5; do
  node benchmarks/run.cjs napi-go=benchmarks/baseline.node napi-rs=benchmarks/napi-rs.node
done | node benchmarks/report.cjs
node benchmarks/isolated.cjs gonapi=dist napi-go=benchmarks/baseline.node napi-rs=benchmarks/napi-rs.node | node benchmarks/report.cjs
```

Run separate processes for async scheduling and startup.

```sh
node benchmarks/async.cjs gonapi=dist
node benchmarks/async.cjs napi-go=benchmarks/baseline.node
node benchmarks/async.cjs napi-rs=benchmarks/napi-rs.node
node benchmarks/async-matrix.cjs gonapi=dist napi-go=benchmarks/baseline.node napi-rs=benchmarks/napi-rs.node
node benchmarks/startup.cjs gonapi=dist napi-go=benchmarks/baseline.node napi-rs=benchmarks/napi-rs.node
```

Use the same toolchain versions and host. The original nine cases remain
available with older fixtures. New cases read and write vectors of records
and transform owned or explicitly mutable borrowed bytes. Preflight checks
observable results and ownership. Each process loads all compared add-ons
for interleaved synchronous measurements; runtime and GC interactions can
affect results. The isolated run uses the same synchronous cases in separate
processes, in rotated order. Startup and async measurements also isolate
implementations.

Rust can transfer an independently owned Vec to the VM without copying
where external buffers are supported. Go cannot give JS a pointer into
a retained Go allocation. The napi-go adapter clones input for owned
cases. All three have matching observable results with different allocation
strategies. The owned XOR workload applies a byte transform in both
languages; both Go add-ons use the standard library's optimized XOR
routine. The separate in-place case intentionally modifies borrowed
memory, which is valid only during the call. Build binaries are ignored.
