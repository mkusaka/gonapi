#!/usr/bin/env python3
"""Read-only validation of a repeated native benchmark artifact, with no code loading."""
import argparse
import hashlib
import json
import math
from pathlib import Path
import re
from statistics import median
import subprocess
from zipfile import ZipFile

LABELS = ["gonapi", "napi-go", "napi-rs"]
SIZES = [
    ("noop", 30000), ("add", 15000), ("echo16", 31250), ("echo1024", 488),
    ("echo65536", 64), ("copyBytes", 128), ("copyView", 128), ("read", 2500),
    ("makeUser", 2500), ("readMany64", 128), ("makeMany64", 128),
    ("readMany1024", 16), ("makeMany1024", 16), ("xor65536", 16),
    ("xor1048576", 8), ("xorInPlace65536", 16), ("xorInPlace1048576", 8),
]
ASYNC = [("doubleAsync", 1), ("doubleAsync", 64), ("setImmediate", 0),
         ("setImmediate", 1), ("setImmediate", 64)]
CANDIDATE = "825d94444b3680fc002dc37257a76dc842f07148c97e69f396d0cde7174be9a4"
REVISION = "cdd98fd1edf27dc80923e8ddb09f1903775f3fcf9fa94b46b73ad193776af7e9"
FIXTURES = [
    "benchmarks/run.cjs", "benchmarks/report.cjs", "benchmarks/isolated.cjs",
    "benchmarks/async.cjs", "benchmarks/async-matrix.cjs", "benchmarks/startup.cjs",
    "benchmarks/baseline/main.go", "benchmarks/baseline/go.mod", "benchmarks/baseline/go.sum",
    "benchmarks/napi-rs/Cargo.toml", "benchmarks/napi-rs/Cargo.lock",
    "benchmarks/napi-rs/src/lib.rs", "benchmarks/napi-rs/build.rs",
]
MANIFEST_SHA256 = "7dac785ec34484ee23d89eac3ef2e65ebea92336dc03c310d5a57d866c916787"
EXPECTED_FILES = {"metadata.json", "host-load.jsonl", "interleaved.jsonl", "isolated.jsonl",
                  "async.jsonl", "startup.jsonl", "interleaved-summary.md",
                  "isolated-summary.md", "sha256.txt"}


def sha(raw):
    return hashlib.sha256(raw).hexdigest()


def lines(raw):
    assert raw.endswith(b"\n")
    return [json.loads(line) for line in raw.splitlines()]


def num(x):
    return type(x) in (float, int) and math.isfinite(x)


def integer(x):
    return type(x) is int and x >= 0


def round_js_positive(value):
    assert value > 0
    return math.floor(value + 0.5)


def sync(raw, runs, mode):
    records = lines(raw)
    blocklen = len(SIZES) + 1
    assert len(records) == runs * blocklen
    assert records[0]["node"] == "v24.24.0" and records[0]["platform"] == "linux"
    assert records[0]["arch"] == "x64" and records[0]["implementations"] == LABELS
    assert re.fullmatch(r"[A-Za-z0-9 .()@+_:-]+", records[0]["cpu"])
    keys = {"node", "platform", "arch", "cpu", "implementations"}
    if mode == "isolated":
        keys.add("mode")
        assert records[0]["mode"] == "isolated-process"
    assert set(records[0]) == keys
    rows = {name: [] for name, _ in SIZES}
    count = 0
    for i in range(runs):
        h, *cases = records[i*blocklen:(i+1)*blocklen]
        assert h == records[0]
        assert [(r["name"], r["count"]) for r in cases] == SIZES
        for r in cases:
            assert set(r) == {"name", "count", "medianNs", "samples"}
            assert len(r["samples"]) == len(r["medianNs"]) == len(LABELS)
            for batch, value in zip(r["samples"], r["medianNs"]):
                assert len(batch) == 9 and all(num(n) and n > 0 for n in batch)
                assert round_js_positive(median(batch)) == value
                count += 9*r["count"]
            rows[r["name"]].append(r["medianNs"])
    result = {}
    for name, samples in rows.items():
        medians = [median([s[i] for s in samples]) for i in range(3)]
        item = {"mediansNs": dict(zip(LABELS, medians)), "processMedianRangesNs": {
            label: [min(s[i] for s in samples), max(s[i] for s in samples)]
            for i,label in enumerate(LABELS)}}
        for i, label in enumerate(LABELS[1:], 1):
            ratios = [s[i]/s[0] for s in samples]
            item[label] = {"ratioOfMedians": medians[i]/medians[0],
                           "withinRunRatioRange": [min(ratios), max(ratios)],
                           "gonapiWins": sum(s[0] < s[i] for s in samples),
                           "ties": sum(s[0] == s[i] for s in samples)}
        result[name] = item
    return {"header": records[0], "runs": runs, "timedNativeCallsTotal": count,
            "medianWinsByBaseline": {label: sum(v[label]["ratioOfMedians"] > 1 for v in result.values())
                                     for label in LABELS[1:]},
            "cases": result}


