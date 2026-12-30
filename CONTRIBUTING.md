# Contributing

Use the Go version in go.mod or a newer stable release, Node 24 with npm and a
native C toolchain. Run the following from a clean checkout.

```sh
go mod verify
go vet ./...
go test -race ./...
go run ./cmd/gonapi build -source ./examples/basic -out ./dist
node --test tests/basic.test.cjs
node --expose-gc verification/stress.cjs
```

Format changed Go files with gofmt. For compiler changes include a minimal
fixture and test the corresponding JS and declaration behavior. When a wrapper
changes, test conversion failures, exceptions and cleanup with a real addon.
See [verification](verification/README.md) for fuzzing, mutation tests, property
tests and formal proofs. New proof claims should identify which production
source they cover and which assumptions remain.

For performance work, compare the same workload before and after the change
using the same host, compiler and runtime. Record sample counts, variability
and allocation impact. Keep an unoptimized comparison case when feasible.

Run `pinact run -u` and review changed action digests before committing
workflow changes. Run actionlint against the resulting YAML. Keep permissions
read-only for tests. Avoid sharing environment dumps, private package names,
local absolute paths or credentials in patches, logs and issues.

For reports involving potential security impact see [SECURITY.md](SECURITY.md).
For compatibility and release gates see [the release checklist](docs/release.md).
