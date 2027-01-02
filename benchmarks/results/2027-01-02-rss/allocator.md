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

## Separating construction, transfer and pending work

[Run 53216348811](https://github.com/mkusaka/gonapi/actions/runs/53216348811),
[pre-fix revision f4b04f4](https://github.com/mkusaka/gonapi/commit/f4b04f4c6f8c8181a21d3e6e5da99adffac04f9fee46e0ff2c0943a512ac5606).
Artifact 18432378822, ZIP SHA-256
`b307dd3c0da2690701faeceae8a58f9dc7d2e5bc0edf8ad6f8ee8df281accf54`.
Same tool versions as the five-arm comparison. New runner, serial fresh
processes, **200 rounds × 32 Workers × 14 arms = 89,600 terminations**.
Slopes in bytes/Worker use the preselected rounds 101–200 only. Fewer
Workers per arm and a shorter interval make RSS especially variable. Do
not subtract slopes from the earlier runner or assume a constant rate.

`plain` here is the **old** generated External implementation;
`identity` is a separate build of that wrapper with only the transfer
mechanism changed. The last column shows absolute glibc used bytes
after 12 seconds of idle time, parent GC and a trim. The suffix is the
request setting, not the number of aliases: `pending-mixed-9` starts
eight waits and one class operation through one alias. `pending-class-9`
starts nine class operations, with a distinct instance and alias each.
The arms are shown in execution order.

| Arm | RSS | glibc uordblks | Final glibc uordblks |
| --- | ---: | ---: | ---: |
| plain-bare-9 | 754.81 | 16.95 | 3,678,160 |
| plain-pure-js-9 | 222.38 | 15.07 | 3,694,432 |
| plain-require-only-9 | 732.22 | 12.79 | 3,726,016 |
| plain-sync-cgo-9 | 666.10 | 23.58 | 3,723,680 |
| plain-settled-9 | 419.50 | 20.07 | 3,607,568 |
| plain-pending-waits-9 | 599.90 | 10.08 | 3,736,048 |
| plain-class-only-9 | 636.66 | 19.79 | 3,723,232 |
| plain-class-alias-1 | 1071.78 | 65.93 | 4,038,752 |
| plain-class-alias-9 | 1195.18 | 466.95 | 6,593,440 |
| identity-class-alias-9 | 607.18 | 8.57 | 3,735,824 |
| plain-pending-class-9 | 785.89 | 465.16 | 6,689,552 |
| identity-pending-class-9 | 648.59 | 19.19 | 3,737,088 |
| identity-pending-mixed-9 | 125.15 | 3.29 | 3,739,376 |
| plain-pending-mixed-9 | 721.60 | 70.73 | 4,046,944 |

The allocator signal was present with **no asynchronous work**. For nine
ordinary class creations it was 19.79 B/Worker; with nine aliases it was
466.95. One alias with a single construction measured 65.93. Changing the
token reduced the nine-alias slope to 8.57. With nine pending class
operations the corresponding comparison was 465.16 vs 19.19.

Subtracting the final used bytes of the matched identity arm and dividing
by its measured alias count gives 49.61 B/alias (synchronous), 51.26
(nine pending), and 48.06 (mixed). These are **differences between fresh
processes**, not individual allocation sizes. The effect was still present
after idle, GC and trim; the extra slope tracks the transfer path, not
merely a pending Promise. This does not establish a particular upstream
leak or explain Node's separate bare-Worker RSS growth.

[Node 24.24.0's External wrapper](https://github.com/nodejs/node/blob/v24.24.0/src/js_native_api_v8.cc#L833-L878)
uses a weak callback to delete a native allocation. The
[creation path](https://github.com/nodejs/node/blob/v24.24.0/src/js_native_api_v8.cc#L2674-L2699)
creates the wrapper even when no user finalizer was given. gonapi did not
need a native pointer in the token: the originating frame is available in
the active transfer. A private JS object and strict identity preserve the
one-shot constructor protocol without this wrapper.

To repeat the original comparison, check out the pre-fix revision linked
above and run `bash diagnostics/rss/run-allocator.sh NEW_DIRECTORY split`
on a separate idle Linux runner. Use its own script and reader. Its
constructor count covers only synchronous class arms; the alias counters
include both synchronous and pending arms. Current controls count pending
constructors too and compare the **corrected** wrapper to that same
wrapper with Go memory sampling enabled. See the
[diagnostic procedure](../../../diagnostics/rss/README.md).

## Remeasurement after integrating object identity

[Run 53220159621](https://github.com/mkusaka/gonapi/actions/runs/53220159621/job/164808604267),
[revision 825d9444](https://github.com/mkusaka/gonapi/commit/825d94444b3680fc002dc37257a76dc842f07148c97e69f396d0cde7174be9a4).
Artifact 18434856791, ZIP SHA-256
`5bba9f3567a3f2376bbdb0e99c8d793a134ffc83b575406360087aaafde61cc5`.
Same versions (Linux x64, Node 24.24.0, Go 1.27.5, GCC 13.3.0, glibc
2.39, GOMAXPROCS=2) on a **different** disposable runner. This time
both variants used the production generator's corrected return path.
The plain addon used a system compiler, not the release binary. Only the
instrumented variant includes Go memory probes.

The 14 fresh processes each terminated 6,400 Workers (200 × 32; 89,600
total). The fitted interval was rounds 101–200, as before. Slopes are
**bytes per Worker**. The last column is absolute bytes after 12 seconds
of idle time, parent GC and allocator trim.

| Arm | RSS | glibc uordblks | Final glibc uordblks |
| --- | ---: | ---: | ---: |
| plain-bare-9 | 657.89 | 26.20 | 3,684,064 |
| plain-pure-js-9 | 661.35 | 23.05 | 3,694,144 |
| plain-require-only-9 | 748.50 | 2.02 | 3,735,856 |
| plain-sync-cgo-9 | 714.98 | 12.96 | 3,716,560 |
| plain-settled-9 | 247.84 | 15.82 | 3,758,544 |
| plain-pending-waits-9 | 311.55 | 23.72 | 3,748,864 |
| plain-class-only-9 | 661.27 | 11.46 | 3,717,712 |
| plain-class-alias-1 | 972.43 | 16.02 | 3,737,216 |
| plain-class-alias-9 | 468.29 | 16.87 | 3,735,632 |
| instrumented-class-alias-9 | 522.70 | 20.46 | 3,739,184 |
| plain-pending-class-9 | 325.33 | 17.70 | 3,731,488 |
| instrumented-pending-class-9 | 454.99 | 18.59 | 3,729,040 |
| instrumented-pending-mixed-9 | 161.21 | 17.22 | 3,732,816 |
| plain-pending-mixed-9 | 537.07 | -0.09 | 3,739,600 |

The plain glibc slope changed from **466.95 to 16.87** for nine synchronous
aliases, **465.16 to 17.70** for nine pending class operations and
**70.73 to −0.09** for the single alias in the mixed case. In the new
run, the slope with nine aliases (16.87) was similar to one (16.02).
The old excess that scaled with the alias count was not reproduced.
After idle, GC and trim, the old-minus-new differences per measured alias
were 49.61, 51.36 and 48.02 bytes respectively. These comparisons are
consistent with the earlier **same-runner** isolated token substitution.
Do not interpret the small negative estimate as recovering memory per
operation, or any difference as an exact allocation size.

This does not remove the [separate bare-Worker RSS effect](bare-pages.md).
Process RSS varies substantially across arms; it is not interchangeable
with the glibc in-use signal. The published artifact contains summaries
and hashes rather than raw samples. The ZIP digest, build metadata,
work counts, measurement windows and post-round arithmetic were verified;
the original slopes cannot be independently refitted from summaries.
