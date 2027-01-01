# Same-host forward/reverse Worker RSS controls

**Result:** all eight processes passed. [GitHub Actions run 53206594512](https://github.com/mkusaka/gonapi/actions/runs/53206594512), attempt 1, on revision
`bc5435051b127a4a0d79b52de353e3a066f5b209440ca3ce1d6db93d033b4dda`
completed at 2027-01-01 23:25:32 UTC (2027-01-02 08:25:32 JST).
One Ubuntu 24.04 runner built the basic addon with Go 1.27.5, managed Zig
0.14.1, then ran all eight fresh Node 24.24.0 processes sequentially.
glibc was 2.39 and `GOMAXPROCS=2`. Each arm measured 400 rounds of
100 Workers, groups of four, after a two-Worker warm-up. Total: 320,000
measured Worker terminations, plus 16 warm-up terminations. The sum of
reported arm durations was 77 min 54 s. The separate 24-hour qualification
is unchanged; these observations give it no duration credit.

## Results

OLS fits use rounds 101–400 inclusive (300 observations per process).
RSS and anonymous RSS slopes and the main-isolate JS heap-used slope are in
**bytes per measured Worker**. Growth columns are MiB from that process's own
post-warmup memory baseline, not absolute RSS or differences between arms.

| Pass | Control | RSS slope | Anonymous slope | JS heap-used slope | Peak growth (MiB) | Final growth (MiB) |
|---|---|---:|---:|---:|---:|---:|
| 1 | bare | 440.184 | 438.733 | 1.357 | 60.824 | 60.824 |
| 1 | parent-load | 461.660 | 461.669 | 1.941 | 60.922 | 60.816 |
| 1 | require-only | 428.717 | 428.894 | 1.086 | 63.301 | 62.215 |
| 1 | pending-mixed | 568.332 | 567.249 | 1.928 | 69.555 | 69.219 |
| 2 | pending-mixed | 494.787 | 496.535 | 2.062 | 67.711 | 67.711 |
| 2 | require-only | 446.445 | 446.161 | 1.185 | 64.594 | 64.262 |
| 2 | parent-load | 452.153 | 452.071 | 1.362 | 61.555 | 61.547 |
| 2 | bare | 440.261 | 440.038 | 0.914 | 60.883 | 60.598 |

Adjacent signed RSS slope differences (B/Worker, computed on unrounded
values):

| Contrast | Forward | Reverse |
|---|---:|---:|
| parent-load minus bare | +21.477 | +11.892 |
| require-only minus parent-load | -32.943 | -5.708 |
| pending-mixed minus require-only | +139.614 | +48.342 |

Plain Node reproduces roughly 440 B/Worker anonymous/RSS growth in both
orders, even when gonapi is never loaded. Loading gonapi in Workers did not
increase the fitted slope relative to loading only in the parent in these
runs. **Terminating Workers with pending native work was associated with a
larger slope in both passes** (+48 to +140 B/Worker versus load-only), although
the incremental magnitude varies substantially. Anonymous RSS differences
closely track the RSS slopes; the main isolate's JS heap-used slope accounts
for very little of the observed growth. This does not identify the owning
allocator or measure any individual retained allocation. In particular,
dividing bare or additional slopes by the pending slope is not a causal or
ownership percentage. Forward and reverse runs share one host, so they are
not independent replications across hosts/versions.

Combined with the [earlier separate-runner and short pilot controls](../README.md)
and the [native resource-count probe](../../../../verification/native-lifecycle.md),
the next question is how much growth is in live allocations versus allocator,
Go and Node runtime retention. Additional diagnostic measurements of glibc
allocation counters, Go heap/stack counters and idle/trim changes can help.
The five probed native resource counts returning to baseline is meaningful
but is not a census of live bytes and does not exclude leaks elsewhere.

## Provenance and independent checks

- [Artifact 18432710286](https://github.com/mkusaka/gonapi/actions/runs/53206594512/artifacts/18432710286),
  `paired-rss-full`, 2,514 bytes. The downloaded ZIP SHA-256 was
  `5270c220d658c078bdc25f88760ff7466a75108bc751e4357367eee58b956469`.
  It matched the GitHub API metadata and the upload log. The seven original
  exported files are retained here unchanged; their checksums and selected
  completion log lines are also included.
- The plan's driver and harness SHA-256 values match the original blobs at
  the recorded revision. The addon hash checked by the driver before each
  arm and after all arms was
  `b70d4b91c8b68a9d77da9c2bbe9c3c37522471f99306b3486932e66315a5c5ee`.
  This matches the separately transferred release-rehearsal basic addon
  described in the earlier pilot. The paired artifact exports **no native
  binary**, so a fresh digest of that run's actual binary is not possible
  from this archive alone.
- `verify_summary.py` independently checks profile, order, counts, signed
  differences, finite values, and the eight transcript identities. The
  raw transcripts were not published by the paired workflow; only their
  SHA-256 values were exported. Raw-level independent recalculation of the
  OLS fits is consequently unavailable from this archive. The complete
  GitHub job log separately shows all eight 40,000-Worker successes and the
  matching artifact digest.

Reproduce the exported-data checks from this directory:

```sh
sha256sum -c exported-sha256.txt
python3 -B verify_summary.py
```
