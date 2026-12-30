# Native binding decisions

## Boundary

Use Go for package resolution, type analysis, generation and toolchain control. Generate specialized Node-API callbacks to move validation and conversion close to the host. Keep the application importable and generate a separate main package. Only the compiled binary and loader belong in the user-facing package.

## Experiments

Before implementation, three Linux x64 prototype runs compared a dedicated C wrapper with a minimal cgo entry plus purego v0.11.3. The optimized purego path needed 4.41–10.12 times the elapsed time for a buffer length and 5.11–8.51 times for a five-field input. A 1 MiB direct fill had similar median times. Longer strings were noisy. Results were from small handwritten synchronous fixtures under shared CPU load. They do not measure this compiler or establish a general performance ranking.

The hybrid still needed a C toolchain for a native shared library. Cross-building both variants to Linux arm64 with Zig produced ELF shared libraries with the registration symbol. Runtime compatibility requires tests on the target. Use a managed compiler option and keep WebAssembly outside the native backend.

## Review checklist

Keep ownership explicit across callbacks. Validate buffer lengths and integer ranges before conversion. Preserve pending JavaScript exceptions. Keep environment state separate across workers. Bound queues and define cancellation. Review generated artifacts for paths and private source before publication. Require performance comparisons to use equivalent semantics.
