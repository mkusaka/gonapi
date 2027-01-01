# Native binding decisions

See [Why generate a C wrapper?](wrapper.md) for the decision, alternatives,
measurements and conditions for reconsidering the backend.

## Boundary

Use Go for package resolution, type analysis, generation and toolchain control. Generate specialized Node-API callbacks to move validation and conversion close to the host. Keep the application importable and generate a separate main package. Only the compiled binary and loader belong in the user-facing package.

## Experiments

Before implementation, three Linux x64 prototype runs compared a dedicated C wrapper with a minimal cgo entry plus purego v0.11.3. The optimized purego path needed 4.41–10.12 times the elapsed time for a buffer length and 5.11–8.51 times for a five-field input. A 1 MiB direct fill had similar median times. Longer strings were noisy. Results were from small handwritten synchronous fixtures under shared CPU load. They do not measure this compiler or establish a general performance ranking.

The hybrid still needed a C toolchain for a native shared library. Cross-building both variants to Linux arm64 with Zig produced ELF shared libraries with the registration symbol. Runtime compatibility requires tests on the target. Use a managed compiler option and keep WebAssembly outside the native backend.

## Review checklist

Keep ownership explicit across callbacks. Validate buffer lengths and integer ranges before conversion. Preserve pending JavaScript exceptions. Keep environment state separate across workers. Bound queues and define cancellation. Review generated artifacts for paths and private source before publication. Require performance comparisons to use equivalent semantics.

## Architecture review after the first end-to-end build

The first working path covered source selection, generated codecs, an add-on
loaded in Node, a compiler manager, promises, classes and npm staging. The
review kept the compiler and Node-API backend separate. A shared type model
drives both declaration and wrapper generation. A second backend would have
to demonstrate a concrete distribution or performance benefit before we
take on another implementation of the same ownership rules.

| Review finding | Decision | Consequence |
| --- | --- | --- |
| Per-property boundary calls add overhead | Generate record readers and writers in C | Check Node-API status at every conversion and preserve pending exceptions |
| Tiny allocations dominate short calls | Use an aligned inline arena and separately tracked overflow blocks | Limit allocation sizes, check arithmetic and free the frame on every path |
| Two buffers with the same contents can have different lifetimes | Keep Go-owned bytes by default and provide an explicit borrowed view | Benchmark copying and borrowing separately |
| Large sync results were copied through intermediate storage | Let Node-API copy directly from the live Go value | No retained Go pointer, one extra callback to C when selected |
| A closure can outlive a Worker | Separate dispatchers by environment and cancel pending work on cleanup | Async inputs need snapshots, late completions must release their frames |
| A class handle is meaningful only to its class | Check a Node-API type tag before unwrapping the receiver | Reject calls with unrelated receivers |
| Random package names survive path trimming | Exclusively create a stable per-target package directory | Concurrent same-target builds fail explicitly, stale directories require inspection |
| Runtime platform detection adds startup cost | Select the package by OS and CPU and query libc only on load failure | Test missing optional dependencies on actual consumer hosts |

## Evidence boundaries

The Go test race detector covers instrumented Go packages. It cannot establish
the safety of C callbacks or the Node runtime. The [verification suite](../verification/README.md)
checks selected arithmetic and identifier contracts separately from the native
integration tests. Running a cross compiler checks linking. A package needs a
successful installation and runtime test on the destination platform before it
is listed as supported. See [benchmarks](../benchmarks/README.md) for the
measurement protocol and [runtime](runtime.md) for ownership requirements.

## Packaging review

Host builds and cross builds both load Go export data under their selected
target. A multi-target pack rejects mismatched declarations before switching
the published output directory. The loader supplies an ordered TypeScript
condition and ESM aliases to avoid collisions between generated identifiers
and user exports. Optional packages pin the same canonical version as the
loader. Installation tests use actual packed tarballs, with network access
and lifecycle scripts disabled.

Go path trimming and stripped Go symbols did not remove all DWARF sections
from a Linux arm64 module linked by Zig. The release path now uses the
selected Zig toolchain to remove ELF debug sections and checks for the
source, home, cache and runner directory names before copying the result.
The artifact tests independently inspect installed file allowlists and
known directory strings. Application code may embed arbitrary data, so the
checks cannot establish that all third-party inputs are safe to publish.
Debug builds intentionally keep compiler information. Keep them private.

## Repeated cross-build measurements

Two managed Zig builds of the basic example, including a second offline
pack, produced byte-identical Linux x64, Linux arm64 and macOS arm64
modules on the same Linux host. The Windows x64 files had equal sizes.
Their 40 differing bytes were confined to the COFF hash, Go build ID
suffix and debug directory metadata including the CodeView identifier.
The exported Node-API registration symbol remained present.

Zig 0.14.1 rejected the no-insert-timestamp argument. Explicit Brepro,
disabling native debug information, an absolute linker temporary directory,
and omitting the Go build ID did not produce matching fresh DLLs.
The successful combination was `-Wl,--strip-all,-Brepro` at the final
external link. A compiler-level strip flag can be followed by debug flags.
Applying both settings at the linker removed the variable CodeView entry
and retained the reproducible-build marker and Node-API registration export.
Windows release builds using the Zig backend use this combination. Debug builds
and system compilers keep their previous behavior.

Two fresh CLI builds of the updated fixture on Linux x64 produced the same
Windows x64 DLL digest with Zig 0.14.1. A separate control verified that
the old flags produced different digests on fresh links. The test compares
unmodified files. The result applies to these inputs and toolchain versions,
not arbitrary native dependencies or other linkers.

A later independent cold-cache reproduction exposed a residual Windows
variation: two 1,605,120-byte PE files differed in 86 bytes, exclusively
the Go link build ID in the text section, the COFF timestamp and the
reproducible PE debug-directory timestamp. All application sections
outside the build ID had identical digests. The PE linker computes its
reproducibility marker from its inputs, so a varying Go link ID also
changes that marker. The managed Windows release path now combines
`-buildid=` with the existing strip-all and Brepro flags. Relinking two
independently prepared Windows caches with this combination produced
byte-identical native binaries and npm archives, retained the
Node-API registration export and PE reproducibility marker, and removed
the variable Go link ID and debug sections. The ordinary Go module build
metadata remains available. Clean-cache archive comparisons and actual
Windows runtime tests remain required for the final release revision.
Other targets, system compilers and debug builds are unchanged.
