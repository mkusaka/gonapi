"""Hosted 5-hour 40-minute diagnostic using the pinned full-workload capture; not qualification.

Use the verified standalone dist and source revision from the candidate
rebuild. This diagnostic never calls the official qualification run/verify
with a substituted duration, and its receipt is not a qualification schema.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import signal
import subprocess
import sys
import time
from types import ModuleType, SimpleNamespace

SECONDS=20_400
DURATION_MS=SECONDS*1000
BUDGET=256
PROFILE="hosted-preflight-5h40m"
PIN_FIELDS={"revision","sourceSha256","binarySha256","packageSha256","supervisorSha256","checkerSha256","node"}
SHA=re.compile(r"[0-9a-f]{64}")


class Invalid(Exception):
    pass


def require(ok,reason):
    if not ok:
        raise Invalid(reason)


def sha(path):
    with path.open("rb") as file:
        return hashlib.file_digest(file,"sha256").hexdigest()


def unique(pairs):
    obj={}
    for k,v in pairs:
        require(k not in obj,"duplicate metadata key")
        obj[k]=v
    return obj


def read_pins(path):
    require(path.is_file() and not path.is_symlink() and path.stat().st_size<=65536,"invalid trusted pin file")
    x=json.loads(path.read_bytes(),object_pairs_hook=unique)
    require(type(x) is dict and x.keys()==PIN_FIELDS and all(type(v) is str for v in x.values()),
            "invalid trusted pin schema")
    require(re.fullmatch(r"[0-9a-f]{40}(?:[0-9a-f]{24})?",x["revision"])
            and all(SHA.fullmatch(x[k]) for k in PIN_FIELDS-{"revision","node"})
            and x["node"]=="v24.24.0","invalid candidate pin")
    return x


def load_supervisor(path,expected_sha):
    raw=path.read_bytes()
    require(hashlib.sha256(raw).hexdigest()==expected_sha,"supervisor digest mismatch")
    q=ModuleType("pinned_supervisor")
    q.__file__=str(path)
    exec(compile(raw,str(path),"exec"),q.__dict__)
    require(q.DAY==86_400,"pinned supervisor changed duration")
    return q


def integer(value,minimum=0,maximum=2**53-1):
    return type(value) is int and minimum<=value<=maximum


def verify_diagnostic(summary,capture,wall_start,wall_finish,raw_sha):
    """Only check a successful *diagnostic*, separately from the 24h verifier."""
    keys={"profile","sha256","rounds","elapsedMs","sync","async","workers","budgetMiB",
          "initialRss","peakRss","finalRss","peakGrowthMiB","finalGrowthMiB"}
    require(type(summary) is dict and summary.keys()==keys and summary["profile"]=="counts-and-memory",
            "counts-only checker result required")
    require(integer(capture.get("exitCode"),0,0),"diagnostic child did not exit zero")
    require(SHA.fullmatch(raw_sha) and capture.get("logSha256")==summary["sha256"]==raw_sha,
            "diagnostic log digest disagreement")
    elapsed=capture.get("supervisedMs")
    measured=summary["elapsedMs"]
    # The exact workload runs at least the selected time. The supervisor
    # uses its normal 5-minute overrun allowance and 30-second exit wait.
    require(integer(measured,DURATION_MS,DURATION_MS+300000)
            and integer(elapsed,DURATION_MS,DURATION_MS+330000)
            and 0<=elapsed-measured<=120000,
            "diagnostic did not meet requested duration or clock bounds")
    require(integer(wall_start,1) and integer(wall_finish,wall_start)
            and abs(wall_finish-wall_start-elapsed)<=120000,"diagnostic wall and monotonic clocks disagree")
    n=summary["rounds"]
    require(integer(n,10) and all(integer(summary[key]) for key in ("sync","async","workers"))
            and (summary["sync"],summary["async"],summary["workers"])==(n*1000000,n*100000,n*100),
            "unexpected measured counts")
    initial,peak,final=(summary[k] for k in ("initialRss","peakRss","finalRss"))
    require(all(integer(v,1) for v in (initial,peak,final)) and peak>=max(initial,final)
            and integer(summary["budgetMiB"],BUDGET,BUDGET),"invalid RSS summary")
    require(all(type(summary[k]) in (int,float) for k in ("peakGrowthMiB","finalGrowthMiB"))
            and summary["peakGrowthMiB"]==(peak-initial)/1048576
            and summary["finalGrowthMiB"]==(final-initial)/1048576
            and summary["peakGrowthMiB"]<=BUDGET,"RSS budget or summary disagreement")
    return True


def verify_24h_denied(q,log,env):
    # Explicitly prove that the unmodified full-day checker rejects the
    # successful short transcript. Do not use counts-only for 24-hour credit.
    result=subprocess.run(["node","verification/candidate.cjs",str(log)],env=env,
                          stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=60,check=False)
    require(result.returncode==1 and result.stdout==b"" and result.stderr.strip()==b"less than 24 hours recorded",
            "full-day checker did not reject shorter diagnostic as expected")


def physical(path):
    p=path.absolute()
    require(not any(x.is_symlink() for x in (p,*p.parents)),"linked candidate or output path")
    return p


def run(root,output,pins_path):
    require(sys.platform=="linux" and os.uname().machine=="x86_64","Linux x64 required")
    root=physical(root)
    output=physical(output)
    pins_path=physical(pins_path)
    require(root.is_dir() and output.parent.is_dir() and not output.exists(),"missing candidate or output already exists")
    require(root not in (output,*output.parents),"diagnostic evidence must be outside the checkout")
    pins=read_pins(pins_path)
    q=load_supervisor(root/"verification/qualify.py",pins["supervisorSha256"])
    os.chdir(root)
    args=SimpleNamespace(revision=pins["revision"],source_sha256=pins["sourceSha256"],binary_sha256=pins["binarySha256"])
    # All candidate identities are checked before starting any workload.
    before=q.identity(args)
    require(all(before.get(k)==pins[k] for k in PIN_FIELDS-{"checkerSha256","node"}),"candidate identity mismatch")
    require(sha(Path("verification/candidate.cjs"))==pins["checkerSha256"],"candidate checker digest mismatch")
    env={k:v for k,v in os.environ.items() if k not in ("NODE_OPTIONS","NODE_PATH")}
    env.update(GOMAXPROCS="2",SOAK_SECONDS=str(SECONDS),MAX_RSS_GROWTH_MIB=str(BUDGET))
    require(q.command("node","--version",env=env).decode()==pins["node"],"Node version mismatch")
    output.mkdir(mode=0o700,exist_ok=False)
    # Deliberately different filenames/schema: never create official start
    # and result records, never report 'passed' or a qualifying profile.
    start={"diagnosticProfile":PROFILE,"qualification":"not-run","candidatePins":pins,
           "candidateMode":before["mode"],"platform":"linux-x64","GOMAXPROCS":"2",
           "requestedSeconds":SECONDS,"rssBudgetMiB":BUDGET,
           "startedMs":time.time_ns()//1000000}
    q.save(output/"diagnostic-start.json",start)
    final={"diagnosticProfile":PROFILE,"qualification":"not-run",
           "diagnosticStart":start,"verdict":"diagnostic-failed","capture":{}}
    log=output/"lifecycle.jsonl"
    original_day=q.DAY
    ok=False
    try:
        # In this separate process the capture routine's DAY controls only
        # its timeout. Keep the full-day run/verify/checker entirely untouched.
        q.DAY=SECONDS
        try:
            q.capture(log,env,final["capture"])
        finally:
            q.DAY=original_day
        finished=time.time_ns()//1000000
        final["captureFinishedMs"]=finished
        summary=json.loads(q.command("node","verification/candidate.cjs","--counts-only",str(log),env=env))
        verify_diagnostic(summary,final["capture"],start["startedMs"],finished,sha(log))
        final["countsOnlySummary"]=summary
        verify_24h_denied(q,log,env)
        final["fullDayChecker"]="rejected-shorter-than-24h"
        final["verdict"]="target-duration-met-diagnostic-only"
        ok=True
    except (Invalid,q.Rejected) as error:
        # q.Rejected is from the pinned file with fixed public-safe labels.
        final["failure"]=str(error)
    except (Exception,KeyboardInterrupt):
        final["failure"]="diagnostic interrupted or capture/check failed"
    finally:
        q.DAY=original_day
        final.setdefault("captureFinishedMs",time.time_ns()//1000000)
        try:
            final["inputsMatchAtEnd"]=(q.identity(args)==before
                and sha(Path("verification/candidate.cjs"))==pins["checkerSha256"]
                and q.command("node","--version",env=env).decode()==pins["node"])
        except Exception:
            final["inputsMatchAtEnd"]=False
        if not final["inputsMatchAtEnd"]:
            final.setdefault("failure","candidate changed or could not be rechecked")
            ok=False
        for path in (output/"process.json",log):
            if path.is_file():
                final[path.name+"Sha256"]=sha(path)
        if final["capture"].get("logSha256")!=final.get("lifecycle.jsonlSha256"):
            # With missing/partial/late raw data the receipt remains diagnostic
            # but cannot describe a successful completed capture.
            final.setdefault("failure","diagnostic raw log missing or digest disagreement")
            ok=False
        if not ok:
            final["verdict"]="diagnostic-failed"
        final["finishedMs"]=time.time_ns()//1000000
        q.save(output/"diagnostic-result.json",final)
    print(json.dumps(final,sort_keys=True))
    return 0 if ok else 1


def interrupted(*_):
    raise KeyboardInterrupt


if __name__=="__main__":
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("--root",type=Path,required=True)
    p.add_argument("--output",type=Path,required=True)
    p.add_argument("--pins",type=Path,required=True)
    a=p.parse_args()
    signal.signal(signal.SIGTERM,interrupted)
    try:
        sys.exit(run(a.root,a.output,a.pins))
    except (Exception,KeyboardInterrupt):
        sys.exit("diagnostic setup/receipt failed; preserve any partial evidence; no qualification credit")
