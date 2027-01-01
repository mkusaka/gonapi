# Bare-Worker virtual memory mapping diagnostic (Linux)

This is a separate, no-addon experiment. It does not modify or qualify the
production binary, and does not give duration credit to the uninterrupted
24-hour test. The earlier paired controls saw approximately 440 B/Worker of
parent-process RSS growth in both bare passes, with no gonapi loaded. A
mapping-level diagnostic can test whether this pattern is associated with
resident pages in anonymous writable mappings while virtual size changes
little. It cannot establish which allocator owns those mappings.

## How to run

For a separate hosted job in [RSS controls](../../.github/workflows/rss-controls.yml),
check the optional bare-pages input or put `[worker-pages]` in the head
commit message of a matching push. Only fixed-label mapping aggregates,
runtime details and digests are uploaded, not raw maps or addresses.

Use a separate, idle Linux runner, **not** a host running qualification:

```sh
node --test diagnostics/rss/worker-smaps.test.cjs
env -u NODE_OPTIONS node --expose-gc diagnostics/rss/worker-smaps.cjs \
  --rounds 400 --workers 100 --group 4 --sample-every 10 > worker-smaps.jsonl
```

The first command uses only synthetic text, does not read host `/proc`, and
does not create Workers. The second is the actual measurement: two warmup
Workers and 40,000 measured bare Worker terminations, four at a time, in a
fresh process. Every Worker keeps an idle message port, signals readiness and
must exit via termination. No gonapi, observer addon, preloaded module or
native profiler is loaded. Keep Node version, OS/libc, group and round count
equal to the controls when comparing measurements.

By default explicit GC follows every work round, matching the earlier bare
control. The full `/proc/self/smaps` mapping list is sampled after warmup, at
round 1, every tenth round, and at the final round. Reading the whole list is
more intrusive than `smaps_rollup`; do not equate the numeric slopes with the
prior driver without matching experiments. `--no-round-gc` permits a
distinct no-explicit-GC run; do not combine its samples with a GC run.

After the final work round the immediate sample is reused for idle t=0; no
more Workers, explicit GC or allocator trim are performed. Other observations
target 2, 6, 8, 10, 12 and 20 seconds since that final reading started. The
actual `idleElapsedMs` and `captureMs` are included: these are observations
at selected times, not exact timers. Ordinary engine GC and runtime release
can still occur. Each observation itself runs JS and reads `/proc`.

## Mapping aggregates and units

The JSONL output contains sanitized aggregate values only; neither addresses,
inodes, mapping names, hostnames nor paths are emitted. Check for `complete`
and seven `post-idle` events before using a run. Each memory sample contains:

- `processMemory`: Node's process RSS and main-isolate heap/external counters.
- `v8`: the parent isolate's heap physical/used/total bytes, malloced memory
  and context counts, **not** a sum of terminated Worker isolates.
- `smaps.totals`: count of mapped VMA segments and their summed byte values.
- `smaps.byPermission`: disjoint totals by the permission/share string (for
  example `rw-p`, `r-xp`, `---p`). `zeroRssMappings` and `zeroRssSizeBytes`
  separately count VMA segments with RSS zero and their virtual size.
- `smaps.groups`: one disjoint origin × permissions × VMA-size-bin group
  per mapping. Origins are anonymous, anonymous-shmem, heap, stack,
  file, kernel-special, or other. Size bins have exclusive lower and inclusive
  upper bounds (except the first): 0–64 KiB, 64–256 KiB, 256 KiB–1 MiB,
  1–4 MiB, 4–8 MiB, 8–16 MiB, 16–64 MiB and >64 MiB. The bin is **virtual
  mapping size**, not requested allocation size.
- `smaps.adjacentAnonymousPrivateSpans`: a supplemental, overlapping view,
  not an additional portion of the process total. Consecutive address-adjacent
  anonymous-private `rw-p` and `---p` VMAs with identical anonymous labels
  are grouped transiently; only runs containing both permissions are kept.
  Aggregates report the combined size bin, permission transition shape
  (`rw-to-reserved`, `reserved-to-rw` or `alternating`), count of spans and
  separate `readWrite`/`inaccessible` totals. No stable address identity is
  kept or exported. A contiguous span is a **heuristic for a possible
  reservation**, not proof of one allocation or its owner.

