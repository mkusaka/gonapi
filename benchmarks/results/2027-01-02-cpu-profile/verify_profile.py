#!/usr/bin/env python3
"""Read-only validation and summaries of CPU diagnostic aggregate artifact."""
import argparse, collections, hashlib, json, math, re
from pathlib import Path
from statistics import median
from zipfile import ZipFile
LABELS=("gonapi","napi-go","napi-rs","gonapi-probe","napi-go-probe")
BASE=(("noop",500000,1),("xor-default",256,1))
CONTROL=(("borrow-empty",500000,1),("borrow-1MiB",500000,1),("timed-default",256,1))
ALIGNED=tuple((f"{name}-aligned-{offset}",count,mult)
              for offset in (0,16,32,48) for name,count,mult in (
                  ("xor",256,1),("timed",256,1),("repeat33",8,33)))
MANIFEST_SHA256="7662073cf77cf1e265b6d48ced9175ca2aa873dc675d99a12cc067c8d2f42f12"
FILES={"metadata.json","measurements.jsonl","go-work.jsonl","go-profiles.jsonl",
       "node-profiles.jsonl","native-profiles.jsonl","sha256.txt"}
CANDIDATE="825d94444b3680fc002dc37257a76dc842f07148c97e69f396d0cde7174be9a4"
REVISION="d55791719de71645e1c417aace35363fa6777829b7d75386df2d93b2f2133d14"

def uint(v):return type(v) is int and v>=0
def num(v):return type(v) in (float,int) and math.isfinite(v) and v>=0
def sha(b):return hashlib.sha256(b).hexdigest()
def rows(b):
    assert b.endswith(b"\n")
    return [json.loads(x) for x in b.splitlines()]
def alignment(v):return v is None or uint(v) and v<64

def measurement(raw):
    records=rows(raw)
    assert [x["label"] for x in records]==[LABELS[(r+o)%5] for r in range(5) for o in range(5)]
    by=collections.defaultdict(list)
    for x in records:
        assert set(x)=={"label","mode","data"} and x["mode"]=="measure"
        probe=x["label"].endswith("-probe")
        schema=BASE+CONTROL+ALIGNED if probe else BASE
        assert tuple((r["name"],r["count"],r["multiplier"]) for r in x["data"])==schema
        for r in x["data"]:
            assert set(r)=={"name","count","multiplier","samplesNs","innerNs","alignment"}
            a=r["samplesNs"]
            cnt=r["count"]*r["multiplier"]
            assert len(a)==9 and all(num(v) and v>0 for v in a)
            assert alignment(r["alignment"])
            if "-aligned-" in r["name"]:
                assert r["alignment"]==int(r["name"].split("-")[-1])
            elif r["name"] in ("noop","borrow-empty") or not probe:
                assert r["alignment"] is None
            else:
                assert r["alignment"] is not None
            inner=r["innerNs"]
            if r["name"].startswith("timed"):
                assert len(inner)==9 and all(num(v) and v<=u for v,u in zip(inner,a))
                diff=median([u-v for v,u in zip(inner,a)])
            else:
                assert inner is None
                diff=None
            by[(x["label"],r["name"])].append({"outerNs":median(a),
                "innerNs":median(inner) if inner is not None else None,
                "outerMinusInnerNs":diff,"alignment":r["alignment"],
                "timedTransformOrCalls":cnt*9})
    result={}
    for (label,name),s in by.items():
        assert len(s)==5
        d={"outerNsMedian":median(v["outerNs"] for v in s),
           "outerNsRange":[min(v["outerNs"] for v in s),max(v["outerNs"] for v in s)],
           "innerNsMedian":None if s[0]["innerNs"] is None else median(v["innerNs"] for v in s),
           "outerMinusInnerNsMedian":None if s[0]["outerMinusInnerNs"] is None else median(v["outerMinusInnerNs"] for v in s),
           "alignments": [v["alignment"] for v in s],
           "timedOperations":sum(v["timedTransformOrCalls"] for v in s),
           "processMedians": s}
        result.setdefault(label,{})[name]=d
    return result

