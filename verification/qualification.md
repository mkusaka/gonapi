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

## Independently recheck local observer evidence

For an observed attempt, keep the whole directory: `run/` containing the
four supervisor files, `observer-start.json`, `host-observations.jsonl`,
`observer-result.json` and the supervisor stdout and stderr. Independently
record the candidate pins and the actual observer script's SHA-256 before
launch. An observer copy is retained in `observe_qualification.py`; match
its digest to that independent record without substituting a rewritten
observer. The observer is supplementary and does not modify the original
supervisor, driver, or qualifying input manifest.

For the separately reproduced `cf8685f1` candidate, use its own pins,
not the earlier `cadb870c` candidate's. For the specific observer version
used on 2027-01-01 at 22:05 UTC:

```sh
python3 -B verification/check_observation.py /path/to/copied-observation \
  --pins verification/candidates/5ae6b05b-linux-x64-cf8685f1.json \
  --observer-sha256 9500ce9c22c12324d515e347bd266cfa6d3d93f09d578e9b7aa1a79526e86874
```

Do not concatenate or repair the observations. The independent checker
re-executes the trusted full-day transcript check, compares each retained
file digest and terminal supervisor result, and derives process continuity,
host/boot identity, sample clocks, maximum gaps, and first/last live Node
observations directly from the observation stream. Missing observations,
early exit, altered process identities, a wrong candidate, or a failed
supervisor do not qualify. Success describes internal consistency of local
records, not third-party attestation or release approval.

For a read-only status snapshot while a run is still in progress:

```sh
python3 -B verification/observe_status.py /path/to/observation --recent-blocks 5
```

This reads available, newline-terminated records once and exits. The
`recent-live-observation` state means the latest sampled supervisor and Node
identities were consistent and observed together within 120 seconds, not
that they are independently known to be alive right now. A stale, missing,
future-dated or inconsistent observation is inconclusive. The last complete
workload sample gives measured duration progress independently of that
freshness; an old workload sample may indicate lack of progress even when
both processes were recently observed. Trailing partial lines are ignored
with a warning; a malformed complete line or inconsistent counter ends the
reported prefix. A terminal record may be shown, but the status command
never approves a run or changes any evidence.

RSS block summaries use fixed consecutive 100-round groups (and explicitly
identify the current incomplete group). Medians and least-squares slopes
are reported per 100 rounds and per measured hour. They are descriptive,
not extrapolated pass/fail predictions. Only the completed qualification and
independent observer checks can evaluate the full-day records.

### Prepare a new standalone candidate without using the soak host

Use the **Qualification candidate rebuild** workflow on the exact intended
revision. It may be explicitly dispatched, or run for a main push whose
head commit message contains `[qualification-rebuild]`. This is not a
duration test. Two distinct source exports with independent Go, module and
Zig build caches are built one after the other on a disposable Linux runner.
Both use the same managed compiler path and verify its hash: Go includes the
CC command itself in its cgo action key even with `-trimpath`. This matches
the scope of the existing archive rehearsal. Both builds must pass the
ordinary Node consumer tests including
offline npm pack/install, match the ten-file npm allowlist plus the standalone local output receipt,
and produce byte-identical package manifests. The trusted checkout and both
copies must agree on the qualification source manifest.

Only the successful workflow stages the artifact
`qualification-rebuild-<full SHA>` (retained for three days), containing:

- `dist/`: the matching, independently built standalone package
- `dist-sha256.txt`: hashes of all eleven dist files, including the verified
  path-free `.gonapi-output` receipt (not packed in npm)
- `candidate-pins.json`: the exact pin schema used by the supervisor checks
- `build-evidence.json`: fixed toolchain/target labels, revision and
  independent build count and both arm receipts; marked qualification not run

Confirm the artifact came from the successful candidate workflow and its
head SHA, then run `sha256sum -c dist-sha256.txt` from the unpacked artifact.
Independently verify the source digest on a trusted checkout of that same
revision, and compare the native, package, supervisor and checker identities
rather than accepting untrusted copied metadata. Retain the build evidence
as a separate record: matching two builds on one hosted environment does
not establish byte identity with a previous or local build.

Transfer only once the intended candidate is selected. Do not overwrite a
running attempt's dist, repository or pins. After any previous run is
finished or deliberately ended with its records retained, prepare a new
source tree and output directory, verify the transferred package on that
host, and perform the ordinary continuous qualification from zero.

### Verify the received standalone archive

Use a trusted checkout with the full candidate commit available locally.
Confirm the successful [build run](https://github.com/mkusaka/gonapi/actions/runs/53220159602),
its head and the artifact digest **outside** the downloaded ZIP.
For artifact 18433942126 at `825d9444`, run this before extraction:

```sh
python3 -B verification/check_rebuild_archive.py /path/to/candidate.zip \
  --sha256 5f3374d665e1b8df16c9792720389a7a0a879cdbe3e411af6d90bbd0e7445469 \
  --source-repo . \
  --revision 825d94444b3680fc002dc37257a76dc842f07148c97e69f396d0cde7174be9a4
```

The reader checks the ZIP, both build receipts, the eleven-file standalone
package and the trusted Git revision's raw blobs without loading an addon
or checking out the archive. Compare the returned pins with the
[reviewed candidate](candidates/825d9444-linux-x64.json). A consistent
transfer is neither an execution test nor independent attestation.
Hosted artifacts expire. Preserve the original ZIP and its independent
digest privately, and recheck the exact bytes again after transfer.

Use only that revision and its matching standalone `dist` on the intended
Linux x64 host. Before starting a new attempt, run the Node 24.24.0
consumer checks on the transferred files:

```sh
node --test tests/basic.test.cjs tests/properties.cjs tests/benchwork.cjs
```

Recheck the source and package hashes. Record the new process in a fresh
directory with its own observer as described above, then check terminal
evidence against **these** pins. The older `5ae6b05b` pin files do not
apply. Do not change the workload or the duration/RSS gates to compensate
for runtime-specific memory behavior.
