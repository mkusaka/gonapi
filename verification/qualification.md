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

## Recheck a completed run after transfer

Copy the four original files from **one** attempt. Do not start or stop the
original process to inspect it. If `result.json` has not been written, there is
no completed result; a missing file does not by itself tell you whether the
process is still running. For the reviewed Linux x64 candidate at `5ae6b05b`,
run on a separate machine from this checkout:

```sh
python3 -B verification/check_qualification.py /path/to/copied-attempt \
  --pins verification/candidates/5ae6b05b-linux-x64.json
```

The pins come from the [candidate record](../docs/candidate.md), not from the
copied attempt. Pass a physical bundle path (no symlinks) and unmodified
supervisor records. The checker and supervisor must match those pins; the code
executed to recheck the transcript is local, never taken from the bundle.
For a new candidate, independently record its full revision, exact Node
version, source/package/native hashes, and the hashes of its supervisor and
transcript checker before the attempt.

A zero exit reports **internally consistent evidence**, not attestation of
who ran the process, when the files were copied, or that the supervisor exited
zero. Keep that independent host/exit record. This check replays the original
full-day log and budget rules, ties the start, process and result records to
the same candidate, and does not credit incomplete, merged or counts-only
runs. Unknown metadata fields and out-of-deadline transcripts fail closed. No output files are written.
