# Comparing bare Worker reservations across Node LTS versions

**On Node 24.24.0, one continuously observed 256 MiB reservation gained
448.046 resident bytes per Worker.** This was plain Node with no gonapi
or profiler addon. The result is consistent with the
[V8 builtin dispatch-handle leak](https://github.com/v8/v8/commit/188ccbc3fc5c562612fe50f102cc902be38bc159):
28 handles × 16 bytes predicts 448 bytes per new isolate.
The [source comparison](bare-pages.md#why-compare-node-versions) explains
why this is a candidate cause, not proof of a mapping's owner.

[Run 53228330660](https://github.com/mkusaka/gonapi/actions/runs/53228330660/job/164835180216)
used **one** Linux x64 runner, glibc 2.39 and three fresh processes in
the order below. Each terminated two warmup Workers, then 100 rounds
of 100 Workers in groups of four, with explicit parent GC at each round
boundary. The [predefined fit](../../../diagnostics/rss/README.md#runtime-reservations)
uses rounds 11–100, inclusive. Slopes are in bytes per measured Worker.

| Node | V8 reported by the process | Exact range: writable RSS | Whole-process RSS |
| --- | --- | ---: | ---: |
| 22.24.0 | 12.4.254.21-node.57 | not observed | 465.002 |
| 24.24.0 | 13.6.233.17-node.66 | **448.046** | 5107.003 |
| 26.15.1 | 14.6.202.34-node.59 | not observed | 823.388 |

These short whole-process fits include unrelated allocations and transient
effects such as [delayed page release](bare-pages.md). They are **not** rates
to extrapolate over a day. The runtimes differ in much more than one patch.
The experiment gives neither duration credit nor a reason to subtract any
bytes from the 256 MiB RSS-growth limit for the [release candidate](../../../docs/candidate.md).

## What moved

- Node 24's process-local span 3 matched the same anonymous boundaries
  from startup through all 100 measured rounds. Its read-only prefix was
  64 KiB. Writable size and writable RSS both went from 192 KiB after
  warmup to 4,544 KiB: **+4.25 MiB** in 68 increments of 64 KiB, never a
  decrease. The inaccessible part shrank by the same amount; the total
  reservation size did not change. The resident growth was anonymous
  and private dirty. The 11–100 fit of writable size, writable RSS and
  total span RSS was identical; the inaccessible size slope was −448.046.
- Neither 22 nor 26 showed the exact range, a 256 MiB range lacking a
  recognized prefix, or a 256 MiB minus 64 KiB range. An absent geometry
  is **not** a measured zero. In 26 a *different* 256 MiB **plus** 16 KiB
  span had a 64 KiB read-only prefix and 16 KiB-aligned boundaries. Its
  writable size stayed at 128 KiB and writable RSS at 80 KiB in all 102
  observations, including startup and warmup. [V8's reservation](https://github.com/nodejs/node/blob/v26.15.1/deps/v8/src/common/segmented-table-inl.h#L82-L98)
  has a specified size; grouping adjacent mappings may merge unrelated
  allocations. Do not recategorize the near match as an exact control.

All three processes reported pointer compression, shared compression cage,
sandbox and external code space disabled in `process.config.variables`.
None exposed `v8_enable_leaptiering` or `v8_enable_static_roots` there;
these two flags remain **unknown** for the measured executables. The
upstream build defaults are separate source evidence. A same-version
build before and after only the V8 fix, or direct ownership counters,
would provide a stronger attribution test.

## Refit the observed Node 24 series

The 100 values below are the complete measured writable-size series
in 64 KiB units, excluding startup and warmup. Writable RSS had the same
values. Python 3.10+ reproduces 448.046 B/Worker in the primary window,
447.941 overall, and 447.009 and 447.959 in the two shorter windows.

As a separate check, fix the rate at the source prediction, 448, and
allow one constant phase offset for segment rounding. A single offset
in [197376, 198144) bytes reproduces **all 100** step values. The phase
was fitted after observation, not predicted or used as an acceptance gate.

```python
from statistics import linear_regression

# Each entry is one sample, not the increment from its predecessor.
segments = [
    3, 4, 5, 5, 6, 7, 7, 8, 9, 9, 10, 11, 11, 12, 13, 13, 14, 15, 16, 16,
    17, 18, 18, 19, 20, 20, 21, 22, 22, 23, 24, 24, 25, 26, 26, 27, 28, 28, 29, 30,
    31, 31, 32, 33, 33, 34, 35, 35, 36, 37, 37, 38, 39, 39, 40, 41, 41, 42, 43, 44,
    44, 45, 46, 46, 47, 48, 48, 49, 50, 50, 51, 52, 52, 53, 54, 54, 55, 56, 57, 57,
    58, 59, 59, 60, 61, 61, 62, 63, 63, 64, 65, 65, 66, 67, 67, 68, 69, 70, 70, 71,
]
assert len(segments) == 100
x = list(range(100, 10_001, 100))
y = [n * 65_536 for n in segments]
for start, end in [(11, 100), (1, 100), (11, 55), (56, 100)]:
    w = slice(start - 1, end)
    print(start, end, round(linear_regression(x[w], y[w]).slope, 3))
steps = [b - a for a, b in zip(segments, segments[1:])]
assert steps.count(0) == 31 and steps.count(1) == 68
offsets = [size - 448 * count for count, size in zip(x, y)]
lo, hi = max(offsets), min(offsets) + 65_536
assert (lo, hi) == (197_376, 198_144)
assert all((448 * n + lo) // 65_536 == s for n, s in zip(x, segments))
```

## Provenance

- [Measurement revision](https://github.com/mkusaka/gonapi/commit/eb2f1a438e673f42ef4adc2eab3215aff35766a53ae11b2abc21c3e0ba807e15).
  The [artifact](https://github.com/mkusaka/gonapi/actions/runs/53228330660/artifacts/18438151698)
  is time-limited. ZIP SHA-256: `6e8ee826f3953d3e17c350116030c9c206168edc831918a42531eed871aca1a2`.
- Checked all six ZIP entries, the three JSONL digests, completion,
  104 records per file, span identity continuity, size/permission
  accounting and the reported runtime versions. Two offline readers
  agreed on the primary result. JSONL SHA-256 by Node version:
  - 22.24.0: `032653b0fc193f25b12f665205e6435f5d51a375fa730faa33f17214559686ca`
  - 24.24.0: `0179a24c01d8394a5ad57c3c4a3e4706342e84c2a16888724a0517ad3cdc1bdc`
  - 26.15.1: `44f7c60a8094b287a90d67e1fa361fe8a68a7796b13f4efb01129c1fb408d18e`
