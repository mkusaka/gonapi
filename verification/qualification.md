# Continuous qualification

Use a dedicated Linux host, Python 3.11 or later and the same Node and Go
versions as the candidate. Keep an independent record of the revision, build
inputs, native digest, host identity and process lifetime. Disable automatic
restarts for this task. A hosted runner with a six-hour limit cannot complete
this test. Never combine logs from separate processes.

Run from the candidate repository root. Build the basic addon from the
reviewed revision. Compare its digest to the independent release build.
Supply the expected lowercase SHA-256 in BINARY_SHA256 and the full revision
ID in REVISION. Use an output directory that does not exist.

```sh
python3 -B verification/test_qualify.py
python3 -B verification/qualify.py --revision "$REVISION" \
  --binary-sha256 "$BINARY_SHA256" --output .gonapi-qualification
```

For an export without Git metadata, first compute the expected source digest
on a trusted checkout of that exact revision with
`python3 -B verification/qualify.py --print-source-sha256`. Supply the result
as `--source-sha256 "$SOURCE_SHA256"` on the exported host. On an export,
the revision is a supervisor-provided label. Computing a digest only on the
export does not prove that it matches the requested revision.

The manifest covers go.mod, go.sum, cmd, internal, examples/basic, napi,
the stress driver, the candidate checker and the supervisor itself. It hashes a sorted JSON map
of repository-relative file names to SHA-256 contents. A separate manifest
covers dist. The supervisor checks the inputs before and after the run,
including its own digest. It cannot detect a temporary substitution that
is restored between checks.

One Node process runs the full workload for at least 86,400 seconds. The
supervisor rejects stderr, a nonzero exit, five minutes without progress,
a five-minute overall overrun, inconsistent clocks, an altered log or
failure of the default 24-hour checker. It records only fixed error labels.
Do not retry in the same directory. Preserve failed attempts separately.

Retain start.json, process.json, lifecycle.jsonl and result.json. The files
are created exclusively and made read-only. The supervisor hashes stdout
while writing the log and verifies the digest again after the process exits.
An account that controls the host can still replace these records. Transfer
the completed evidence to independently managed immutable storage if needed.
Require a zero supervisor exit, a passing result and a matching external
record of the uninterrupted run. Missing or partial records are inconclusive.