def async_results(raw, runs):
    header, *records = lines(raw)
    assert header == {"node":"v24.24.0","platform":"linux","arch":"x64",
                      "runs":runs,"mode":"isolated-process"}
    assert [(r["implementation"], r["name"], r["width"]) for r in records] == [
        (label,name,width) for label in LABELS for name,width in ASYNC]
    result = {label:{} for label in LABELS}
    for r in records:
        assert set(r) == {"implementation", "name", "width", "medians", "processSamples"}
        processes = r["processSamples"]
        assert len(processes) == runs
        for p in processes:
            assert (p["name"], p["width"]) == (r["name"], r["width"])
            if r["name"] == "doubleAsync":
                assert set(p) == {"name","width","count","rounds","medianNsPerCall","samplesNsPerCall"}
                assert p["count"] == 1024 and p["rounds"] == 7 and len(p["samplesNsPerCall"]) == 7
                assert all(integer(n) for n in p["samplesNsPerCall"])
                assert median(p["samplesNsPerCall"]) == p["medianNsPerCall"]
                keys = ["medianNsPerCall"]
            else:
                keys = ["p50Ns","p95Ns","p99Ns","maxNs"]
                assert set(p) == {"name","width","probes",*keys}
                assert p["probes"] == 128 and [p[k] for k in keys] == sorted(p[k] for k in keys)
            assert all(integer(p[k]) for k in keys)
        assert r["medians"] == {k:median(p[k] for p in processes) for k in keys}
        result[r["implementation"]][f'{r["name"]}:{r["width"]}'] = r["medians"]
    return {"processRunsPerImplementation":runs,"results":result}


def startup(raw, binaries):
    header, *rows = lines(raw)
    assert header == {"node":"v24.24.0","platform":"linux","arch":"x64"}
    assert [r["implementation"] for r in rows] == LABELS
    result = {}
    for r in rows:
        assert set(r) == {"implementation","binaryBytes","medians","samples"}
        assert r["binaryBytes"] == binaries[r["implementation"]]["bytes"]
        assert len(r["samples"]) == 9
        keys = {"loadMs","readyMs","rssGrowth","subprocessMs"}
        for s in r["samples"]:
            assert set(s) == keys and all(num(v) for v in s.values())
            assert 0 <= s["loadMs"] <= s["readyMs"] <= s["subprocessMs"]
        assert r["medians"] == {k:median(s[k] for s in r["samples"]) for k in keys}
        result[r["implementation"]] = r["medians"]
    return {"samplesPerImplementation":9,"results":result}


def cpu_interval(a, b):
    total = 0
    delta = {}
    for key in ("user","nice","system","idle","iowait","irq","softirq","steal"):
        v = b["cpuTicks"][key]-a["cpuTicks"][key]
        assert v >= 0
        delta[key] = v
        total += v
    assert total > 0
    elapsed = (b["monotonicNs"]-a["monotonicNs"])/1e9
    assert elapsed > 0
    pressure = None
    if a["cpuPressure"] is not None and b["cpuPressure"] is not None:
        pressure = {}
        for kind in set(a["cpuPressure"]) & set(b["cpuPressure"]):
            v = b["cpuPressure"][kind]["total"]-a["cpuPressure"][kind]["total"]
            assert v >= 0
            pressure[kind] = v / elapsed / 10000
    return {"elapsedSeconds":elapsed,
            "busyExcludingStealPercent":100*(total-delta["idle"]-delta["iowait"]-delta["steal"])/total,
            "idlePercent":100*delta["idle"]/total,
            "iowaitPercent":100*delta["iowait"]/total,
            "stealPercent":100*delta["steal"]/total,
            "cpuPressure":pressure, "startLoad":a["loadAverage"], "endLoad":b["loadAverage"]}


