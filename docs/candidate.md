# Native preview candidate review

Reviewed [41353bcc](https://github.com/mkusaka/gonapi/commit/41353bcc03f4f18c153d7d6b372f235c55969be53c2c8d60ec199b4fbccb09a9).
This review covers engineering readiness. Tagging, uploads and npm publication
are deferred. The example package version is a test input.

## User-visible changes

The [generated callback](wrapper.md) keeps property reads and checks on
the Node thread. A synchronous owned byte argument followed only by numeric or Boolean parameters can now
skip an intermediate allocation. Large typed results can copy directly
to newly allocated JavaScript storage. The [measurements](../benchmarks/README.md#hosted-comparison-at-41353bcc)
cover records and strings as well as owned and borrowed Buffer inputs.
Owned byte performance varied across runs. See [transfer cases](../benchmarks/transfers.md)
for the separate optimized signatures.

Windows release builds with managed Zig now strip debug information at
the final link. Existing Go exports, TypeScript declarations and npm loader
layout need no migration for this change. Review the earlier [compatibility
notes](compatibility.md) for error handling, Promise behavior and archive
allowlists. Consumers should use the matching loader and native package.
If a candidate fails, restore both packages from the last verified lockfile.

## Build and test inputs

Local builds used Go 1.27.5 on Linux x64, with Zig 0.14.1 for the managed
cross-builds. The source snapshot fixes the [module](../go.mod) and
[benchmark dependencies](../benchmarks/baseline/go.mod). SHA-256 of the
two checksum files in this snapshot follows.

| File | SHA-256 |
| --- | --- |
| go.sum | `d3aac89ef4ea1d17b96ff1eb7515abc2f8422e218999f04f1f20f0a35d1a1040` |
| benchmarks/baseline/go.sum | `c7cf086cdbe53db09149b24e4f5a5538f2ce476b31eb8e61c82a15d45f359d99` |

[Native CI](https://github.com/mkusaka/gonapi/actions/runs/52845432335)
passed on Linux x64 with Node 22, 24 and 26 and on Linux arm64, macOS
arm64 and Windows x64 with Node 24. The package checks use TypeScript
6.0.3 and Node declarations 24.19.5. See the [archive inventory](packaging.md)
for the expected contents and bundled notices. The host matrix verifies
installation and execution. Separate managed cross-builds checked format,
architecture and package metadata for all four targets.

The [quality jobs](https://github.com/mkusaka/gonapi/actions/runs/52845432335)
passed with all 14 selected mutations detected and zero Gobra errors.
[Proof scope](../verification/README.md) excludes the native ABI and
scheduler. The [workload job](https://github.com/mkusaka/gonapi/actions/runs/52845432296/job/163589432677)
passed 10 million synchronous calls, one million promises and 1,000
Worker terminations in 20.662 seconds. Peak sampled RSS growth was 44.05 MiB.

## Native build comparison

Independent Linux x64 builds of the basic example matched at SHA-256
`27337bdaacebc31aa28f9ff73f4719fd52a5a4695b561a2ec5e7037ef5a41748`.
The Windows x64 managed build and the corresponding platform package
matched at `edc4f12fddeca963127ec696d8755906059df9d9ab75b5b926a3b0a57b4b9804`.
The [linker experiment](design.md#repeated-cross-build-measurements) explains
why this depends on the build mode. These comparisons do not establish
byte identity across different compiler versions or for arbitrary packages.

## CLI reproducibility rehearsal

All four CLI executable pairs matched byte for byte. The input files matched
the reviewed export of [`41353bc`](https://github.com/mkusaka/gonapi/commit/41353bcc03f4f18c153d7d6b372f235c55969be53c2c8d60ec199b4fbccb09a9).
The table identifies development builds before release signing. No binary was uploaded.

| CLI target | Bytes | SHA-256 of each copy |
| --- | ---: | --- |
| Linux amd64 | 10,039,456 | `bb23b5709f14305fb2d689137e42ddf4fde026e20de3ff41b1aee7c3a4ebdb48` |
| Linux arm64 | 9,306,272 | `b103382ed8a613a3b195bc4095a5c128fb642b56ff0d59c08dd99fa4e0dacbd7` |
| macOS arm64 | 9,468,082 | `6a67201ed63f2e23c3eb121bfc6f9daec465141b55026c264346be4a2dba3872` |
| Windows amd64 | 10,325,504 | `0b784964e1bb44f80058e8f927597ade271fbf0898a05eacf6be0c957ce778b9` |

### Method

Two isolated source copies on one Linux amd64 host used Go 1.27.5,
separate Go build caches and the same offline module cache. The two caches
were populated independently during a preliminary build. A change to the
Windows linker flags during the rehearsal prompted fresh source copies and
a repeat of all eight builds. Only the repeat appears above. The external
module was `github.com/pelletier/go-toml/v2` v2.4.3, with the checksum
`h1:GTRvJQutkOSftxIFD5xw9aepkYNuPWmVJpffdDPYVpY=` from go.sum.

The sorted input manifest had SHA-256
`5138b181f3548ac84442652cf45c7ecec69f91013dcce0ee52c09fb1404305ae`.
Recompute it on Linux using GNU tools from the source root.

```sh
find cmd internal napi go.mod go.sum -type f -printf './%p\0' |
  LC_ALL=C sort -z | xargs -0 sha256sum | sha256sum
```

For each source copy and target, select a separate build cache per copy
and an unused output name. Use `darwin` for macOS.

```sh
export GOMAXPROCS=1 CGO_ENABLED=0 GOWORK=off GOTOOLCHAIN=local GOPROXY=off
GOOS="$os" GOARCH="$arch" GOCACHE="$cache" go build \
  -trimpath -buildvcs=false -ldflags='-s -w' -o "$output" ./cmd/gonapi
go version -m -json "$output"
sha256sum "$output"
```

### Checks and limits

Each pair passed `cmp`. The executable formats, Go architecture settings,
dependency version and module checksum matched the intended builds. Build
metadata showed path trimming enabled, cgo disabled and no VCS fields.
Byte scans found no matches for the tested checkout, home or temporary
directory paths, email patterns or common credential formats. These scans
cannot exclude every possible private string.

Only the Linux amd64 CLI was executed during this rehearsal. Its version
command reported `gonapi (devel) go1.27.5`. Recheck any version-stamped,
signed or archived deliverable after packaging. This comparison covers the
CLI on one build host. Native addons, generated source packages and npm
archives each need their own evidence. Building a native addon still uses
cgo and a C toolchain.

Before distributing CLI archives, review the [CLI notices](CLI-NOTICES.txt) for gonapi, bundled Node headers,
Go runtime and go-toml v2 notices together. The CLI links go-toml v2 and
its module contains a separate MIT license. Keep the CLI notice inventory
separate from the application's package notices.

## Continuous test

The [supervisor](../verification/qualification.md) used Node 24.24.0 on
Linux x64. The first attempt on this revision completed 36 rounds in
1,542.703 seconds. The next round hit the 120-second watchdog. The last
three complete rounds took 106, 106 and 101 seconds. A separate control
starting four empty Node Workers on the same busy host took 9.48 seconds.
Host scheduling could explain the timeout, but the control cannot rule
out other causes. The failed run contributes no time to qualification.
The 24-hour gate remains open.

A retry with GOMAXPROCS set to two and four CPUs available to the process
completed eight rounds in 115.320 seconds. A Worker then missed the 30-second
startup deadline. No previous samples count toward the next attempt.
