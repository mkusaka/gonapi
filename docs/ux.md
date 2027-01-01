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
The npm package at the project root is private. Generated package directories
have the configured public package metadata. Choose the actual application
license and notices separately before distribution.

Supply the Go module and npm name independently. Omit the flags to infer
a local example module and an npm name from the new directory. The command
requires a new directory and uses Go to validate the module path. It does
not install npm dependencies or overwrite existing files. `gonapi init`
only creates gonapi.toml in an existing project.

The first Go and JavaScript tests run without npm dependencies.
Type checking requires the generated declarations and the development
dependencies installed by npm. The sample has one valid call and one
expected type error.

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
Zig. A matching installed copy does not require a separate GCC or Clang.

The version checks require the CLI and Go executable to share a release
series and recommend the same patch release. The actual package loader
still needs compatible Go export data. Node.js 22, 24 and 26 are tested
release lines. Other lines at or above 22 receive a warning.

Doctor returns exit status one for a required failed check. Optional
warnings do not block readiness. JSON report schema 1 includes host,
CLI Go version, mode (prerequisites or link), ready, and an array of diagnostic records containing
code, status, an optional target, message and an optional hint.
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
watch = ["../shared"]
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
homepage and author. Build configuration can set compiler, jobs, targets,
tags, offline, debug, emit_c and napi_version. Explicit flags override
configured values.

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
Build progress is printed to stderr. Use -quiet to reduce progress output.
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
check, Go unit test and Node integration test.

```sh
go test ./cmd/gonapi
GONAPI_E2E=1 go test ./cmd/gonapi -run TestOnboardingE2E
```

Set GONAPI_E2E_COMPILER=zig to exercise the managed compiler. This test
may download the pinned Zig distribution on its first online build.
The native runtime and archive matrix remains a separate acceptance check.
