# Worker RSS observations (diagnostic only)

Follow-ups: [paired, same-host measurements](paired/README.md),
[allocator controls and the class-transfer fix](allocator.md),
[bare Worker page accounting](bare-pages.md) and
[Node 22/24/26 reservation measurements](reservations.md).
These reports never count toward continuous qualification.

[Hosted run 53138455144](https://github.com/mkusaka/gonapi/actions/runs/53138455144)
tested candidate `5ae6b05b`, driver `7ed421a4`, on four **separate** Linux x64
runners (Node 24.24.0, Go 1.27.5, Zig 0.14.1, glibc 2.39, GOMAXPROCS=2).
All four reported addon digest
`72029535232355576d6f8fee09b0d911aca42f6925570979ad5dbbb488f895cb`.
The bare arm built but never loaded the addon. All samples have the same
phase: after the round's workers/requests completed and the main isolate GC'd.

OLS on rounds 101 through 400 inclusive (300 samples/arm), in **bytes per
unit**, not MiB or percent:

| mode | unit | process RSS | anonymous RSS | parent JS heap used | external |
|---|---|---:|---:|---:|---:|
| bare | Worker | 451.057 | 450.963 | 1.049 | -0.012 |
| require-only | Worker | 428.847 | 428.141 | 0.995 | -0.013 |
| pending-mixed | Worker | 533.069 | 532.742 | 2.007 | -0.013 |
| async-only | Promise result | 0.39411 | 0.39284 | 0.00115 | -0.00001 |

Almost all the sampled Worker slope is anonymous memory, including in plain
Node. Main-isolate live JS heap and external bytes do not account for most
of it. These fields are not additive: anonymous pages may back V8, Go, C
or allocator caches, and `heapUsed` is not an aggregate over terminated
Worker heaps. The difference between the pending and require-only arms
does not by itself prove retained native allocations.

The CSV is an integer-only projection of all 400 sampled rounds per mode.
To reproduce the table with Python 3.11+ (from this directory):

```sh
python3 - <<'PY'
import csv, statistics
with open("hosted-samples.csv") as f:
    rows = [r for r in csv.DictReader(f) if 101 <= int(r["round"]) <= 400]
for mode in dict.fromkeys(r["mode"] for r in rows):
    group = [r for r in rows if r["mode"] == mode]
    assert [int(r["round"]) for r in group] == list(range(101, 401))
    x = [int(r["units"]) for r in group]
    print(mode, {key: round(statistics.linear_regression(x, [int(r[key]) for r in group]).slope, 5)
                 for key in ("rssBytes", "anonymousBytes", "heapUsedBytes", "externalBytes")})
    for first in (101, 201, 301):
        window = [r for r in group if first <= int(r["round"]) < first + 100]
        assert len(window) == 100
        wx = [int(r["units"]) for r in window]
        print(mode, first, first + 99,
              round(statistics.linear_regression(wx, [int(r["rssBytes"]) for r in window]).slope, 5))
PY
```

### Sensitivity to the measurement interval

The 300-sample average obscures variation within the observed interval. Using
three fixed, non-overlapping windows of 100 rounds gives these RSS slopes
(bytes per Worker, or per Promise result for the final row):

| mode | rounds 101–200 | rounds 201–300 | rounds 301–400 |
|---|---:|---:|---:|
| bare | 503.590 | 373.519 | 430.279 |
| require-only | 680.256 | 303.431 | 495.294 |
| pending-mixed | 503.588 | 618.482 | 489.157 |
| pending minus require (B/Worker) | -176.667 | +315.052 | -6.137 |
| async-only (B/result) | 1.98684 | 0.05720 | 0.02066 |

These are descriptive slopes, not independent replicate experiments. The
incremental estimates reverse sign over time even after discarding warmup;
Promise-only growth also slows substantially. These estimates do not establish
a constant excess leak rate attributable to native calls. The [native lifecycle probe](../../../verification/native-lifecycle.md)
adds direct evidence about selected managed resources, but its sequential
teardown checks and object counts do not measure bytes retained by arenas,
Go/runtime allocations, or Node itself. Compare repeated same-host controls
and resource counters before assigning responsibility.

Source SHA-256 digests of each hosted artifact's original `samples.jsonl`
(before projection):

```
032cd95f135fe3ed664e03b7a5d51a3f7437d74b7e3f487f6c6f909044c42b07  bare
bc4541615d130594610b3322e2b229d158ce43e7884aefd6682d26b122cdc756  require-only
7e8317041fcdf3e5f1b03d9478b64d781f65503fb0c201500524d1a4cbc461d2  pending-mixed
9979a5e418cc4160d14c17bd8a8204631052e67e3b076b6cde12f93a3534dce2  async-only
```

## Local paired pilot

The [same-host comparison](../../../diagnostics/rss/README.md) completed
eight fresh processes and 1,600 measured Workers plus 16 warmup Workers on
Linux x64 (Node 24.24.0, glibc 2.41). This run used the exact basic native from
the [release-rehearsal archive](https://github.com/mkusaka/gonapi/actions/runs/53114492555)
`b70d4b91c8b68a9d77da9c2bbe9c3c37522471f99306b3486932e66315a5c5ee`.
It did not use the binary from the hosted table above. See the [plan](pilot-plan.json)
and [both passes](pilot-summary.json). The short fit windows (160 measured
Workers after discarding five rounds), allocator warmup and a shared host
with builds underway make these magnitudes unsuitable for extrapolation.
For example, require-only minus parent-load changed sign between passes
(−80,543 and +16,569 B/Worker).

The [full paired run](paired/README.md) subsequently completed on a clean
runner. The [class-transfer comparison](allocator.md) separates the cost
of the old token from pending work. No slope, passing control or combined
run duration closes the continuous qualification gate.
