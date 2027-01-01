"""Check a paired control's exported plan and summary, not underlying raw data."""
import argparse
import json
import math
from pathlib import Path
import re

CASES = ['bare', 'parent-load', 'require-only', 'pending-mixed']
CONFIG = {'smoke': (2, 4, 0), 'pilot': (25, 8, 5), 'full': (400, 100, 100)}
SLUG = re.compile(r'[0-9a-f]{64}')


def validate(plan, summary, transcript_digests=None):
    profile = plan['profile']
    rounds, workers, discard = CONFIG[profile]
    count = rounds * workers
    order = [CASES, list(reversed(CASES))]
    assert plan['diagnosticOnly'] is True and summary['diagnosticOnly'] is True
    assert plan['node'] == 'v24.24.0' and plan['platform'] == 'linux' and plan['arch'] == 'x64'
    assert summary['profile'] == profile
    assert plan['config'] == dict(rounds=rounds, workers=workers, discard=discard)
    assert plan['order'] == order
    assert plan['gomaxprocs'] == 2 and plan['nodeOptionsCleared'] is True
    for key in ('addonSha256', 'driverSha256', 'harnessSha256'):
        assert SLUG.fullmatch(plan[key])
    assert len(summary['runs']) == 2
    total = 0
    for i, (run, expected) in enumerate(zip(summary['runs'], order), 1):
        assert run['pass'] == i
        controls = run['controls']
        assert [r['name'] for r in controls] == expected
        by = {r['name']: r for r in controls}
        for row in controls:
            assert row['workers'] == count
            total += count
            assert type(row['elapsedMs']) is int and row['elapsedMs'] > 0
            assert math.isfinite(row['peakGrowthMiB']) and math.isfinite(row['finalGrowthMiB'])
            assert 0 <= row['peakGrowthMiB'] <= 256
            assert row['finalGrowthMiB'] <= row['peakGrowthMiB']
            for key in ('rssBytesPerWorker', 'heapBytesPerWorker', 'anonymousBytesPerWorker'):
                value = row[key]
                if profile == 'smoke':
                    assert value is None
                else:
                    assert value is None and key == 'anonymousBytesPerWorker' or math.isfinite(value)
        deltas = run['incrementalRssBytesPerWorker']
        assert set(deltas) == {f'{b} minus {a}' for a, b in zip(CASES, CASES[1:])}
        for a, b in zip(CASES, CASES[1:]):
            lhs, rhs = by[a]['rssBytesPerWorker'], by[b]['rssBytesPerWorker']
            reported = deltas[f'{b} minus {a}']
            if profile == 'smoke':
                assert reported is None
            else:
                assert math.isclose(reported, rhs - lhs, rel_tol=1e-12, abs_tol=1e-12)
    if transcript_digests is not None:
        names = set()
        for line in transcript_digests.strip().splitlines():
            digest, filename = line.split()
            assert SLUG.fullmatch(digest) and filename not in names
            names.add(filename)
        assert names == {f'./{i}-{name}.jsonl' for i, arms in enumerate(order, 1) for name in arms}
    return total


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('folder', nargs='?', type=Path, default=Path(__file__).parent)
    args = parser.parse_args()
    root = args.folder
    plan, summary = [json.loads((root / name).read_text()) for name in ('plan.json', 'summary.json')]
    result = validate(plan, summary, (root / 'transcript-sha256.txt').read_text())
    assert plan['profile'] == 'full'
    print(f'Validated plan and summary consistency: {result:,} measured Workers in eight serial processes.')
    print('Transcript digests identify the underlying logs; logs themselves were not exported.')


if __name__ == '__main__':
    main()
