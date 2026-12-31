# Why generate a C wrapper?

**Decision.** Generate one Node-API callback for each exported Go signature.
Keep JavaScript value access on the Node thread, then hand a typed call to
Go. Build a native shared library with cgo. The add-on author writes Go and
the npm consumer installs a prebuilt binary.

The main performance question was how often the implementation crosses the
Go/native boundary. Removing handwritten C from an application does not
by itself reduce those crossings.

## Follow one call

Consider [`Read(user User) float64`](../examples/basic/basic.go). The caller
passes an object with `id`, `age`, `score`, `active` and `name`.

1. At build time the [compiler](../internal/compiler) resolves the Go signature
   and field tags. The same type information drives the TypeScript declaration
   and generated argument and result codecs.
2. At runtime the generated C callback reads the argument and its properties
   using Node-API. It checks types and ranges and fills a temporary frame.
   A throwing JavaScript getter stops conversion and preserves the exception.
3. The callback enters Go. The generated Go shim constructs a concrete
   `User`, calls `Read` and writes the numeric result into the frame.
4. Back in the callback, Node-API creates the JavaScript number. The callback
   releases temporary storage before returning it.

Node still performs the property lookups. Keeping them together in C avoids
a Go-to-native call per lookup and primitive conversion. On the normal path,
this example needs one entry into Go. The count is not universal. A large
string or byte result can justify another native call to avoid an intermediate
copy. Async work also needs scheduling and delivery on the owning Node thread.

## Alternatives evaluated

| Approach | Benefit | Cost and decision |
| --- | --- | --- |
| Direct Node-API calls from Go using cgo | Straightforward low-level binding, useful for isolated calls | Decoding a record in Go can require repeated native calls. We chose generated callbacks for frequently used conversions. |
| Minimal cgo entry plus purego | More of the binding implementation lives in Go | The prototype still needed a native shared-library entry and a build toolchain. Dynamic calls cost more on the small workloads below. |
| Generated C callback plus typed Go shim | Groups host operations, avoids reflection and JSON in the hot path, keeps Go code importable | Adds a generator, C templates, an ABI to maintain and a native compiler at build time. This is the selected backend. |

The purego experiment tested a particular hybrid design. It does not establish
that a cgo-free native add-on is impossible. A future design would need to
demonstrate module registration, callback entry, Go runtime initialization,
threading and teardown on all supported targets. WebAssembly is outside the
scope of this native backend.

## What the measurements say

In three Linux x64 prototype runs, the optimized minimal-cgo plus purego
v0.11.3 implementation took 4.41–10.12 times as long as the dedicated wrapper
to read a Buffer length and 5.11–8.51 times as long to decode a five-field
record. Directly filling 1 MiB had similar median costs. Long string results
were noisy. These were handwritten fixtures on a shared host. The original
prototype results are historical observations, not release thresholds.

In a separate [generated add-on comparison](../benchmarks/README.md), the
[Linux x64 Node 24 job](https://github.com/mkusaka/gonapi/actions/runs/52816715194/job/163491883792)
measured 676 ns versus 1,670 ns for the five-field input and 709 ns versus
2,001 ns for the result, comparing gonapi with napi-go v0.1.0. The implementations
also differ in their codecs, allocation and error handling. The comparison
cannot attribute the whole difference to the wrapper.

The same job measured 10,779 ns versus 10,729 ns for an owned 64 KiB
Buffer round trip. At that size both implementations pay for independent
input and result storage. Prefer a borrowed view when its lifetime fits the
application. Keep an owned slice when Go may retain it.

## Costs we accept

- **Toolchains.** Go builds a native shared library. The CLI can fetch a pinned
  Zig toolchain for supported targets, so the author can avoid maintaining
  a separate compiler per target. External native dependencies may still need
  a sysroot. The npm consumer needs a matching platform package.
- **Memory safety.** A call frame owns its temporary storage. Borrowed memory
  must not outlive the synchronous call. Async inputs are snapshots. Cleanup
  and pending JavaScript exceptions require explicit handling. See the
  [runtime contract](runtime.md) and [verification limits](../verification/README.md).
- **Maintenance.** A new type needs compatible Go, C and TypeScript behavior.
  Test the generated artifact on each host. A successful cross-link alone
  cannot demonstrate ABI and lifecycle correctness.

## How to inspect or revisit the decision

From a checkout, generate the sample without linking the shared library.
The command still resolves the build environment and may compile input
packages or download the managed compiler.

```sh
go run ./cmd/gonapi gen -source examples/basic -out inspect
```

Find the registration for `read` in `inspect/generated/binding.c`, follow the
corresponding `goCall` into `inspect/generated/binding.go` and compare the
declaration in `inspect/index.d.ts`. The generator lives in
[function.go](../internal/codegen/function.go) and [codec.go](../internal/codegen/codec.go).

Revisit the backend if a competing design removes a build requirement or
improves measured workloads without weakening ownership, error propagation,
cancellation or Worker cleanup. Compare equivalent inputs and output copies,
report the toolchain versions and host load, and test every supported host.