All summed smaps byte fields (`Rss`, `Size`, `Anonymous`, `Private_Dirty`,
`Pss`, etc.) are converted from kernel KiB to bytes. A missing optional
field is null, not zero. A complete sample may lack a group because it has
no matching mappings. File-private mappings may contain anonymous COW pages;
conversely the `[stack]` label is not a complete count of thread stacks.
Changing permissions may split/merge VMAs without changing resident bytes.
The counters overlap; do not sum RSS, anonymous RSS, PSS, or parent JS heap
values as if they represented disjoint ownership. Separate reads of smaps,
RSS and V8 heap statistics are not an atomic snapshot.

## Interpreting a result

Use **actual completed Workers** as the regression denominator, excluding
warmup, and actual elapsed time for the idle observations. For example,
440 B/Worker × 30,000 Workers in the previous 101–400 fit window is a fitted
trend of approximately 12.6 MiB over that measured window, not the observed
endpoint delta. At 100 Workers/round that is about 44,000 B/round. The earlier
bare paired processes measured 40,000 Workers in 574–578 seconds each,
roughly 69–70 Workers/sec including warmup. Do not extrapolate that rate or
memory trend to hours, a different Worker rate or the qualification workload.

Example inspection of a complete default run (Python 3.11+, no raw maps):

```sh
python3 - <<'PY'
import json, statistics
with open('worker-smaps.jsonl') as f:
    records = [json.loads(line) for line in f]
assert records[-1]['event'] == 'complete' and records[-1]['workers'] == 40000
rounds = [r for r in records if r['event'] == 'round' and 101 <= r['round'] <= 400]
assert [r['round'] for r in rounds] == list(range(110, 401, 10))

def group_sum(sample, permissions, field):
    values = [g[field] for g in sample['smaps']['groups']
              if g['kind'] == 'anonymous' and g['permissions'] == permissions]
    return None if any(v is None for v in values) else sum(values)

def measurements(sample):
    return {
        'process_rss': sample['processMemory']['rss'],
        'smaps_anon': sample['smaps']['totals']['Anonymous'],
        'anon_rw_rss': group_sum(sample, 'rw-p', 'Rss'),
        'anon_rw_size': group_sum(sample, 'rw-p', 'Size'),
        'anon_inaccessible_size': group_sum(sample, '---p', 'Size'),
        'zero_rss_size': sample['smaps']['totals']['zeroRssSizeBytes'],
        'parent_v8_physical': sample['v8']['total_physical_size'],
    }

x = [r['workers'] for r in rounds]
for key in measurements(rounds[0]['sample']):
    values = [measurements(r['sample'])[key] for r in rounds]
    print(key, 'B/Worker', None if any(v is None for v in values)
          else statistics.linear_regression(x, values).slope)

idle = [r for r in records if r['event'] == 'post-idle']
assert [r['targetIdleMs'] for r in idle] == [0, 2000, 6000, 8000, 10000, 12000, 20000]
baseline = measurements(idle[0]['sample'])
for r in idle:
    after = measurements(r['sample'])
    print('idle actual ms', r['idleElapsedMs'], 'delta bytes',
          {k: None if after[k] is None or v is None else after[k] - v for k, v in baseline.items()})
PY
```

If `rw-p` anonymous resident/dirty bytes grow while inaccessible/reserved
virtual bytes shrink with stable total virtual size, the reservation-to-
writable-pages hypothesis becomes more plausible. If the same region-size
class also changes during the no-explicit-GC idle interval, compare its
timing to the parent V8 physical counter. Neither observation alone
distinguishes V8 reservations, thread-stack/cache reuse, another runtime
allocator, or unrelated adjacent mappings. A plateau or drop in 20 seconds
does not prove absence of a leak; continued growth does not prove one either.