def loads(raw, runs):
    records = lines(raw)
    phases = ["pre-idle"]+[f"interleaved-{i}" for i in range(1,runs+1)]+["isolated","async","startup","post-idle"]
    assert [r["phase"] for r in records] == [p+"-"+end for p in phases for end in ("start","end")]
    for r in records:
        assert set(r) == {"phase","monotonicNs","logicalCpus","affinityCpus",
                         "clockTicksPerSecond","loadAverage","cpuTicks","cpuPressure","cgroupRootCpu"}
        assert all(integer(r[k]) and r[k]>0 for k in ("monotonicNs","logicalCpus","affinityCpus","clockTicksPerSecond"))
        assert [num(x) and x>=0 for x in r["loadAverage"]] == [True]*3
        assert set(r["cpuTicks"]) == {"user","nice","system","idle","iowait","irq","softirq","steal","guest","guest_nice"}
        assert all(integer(n) for n in r["cpuTicks"].values())
        if r["cpuPressure"] is not None:
            assert set(r["cpuPressure"]) <= {"some","full"}
            for d in r["cpuPressure"].values():
                assert set(d)=={"avg10","avg60","avg300","total"} and all(num(v) and v>=0 for v in d.values())
        if r["cgroupRootCpu"] is not None:
            assert set(r["cgroupRootCpu"]) <= {"quotaUs","periodUs","usage_usec","user_usec",
                                               "system_usec","nr_periods","nr_throttled","throttled_usec"}
            assert all(v is None or integer(v) for v in r["cgroupRootCpu"].values())
    assert all(a["monotonicNs"]<b["monotonicNs"] for a,b in zip(records,records[1:]))
    assert len({(r["logicalCpus"],r["affinityCpus"],r["clockTicksPerSecond"]) for r in records})==1
    return {"logicalCpus": records[0]["logicalCpus"], "affinityCpus":records[0]["affinityCpus"],
            "intervals":{p:cpu_interval(a,b) for p,a,b in zip(phases,records[::2],records[1::2],strict=True)}}


def main():
    p=argparse.ArgumentParser()
    p.add_argument("archive",type=Path)
    p.add_argument("--sha256",help="independent ZIP digest (required for archive input)")
    p.add_argument("--source-repo",type=Path,required=True)
    p.add_argument("--revision",default=REVISION)
    args=p.parse_args()
    if args.archive.is_dir():
        assert args.sha256 is None
        raw={f:(args.archive/f).read_bytes() for f in EXPECTED_FILES}
        # The complete exported checksum manifest is pinned independently
        # in this committed reader, and the directory files must match it.
        assert sha(raw["sha256.txt"]) == MANIFEST_SHA256
    else:
        assert args.sha256 is not None
        assert sha(args.archive.read_bytes())==args.sha256.lower().removeprefix("sha256:")
        with ZipFile(args.archive) as z:
            assert sorted(z.namelist())==sorted(EXPECTED_FILES)
            assert z.testzip() is None
            raw={f:z.read(f) for f in EXPECTED_FILES}
    entries=dict((file, digest) for digest,file in [line.split() for line in raw["sha256.txt"].decode().splitlines()])
    assert set(entries)==EXPECTED_FILES-{"sha256.txt"}
    assert all(sha(raw[f])==d for f,d in entries.items())
    m=json.loads(raw["metadata.json"])
    assert set(m)=={"diagnosticOnly","candidate","measurementRevision","runsPerMode","startupRunsPerImplementation",
                   "node","go","rust","cc","libc","gomaxprocs","napiGo","napiRs","compiler","goflags","fixtureSha256","binaries"}
    assert m["diagnosticOnly"] is True and m["candidate"]==CANDIDATE and m["measurementRevision"]==args.revision
    assert m["node"]=="v24.24.0" and m["go"]=="go1.27.5" and m["rust"].startswith("rustc 1.101.0 ")
    assert m["napiGo"]=="0.1.0" and m["napiRs"]=="3.18.0" and m["gomaxprocs"]==2
    assert m["startupRunsPerImplementation"]==9 and m["compiler"]=="system" and m["goflags"]=="-trimpath"
    assert set(m["binaries"])==set(LABELS)
    for d in m["binaries"].values():
        assert set(d)=={"sha256","bytes"} and re.fullmatch("[0-9a-f]{64}",d["sha256"]) and integer(d["bytes"]) and d["bytes"]>0
    assert set(m["fixtureSha256"])==set(FIXTURES)
    for f in FIXTURES:
        blob=subprocess.check_output(["git","-C",str(args.source_repo),"show",CANDIDATE+":"+f])
        assert sha(blob)==m["fixtureSha256"][f]
    runs=m["runsPerMode"]
    assert runs==9
    sync_data={mode:sync(raw[mode+".jsonl"],runs,mode) for mode in ("isolated","interleaved")}
    assert sync_data["isolated"]["header"]["cpu"]==sync_data["interleaved"]["header"]["cpu"]
    result={"archiveSha256":args.sha256,"files":entries,"metadata":m,"sync":sync_data,
            "async":async_results(raw["async.jsonl"],runs),"startup":startup(raw["startup.jsonl"],m["binaries"]),
            "hostLoad":loads(raw["host-load.jsonl"],runs)}
    print(json.dumps(result,indent=2,allow_nan=False))

if __name__=="__main__":
    main()
