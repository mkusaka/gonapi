# Worker allocator controls

These measurements are **not** release builds or continuous qualification.
They complement the [paired Worker study](paired/README.md), where the
mixed workload grew by 139.614 and 48.342 more RSS bytes per Worker than
loading alone in the two orders. That spread is a reason to look at a
different signal, not to average the two differences into a leak rate.

## Five-arm baseline

[Run 53210819422](https://github.com/mkusaka/gonapi/actions/runs/53210819422),
[revision 67bd4c6](https://github.com/mkusaka/gonapi/commit/67bd4c6664f82c33ba44064018e9b00f63082133c22d3e37fbbacc1e18943bde).
Artifact 18432405132, ZIP SHA-256
`099dc93f1e82be0220b03e5cd67f9bdbb2355a254b76bfbb15416ac59eb2d773`.
On one Linux x64 runner: Node v24.24.0, glibc 2.39, Go 1.27.5,
GCC 13.3.0, GOMAXPROCS=2. Five serial fresh processes, 400 rounds
of 100 Worker terminations each (200,000 total). All processes used the
same small native allocator observer. Bare does not load gonapi. Plain
loads the generated addon; instrumented adds Go runtime sampling, which
may perturb the measurement.

OLS slopes on rounds 101–400, **bytes per terminated Worker**. Brackets
show the three successive 100-round slopes for the glibc signal. The last
column is an absolute byte count after 12 seconds of idle time, parent
GC and one `malloc_trim(0)`, all outside the fitted interval.

| Arm | RSS | glibc uordblks | Subintervals | Final glibc uordblks |
| --- | ---: | ---: | --- | ---: |
| plain-bare | 452.26 | 2.58 | [3.29, 2.76, 1.62] | 3,950,384 |
| plain-require-only | 457.11 | 1.93 | [0.79, 1.77, 0.91] | 3,983,344 |
| plain-pending-mixed | 503.40 | 52.42 | [55.81, 52.00, 52.23] | 5,970,960 |
| instrumented-pending-mixed | 524.25 | 52.81 | [54.75, 52.12, 52.60] | 5,988,944 |
| instrumented-require-only | 459.18 | 2.28 | [4.54, 1.84, 1.30] | 3,971,248 |

- Mixed minus require-only: **+50.49** plain and **+50.52** instrumented
  glibc bytes per Worker. Even after the trim, the differences were
  1,987,616 and 2,017,696 bytes respectively.
- The post-measurement wait and GC dropped RSS by about 25 MiB in every
  process. Trimming dropped another 4–6 MiB. Neither operation is a
  proposed change to the addon or the qualification workload.
- The bare RSS trend was almost entirely private dirty anonymous pages,
  even though its glibc in-use signal was small. It is separate from
  the additional mixed-workload signal.

glibc [`mallinfo2` accounting](https://github.com/bminor/glibc/blob/glibc-2.39/malloc/malloc.c#L4829-L4909)
does not identify live user allocations or their owners. In-use bytes
can include allocator overhead and thread-cache entries. A flat count
of [explicit gonapi resources](../../../verification/native-lifecycle.md)
does not cover runtime internals. The raw per-round logs were not
exported. The report uses the uploaded summary and validates its
intervals, work totals, timing and post-round deltas; it is not an
independent refit of raw measurements.
