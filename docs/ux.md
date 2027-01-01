# Developer workflow

Use Go 1.27.5 and Node.js 24 in the reference development environment.
Install the CLI from the checkout with `go install ./cmd/gonapi` and ensure
its executable is on PATH. An addon developer needs Go and a native C
toolchain. A consumer of a prebuilt package needs neither.

## Start from an empty directory

```sh
gonapi new math -module example.com/math -name @example/math
cd math
gonapi doctor
npm run build
npm test
npm install
npm run typecheck
```

The scaffold includes a Go module, the sample Go function, a Go unit test,
a CommonJS integration test, a TypeScript declaration consumer,
a TypeScript configuration, npm scripts, ignore rules and a short README.
The npm package at the project root is private. Run npm run pack:native
to prepare the host's main and platform npm directories. Generated package
directories have the configured public package metadata. Choose the actual
application license and notices separately before distribution.

Supply the Go module and npm name independently. Omit the flags to infer
a local example module and an npm name from the new directory. The command
requires a new directory and uses Go to validate the module path. It does
not install npm dependencies or overwrite existing files. `gonapi init`
only creates gonapi.toml in an existing project.

The first Go and JavaScript tests run without npm dependencies.
Type checking requires the generated declarations and the development
dependencies installed by npm. The sample has one valid call and one
expected type error.

The starter function needs no gonapi Go dependency. When adding helper
types such as `napi.BufferView`, `napi.Error` or `napi.Stream[T]`, import
`github.com/mkusaka/gonapi/napi` and use the same gonapi module revision
as the installed CLI. For a development checkout, obtain its revision
with `git rev-parse HEAD` in the gonapi checkout, then run from the addon
module:

```sh
go get github.com/mkusaka/gonapi/napi@REVISION
```

Replace REVISION with that commit. For a released CLI use its version
tag instead; `gonapi version` reports the CLI version. A local Go
workspace can also include both the addon module and the gonapi checkout
for development without a remote download. Do not commit machine-specific
workspace paths to a public repository.

## Diagnose the environment

```sh
gonapi doctor
gonapi doctor -offline -json
gonapi doctor -check
gonapi doctor -target linux-arm64-gnu -compiler zig
```

Doctor reads the same selected configuration, source and target settings
as the build. It probes the Go and Node versions, checks the module,
identifies missing prerequisites and resolves the selected C compiler.
It inspects the managed Zig cache without downloading. An unresolved
compiler has a suggested remedy. Use `gonapi toolchain install` to prefetch
Zig, or let an online build fetch it automatically. A matching installed
copy does not require a separate GCC or Clang. In offline mode, prefetch
the pinned Zig distribution and the Go module cache (including checksums)
first. The CLI preserves Go checksum verification.

The managed distribution is stored in a versioned gonapi directory
within the platform user cache. An online prerequisite check warns if
this distribution is absent, while an offline check fails with a remedy.
If a previously installed copy fails the version or link probe, ensure
no downloads or builds are active and inspect or move aside only that
versioned cache directory before running toolchain install again.
Preserve any files required for recovery. An explicit GONAPI_ZIG executable
override bypasses the managed download and checksum verification
and must be trusted independently.

The prerequisite version check evaluates the selected source with the
local Go executable and does not trigger automatic Go toolchain downloads.
The CLI and source compiler should use matching Go releases. Online
builds honor Go's normal toolchain selection and reject a newer release
series than the CLI can decode. Earlier supported Go series receive a
warning because export format compatibility still needs a successful
build. Node.js 22, 24 and 26 are tested release lines. Other lines at or
above 22 receive a warning.

