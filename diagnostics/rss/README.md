# Candidate RSS controls (diagnostic only)

This temporary branch runs four fresh GitHub-hosted Linux x64 jobs on the
unchanged release candidate. Each job builds from the same qualified source
using Go 1.27.5, Node 24.24.0, managed Zig 0.14.1, GOMAXPROCS=2, fresh toolchain
and Go/Zig caches, and no native artifact cache. The workflow checks that all
non-diagnostic files match the candidate revision before building. The actual
addon digest and runtime versions are recorded per job, not assumed identical
across hosts.

| Mode | Per-round workload | Total for 400 rounds |
| --- | --- | --- |
| async-only | 100,000 fulfilled native promises, in groups of 64 | 40M promises |
| bare | 100 JavaScript Workers with idle message ports, no addon loaded | 40k Workers |
| require-only | 100 Workers load the addon, no explicit calls, then terminate | 40k Workers |
| pending-mixed | 100 Workers each start 8 pending waits and 1 aliased class wait, then terminate | 40k Workers; 360k pending jobs |

Workers are terminated in groups of four, with the same readiness, shared
settlement marker, and termination checks as the release workload. The main
isolate performs explicit GC after each round; Go GC and allocator behavior
are unchanged. Each mode uses one process, on a separate hosted runner.
The original release fixture is not modified; this script is diagnostic and
uses extra built-in modules and memory observations.

`--smaps` reads `/proc/self/smaps_rollup` and `/proc/self/status` from the
process under test. No raw maps, PID, paths, stack traces, subprocess stderr,
credentials, or full environment are published. `smapsKiB` and memory fields
in `status` (except `Threads`) are KiB. Node/V8 memory fields are bytes. The
sanitizer preserves only known numeric fields and fixed runtime metadata,
rejecting malformed/unknown lines. The 3-day artifacts contain sanitized
JSONL, build metadata, and a concise summary. They include incomplete valid
samples on workload failure, flagged as such. Build or parser errors are
reported with fixed messages; private raw logs are not artifacts.

Summary reports show median growth, main V8 heap, anonymous/private dirty
memory, thread counts and workload timing in 100-round blocks, and a linear
RSS slope after round 100 in bytes per native async job or Worker. Host-to-host
variance means a slope difference is suggestive, not proof. If bare Worker
and addon-load slopes differ, follow with independently isolated sync-cgo,
settled, and pending-only controls; if bare and native both grow, investigate
Node/glibc/runtime baselines. If only pending native workloads retain memory,
measure Go runtime memory and native lifetime counters in a separate build.

**Neither these measurements nor their success status substitute for an
uninterrupted 24-hour qualification under the original workload and budget.**
The 256 MiB diagnostic stop prevents unbounded resource use; it is not an
acceptance criterion. No release outputs, tags, or packages are published.