def work(raw,mode,labels):
    records=rows(raw)
    assert [(r["label"],r["data"]["workload"]) for r in records]==[
        (label,name) for label in labels for name in ("noop","xor")]
    for r in records:
        assert set(r)=={"label","mode","data"} and r["mode"]==mode
        w=r["data"]
        assert set(w)=={"workload","count","elapsedNs","processUserCpuUs","processSystemCpuUs","alignment","v8"}
        assert w["count"]==(20_000_000 if w["workload"]=="noop" else 80_000)
        assert all(uint(w[k]) for k in ("elapsedNs","processUserCpuUs","processSystemCpuUs"))
        assert w["elapsedNs"]>0 and alignment(w["alignment"])
        if mode=="node-profile":
            v=w["v8"]
            assert set(v)=={"samples","elapsedMicroseconds","leafSampleCounts"}
            assert uint(v["samples"]) and v["samples"]>0 and uint(v["elapsedMicroseconds"]) and v["elapsedMicroseconds"]>0
            assert set(v["leafSampleCounts"])<= {"runNoop","runXor","noop","xorInPlace","(program)","(garbage collector)",
                                                 "(idle)","(root)","node-internal","other-js-or-unresolved"}
            assert sum(v["leafSampleCounts"].values())==v["samples"]
        else:
            assert w["v8"] is None
    return records

def safe_symbol(s):
    return re.fullmatch(r"[A-Za-z0-9_./*()\[\]·,;<>\-]+",s) and not s.startswith("/") and ".." not in s

def profiles(raw, kind):
    records=rows(raw)
    if kind=="native" and len(records)==1:
        assert records[0]=={"status":"perf-unavailable-or-not-permitted","samples":None}
        return records
    assert [r["case"] for r in records]==[f"{label}-{name}" for label in LABELS[-2:] for name in ("noop","xor")]
    for r in records:
        if r["status"] in ("pprof-tool-failed","process-sampling-failed","unreadable-profile-format","zero-samples"):
            assert r["samples"] in (0,None)
            continue
        assert r["status"]=="sampled" and uint(r["samples"]) and r["samples"]>0
        if kind=="go":
            assert uint(r["cpuSampleNanoseconds"]) and r["cpuSampleNanoseconds"]>0
            for k in ("leafSampleCounts","inclusiveStackSampleCounts"):
                assert all(safe_symbol(n) and uint(c) and 0<c<=r["samples"] for n,c in r[k].items())
            assert sum(r["leafSampleCounts"].values())<=r["samples"]
        else:
            assert all(x["module"] in ("addon","node","system-library","other-or-unresolved") and
                       safe_symbol(x["symbol"]) and uint(x["count"]) and x["count"]>0
                       for x in r["leafSampleCounts"])
            assert sum(x["count"] for x in r["leafSampleCounts"])<=r["samples"]
    return records

if __name__=="__main__":
    p=argparse.ArgumentParser()
    p.add_argument("archive",type=Path)
    p.add_argument("--sha256",help="independently obtained ZIP checksum (mandatory for ZIP input)")
    p.add_argument("--revision",default=REVISION)
    args=p.parse_args()
    if args.archive.is_dir():
        assert args.sha256 is None
        data={f:(args.archive/f).read_bytes() for f in FILES}
        assert sha(data["sha256.txt"])==MANIFEST_SHA256
    else:
        assert args.sha256 is not None
        assert sha(args.archive.read_bytes())==args.sha256.removeprefix("sha256:")
        with ZipFile(args.archive) as z:
            assert sorted(z.namelist())==sorted(FILES)
            assert z.testzip() is None
            data={f:z.read(f) for f in FILES}
    expected={f:check for check,f in [x.split() for x in data["sha256.txt"].decode().splitlines()]}
    assert set(expected)==FILES-{"sha256.txt"}
    assert all(sha(data[f])==val for f,val in expected.items())
    m=json.loads(data["metadata.json"])
    assert m["candidate"]==CANDIDATE and m["revision"]==args.revision and m["diagnosticOnly"] is True
    assert m["go"]=="go1.27.5" and m["node"]=="v24.24.0" and m["rust"].startswith("rustc 1.101.0 ") and m["gomaxprocs"]==2
    assert set(m["binaries"])==set(LABELS)
    assert all(re.fullmatch(r"[0-9a-f]{64}",x["sha256"]) and uint(x["bytes"]) and x["bytes"] for x in m["binaries"].values())
    summary={"artifactSha256":args.sha256,"metadata":m,"measurements":measurement(data["measurements.jsonl"]),
             "goWork":work(data["go-work.jsonl"],"go-profile",LABELS[-2:]),
             "goProfiles":profiles(data["go-profiles.jsonl"],"go"),
             "nodeProfiles":work(data["node-profiles.jsonl"],"node-profile",LABELS[:3]),
             "nativeProfiles":profiles(data["native-profiles.jsonl"],"native")}
    print(json.dumps(summary,indent=2,allow_nan=False))