Doctor also inspects configured output ownership and temporary build
reservations without replacing or deleting any data. If it reports
a reservation, follow [build recovery](release.md#build-interruptions-and-recovery)
before retrying.

Doctor returns exit status one for a required failed check. Optional
warnings do not block readiness. JSON report includes schemaVersion (currently 1), host, cliGoVersion,
mode (prerequisites or link), ready, and a checks array of diagnostic
records containing code, status, an optional target, message and
an optional hint.
Status values are ok, info, warning, error and skipped.
The report omits compiler commands and filesystem paths.
If configuration parsing fails, JSON mode reports a fixed configuration
error. Run the human-readable mode for the original diagnostic.

The optional check builds the configured Go package in a temporary output
directory and loads the resulting addon on the current Node host.
Foreign target checks link the library and skip execution. The check
uses normal build semantics, including the source directory's temporary
build reservation and, unless offline, permitted dependency downloads.
It may execute application initialization when loading a host addon.
It provides stronger evidence than checking a compiler's version.

For a Darwin target, finding Zig does not prove that it can link a Go
addon. Go 1.27.5 ordinary packages can require system libraries such as
libresolv that are absent from the managed Zig 0.14.1 SDK stubs. Doctor
warns when a Darwin build uses Zig or a foreign-host compiler. Use
`doctor -check` to verify the actual link. Prefer a Darwin host with a
supported Apple SDK and `-compiler system` for that target. Custom cross
toolchains require their own compatible, properly licensed SDK.

## Configure a monorepo

Commands find the nearest gonapi.toml by searching upward from the current
directory. Pass `-config path/to/file.toml` to select another configuration.
Relative paths inside a configuration resolve from that file's directory.
Flags supplied explicitly resolve path arguments from the caller's directory.

For a project with Go in a subdirectory and Node at the project root:

```toml
[package]
name = "@example/math"
version = "0.1.0"
source = "native"
description = "Native mathematical operations"
# Set license and license_file when the application license is chosen.

[build]
compiler = "auto"
out = "dist"
jobs = 2
targets = ["linux-x64-gnu", "linux-arm64-gnu", "darwin-arm64", "win32-x64"]

[pack]
out = "npm"

[test]
node_dir = "."
node_args = ["tests/addon.test.cjs"]
go_args = ["-count=1"]

[dev]
interval_ms = 500
watch = ["shared"]
```

The test command runs Go tests from the selected source, builds the
addon, then runs Node tests from node_dir (default: configuration root).
Override the directory with `-node-dir` or append individual arguments
with repeated `-node-arg` and `-go-arg` flags. Configuration arguments are
passed directly to the executables without a shell.

For build and gen the output defaults to dist; pack defaults to npm.
Specify a separate dedicated output per command or project. Generated
output remains protected by the manifest, including when cleaning or
replacing the directory. Do not store application source inside these
managed output directories.

Packages can supply metadata in gonapi.toml or with the matching CLI
flags. Options include name, version, description, license, repository,
homepage and author. Set package.license_file or use -license-file to
include the application's chosen license as LICENSE in the generated
archives. This is independent of the license metadata and bundled
component notices. Build configuration can set compiler, jobs, cache,
targets, tags, offline, debug, emit_c and napi_version. Explicit flags
override configured values.

## Reuse a Go module in a monorepo

A Go package can use other local modules without changing their source.
For example, use a project root containing gonapi.toml and the Node
consumer, with native and shared as sibling Go modules. In shared/go.mod:

```go
module example.com/shared

go 1.27.5
```

Define an ordinary function in shared/math.go:

```go
package shared

func Add(a, b float64) float64 { return a + b }
```

After creating the bridge module (with go mod init example.com/native
from native), add the local dependency without fetching a repository:

```sh
cd native
go mod edit -require=example.com/shared@v0.0.0
go mod edit -replace=example.com/shared=../shared
cd ..
```

A wrapper in native/addon.go adapts the Go API and can expose native
signatures and names independently of the library:

```go
package addon

import "example.com/shared"

//napi:export
func Add(a, b float64) float64 { return shared.Add(a, b) }
```

Using the monorepo configuration with package.source set to native,
run gonapi build and load the generated dist package. The Node test
can call the addon directly. To bind the unmodified library function
instead, run:

```sh
gonapi build -import example.com/shared -include Add
node -e "console.log(require('./dist').add(20, 22))"
```

The source module still supplies Go's module graph and local replacement.
The compiler accepts workspace modules in the same way. Unsupported
external signature types need adaptation in a local wrapper; see the
[compiler contract](compiler.md). Dev mode discovers the local imported
packages and workspace metadata after successful builds. Explicit dev.watch
roots can include sibling modules before their imports become valid.

## Portable builds and optional incremental output

```sh
gonapi toolchain install
gonapi pack -target linux-x64-gnu,linux-arm64-gnu,win32-x64 -compiler zig -offline
gonapi build -compiler zig -cache
gonapi build -compiler zig -cache=false
```

Auto mode uses an available local system compiler on a single host
build without the optional incremental cache. On a multi-target build
or pack it selects managed Zig for all targets, including the host, with
bounded parallel target work. A cache-enabled non-debug build in auto
mode also selects managed Zig.
The jobs flag controls this parallelism. An explicit compiler choice
takes precedence. The managed Linux target requests the glibc 2.28
toolchain baseline; qualify the actual native output on the supported
deployment systems.

These compiler choices are not a guarantee of cross-linking every target.
Build the Darwin package on its matching macOS host and stage it in a
separate output:

```sh
gonapi pack -target darwin-arm64 -compiler system -cache=false -offline
```

Keep package names, versions and exported API identical across the
different target builds. The main package for distribution must advertise
all the native dependencies, not just the last subset built. Follow the
[release rehearsal](release.md#release-rehearsal-artifacts) for the
multi-host archive procedure. Generation-only builds can produce the
full-target loader without final native linking, but still need Go to
resolve and compile export data; SDK-dependent packages may need a suitable
compiler at that stage. Never distribute generation-only platform directories
as native packages. For a local host-only package, use gonapi pack (or
select the host explicitly when configuration lists multiple targets).

Enable build.cache or pass -cache to request reuse of unchanged
generated output from an eligible managed Zig development build with a
pure Go dependency graph. Debug builds, generation-only runs and graphs
with unsupported external C inputs do not qualify. The receipt lives
with the managed output and is excluded from package tarballs. It is
not a global artifact cache. A build can miss or decline reuse, and
-cache=false always requests a normal build. Progress reports a cache
hit or a declined cache request. The output ownership checks remain
in effect, and doctor -check always performs a fresh link probe.
Leave reuse disabled for independent release builds and qualification.
On a Darwin host, use the system compiler and disable reuse if the
managed Zig distribution cannot link the selected source.

## Rebuild while editing

Use `npm run dev` or `gonapi dev`. The watcher polls the source directory,
re-reads configuration and includes local module dependencies and the
active workspace metadata discovered from Go's package graph. Edit Go
code, C sources, headers, embedded data or local replacement packages
to trigger another build. Use dev.watch for additional paths outside
these roots. Adjust dev.interval_ms from 100 to 60000 if needed.

A build failure or malformed configuration is reported and the watcher
keeps running so you can correct the error. Generated output, temporary
build directories, .git and node_modules are excluded from scans.
Presence of the stable build and output reservations is tracked
separately. After safely resolving an interrupted reservation, a running
watcher can retry without a source edit. It never clears a reservation
on its own. Build progress is printed to stderr. Use -quiet to reduce progress output.
Restart the Node process after a successful build to load the new addon.

The watcher uses portable polling and file metadata for ordinary files
(configuration content is also checked). It may miss ordinary writes
which preserve both size and modification time. The scanner does not follow
symlinked source directories; list their real locations in dev.watch.
Large repositories may
require a longer interval or smaller source root. Dependencies in the
downloaded module cache are not watched. Local dependency discovery
can fail for invalid package graphs and cannot discover every
out-of-tree C include or arbitrary build script input. Add those directories
to dev.watch. The watcher is not a Node process supervisor.

## Verify the developer journey

Unit tests cover custom scaffold names, generated files, nearest and explicit
configuration selection, flag precedence, version diagnostics, watched
headers and other files, ignored outputs, dependency graph filtering, and
configuration reload. The native onboarding integration test additionally
moves the generated Go module to a subdirectory and exercises the nested
working-directory configuration, online build, offline doctor link/load
check, Go unit test and Node integration test. It additionally builds and
watches a local Go replacement module and binds an unmodified exported
function from that module.

```sh
go test ./cmd/gonapi
go test ./cmd/gonapi -run '^$' -fuzz=FuzzScaffoldName -fuzztime=5s
GONAPI_E2E=1 go test ./cmd/gonapi -run TestOnboardingE2E
```

Set GONAPI_E2E_COMPILER=zig to exercise the managed compiler. This test
may download the pinned Zig distribution on its first online build.
The native runtime and archive matrix remains a separate acceptance check.

