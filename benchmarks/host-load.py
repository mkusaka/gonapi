#!/usr/bin/env python3
"""Allowlisted Linux load counters. No hostname, PID, paths, or environment dump."""
import json
import os
import sys
import time
from pathlib import Path


def cpu_stats():
    keys = ("user", "nice", "system", "idle", "iowait", "irq", "softirq",
            "steal", "guest", "guest_nice")
    first = Path("/proc/stat").read_text().splitlines()[0].split()
    assert first[0] == "cpu"
    return dict(zip(keys, map(int, first[1:]), strict=True))


def psi():
    path = Path("/proc/pressure/cpu")
    if not path.exists():
        return None
    out = {}
    for row in path.read_text().splitlines():
        kind, *pairs = row.split()
        assert kind in ("some", "full")
        vals = {}
        for pair in pairs:
            key, val = pair.split("=")
            assert key in ("avg10", "avg60", "avg300", "total")
            vals[key] = int(val) if key == "total" else float(val)
        out[kind] = vals
    return out


def cgroup():
    # Unified cgroup counters may not be exposed at this mount's root.
    # Do not report a raw /proc/self/cgroup path or naming metadata.
    try:
        quota, period = Path("/sys/fs/cgroup/cpu.max").read_text().split()
        stats = dict(row.split() for row in Path("/sys/fs/cgroup/cpu.stat").read_text().splitlines())
        keys = ("usage_usec", "user_usec", "system_usec", "nr_periods",
                "nr_throttled", "throttled_usec")
        return {"quotaUs": None if quota == "max" else int(quota),
                "periodUs": int(period),
                **{k: int(stats[k]) for k in keys if k in stats}}
    except (FileNotFoundError, PermissionError):
        return None


def sample(phase):
    return {"phase": phase, "monotonicNs": time.monotonic_ns(),
            "logicalCpus": os.cpu_count(), "affinityCpus": len(os.sched_getaffinity(0)),
            "clockTicksPerSecond": os.sysconf("SC_CLK_TCK"),
            "loadAverage": list(os.getloadavg()), "cpuTicks": cpu_stats(),
            "cpuPressure": psi(), "cgroupRootCpu": cgroup()}


if __name__ == "__main__":
    assert len(sys.argv) == 2
    print(json.dumps(sample(sys.argv[1]), allow_nan=False))
