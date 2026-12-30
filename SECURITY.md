# Security policy

## Reporting

Use [GitHub private reporting](https://github.com/mkusaka/gonapi/security/advisories/new)
when enabled. If it is unavailable, open a public issue only to ask the
maintainer for a private contact channel. Keep the details private until
the maintainer has coordinated disclosure.

Include the affected gonapi revision, Go and Node versions, target and a
minimal synthetic example in the private report. Remove tokens, personal
data, machine names, local paths and private application code.

## Scope and support

Reports about the compiler, generated wrappers, loaders and build process
are welcome. During initial development, fixes target main. No older
release line has a backport commitment. After a fix, rebuild and redistribute
affected native packages. Updating a CLI alone leaves existing binaries
unchanged.

## Operating boundaries

Build trusted Go packages with trusted toolchains. The generated addon runs
inside Node with the privileges of its process. Review user-provided Go code,
dependencies and build flags before running a build. Isolate untrusted workloads
in separate processes. Limit input sizes and outstanding work at the application
boundary. Cancellation requires cooperation from the Go function.

Before distribution inspect the npm archive contents, including native build
metadata. Never package source trees, credentials, caches or environment dumps.
