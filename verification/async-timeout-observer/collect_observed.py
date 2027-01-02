#!/usr/bin/env python3
"""Diagnostic-only capture, never a release/qualification supervisor."""
import argparse
import hashlib
import json
import math
import os
import pathlib
import re
import selectors
import signal
import subprocess
import sys
import time

PREFIX = b"gonapi-async-observation "
MEMORY = {"rss", "heapTotal", "heapUsed", "external", "arrayBuffers"}
STAGES = {"syncMs", "asyncMs", "lifecycleMs", "workerMs"}
META = {"schema","reason","round","phaseElapsedMs","expected","submitted","validated",
        "completedBatches","batchOffset","batchSize","batchState","batchElapsedMs","phaseBaseline","event"}
COUNTS = {"admitted","setupRejected","delivered","failed"}
GAUGES = {"pending","running","waiting","maxPending","maxConcurrency","maxInputBytes"}
WATCHDOG = re.compile(rb"(round|warmup) timeout: (startup|sync|async|lifecycle|workers)\n")

def require(ok, message):
    if not ok:
        raise ValueError(message)

def uint(x):
    return type(x) is int and 0 <= x <= 2**53-1

def num(x):
    return type(x) in (float,int) and math.isfinite(x)

def counter(x, signed=False):
    return type(x) is str and re.fullmatch(r"-?[0-9]{1,32}" if signed else r"[0-9]{1,32}",x) is not None

def stats(x):
    return x is None or (type(x) is dict and set(x)==COUNTS|GAUGES
        and all(uint(x[k]) for k in GAUGES) and all(counter(x[k]) for k in COUNTS))

def decode_observer(line):
    x=json.loads(line[len(PREFIX):])
    require(type(x) is dict and x.get("schema")==1,"observer schema")
    end=x.get("event")=="stats-read-end"
    require(x.get("event")=="stats-read-start" or end,"observer event")
    require(set(x)==META|({"statsAvailable","snapshot","phaseDelta"} if end else set()),"observer fields")
    require(x["reason"] in {"async-batch-stalled","round-watchdog","warmup-watchdog","exercise-failure"},"observer reason")
    require(x["batchState"] in {"submitting","awaiting","validating","between-batches"},"observer stage")
    require(all(uint(x[k]) for k in {"round","phaseElapsedMs","expected","submitted","validated","completedBatches"}),"observer unsigned")
    require(all(x[k] is None or uint(x[k]) for k in {"batchOffset","batchSize","batchElapsedMs"}),"observer optional unsigned")
    require(x["validated"]<=x["submitted"]<=x["expected"] and stats(x["phaseBaseline"]),"observer counts")
    if end:
        require(type(x["statsAvailable"]) is bool and stats(x["snapshot"])
                and x["statsAvailable"]==(x["snapshot"] is not None),"observer snapshot")
        d=x["phaseDelta"]; before=x["phaseBaseline"]; after=x["snapshot"]
        if before is None or after is None:
            require(d is None,"observer missing baseline")
        else:
            require(type(d) is dict and set(d)==COUNTS and all(counter(d[k],True) for k in COUNTS),"observer delta")
            require(all(int(d[k])==int(after[k])-int(before[k]) for k in COUNTS),"observer delta value")
    return x

def capture(command, env, out, cap_s=1800.0, target=1000, budget=256, full_sizes=(1000000,100000,100), cwd=None):
    out.mkdir(parents=True,exist_ok=False)
    initial=None; last=None; peak=None; obs_start=None; obs_count=0; last_obs=None
    reasons=[]; watchdog_markers=[]; failure_deadline=None; deliberate=None
    max_grace=2.0
    started=time.monotonic(); hard=started+cap_s
    proc=subprocess.Popen(command,env=env,stdout=subprocess.PIPE,stderr=subprocess.PIPE,start_new_session=True,cwd=cwd)
    streams={proc.stdout:"stdout",proc.stderr:"stderr"}
    sel=selectors.DefaultSelector()
    for fd in streams: sel.register(fd, selectors.EVENT_READ)
    buffers={"stdout":b"","stderr":b""}
    files={k:(out/(k+".raw")).open("xb") for k in buffers}
    def signal_child(sig):
        # Kill the dedicated process group, never other processes.
        try: os.killpg(proc.pid,sig)
        except ProcessLookupError: pass
    def fail(reason):
        nonlocal failure_deadline
        if reason not in reasons: reasons.append(reason)
        if failure_deadline is None: failure_deadline=min(hard,time.monotonic()+max_grace)
    def consume(kind,line):
        nonlocal initial,last,peak,obs_start,obs_count,last_obs,deliberate
        if kind=="stderr":
            if line.startswith(PREFIX):
                try:
                    x=decode_observer(line); obs_count+=1
                    if x["event"]=="stats-read-start":
                        require(obs_start is None,"duplicate observer start")
                        obs_start=x
                    else:
                        require(obs_start is not None and
                          all(x[k]==obs_start[k] for k in META-{"event"}),"unmatched observer end")
                        obs_start=None;last_obs=x
                except (ValueError,KeyError,TypeError,UnicodeError): fail("invalid-observer-line")
            elif WATCHDOG.fullmatch(line):
                m=WATCHDOG.fullmatch(line)
                watchdog_markers.append({"source":m[1].decode("ascii"),"phase":m[2].decode("ascii")})
                fail("original-watchdog")
            elif line == b"RSS growth exceeded configured budget\n":
                fail("original-rss-assertion")
            else:
                fail("unexpected-stderr")
            return
        try:
            x=json.loads(line)
            if initial is None:
                require(type(x) is dict and set(x)=={"warmup"},"warmup row")
                x=x["warmup"]
                require(type(x) is dict and set(x)==MEMORY and all(uint(v) for v in x.values()),"warmup memory")
                require(x["rss"]>0 and x["heapTotal"]>=x["heapUsed"],"warmup memory consistency")
                initial=x
                return
            expected_round=1 if last is None else last["round"]+1
            require(type(x) is dict and set(x)==MEMORY|{"round","elapsedMs","sync","async","workers","growthMiB","stages"},"round row")
            require(all(uint(x[k]) for k in MEMORY|{"round","elapsedMs","sync","async","workers"}),"round unsigned")
            require(x["round"]==expected_round and (last is None or x["elapsedMs"]>last["elapsedMs"]),"round sequence")
            require(x["rss"]>0 and x["heapTotal"]>=x["heapUsed"],"round memory consistency")
            require([x["sync"],x["async"],x["workers"]]==[x["round"]*n for n in full_sizes],"workload counts")
            require(type(x["stages"]) is dict and set(x["stages"])==STAGES and all(uint(v) for v in x["stages"].values()),"stages")
            require(num(x["growthMiB"]) and abs(x["growthMiB"]-(x["rss"]-initial["rss"])/1048576)<1e-8,"rss arithmetic")
            last=x;peak=x["growthMiB"] if peak is None else max(peak,x["growthMiB"])
            if peak>budget: fail("rss-over-budget")
            if x["round"]>=target and not reasons and deliberate is None:
                deliberate="target-rounds"
                signal_child(signal.SIGTERM)
        except (ValueError,KeyError,TypeError,UnicodeError,OverflowError):
            fail("invalid-stdout-line")
    try:
        # At most one child. Watchdog/failure markers allow a bounded drain
        # instead of killing immediately, so matching observer lines survive.
        stop_sent=None
        while sel.get_map():
            now=time.monotonic()
            if now>=hard:
                if not reasons and deliberate is None and proc.poll() is None:
                    deliberate="time-cap"
                # Deadline is a hard cap including any failure drain grace.
                signal_child(signal.SIGKILL)
                stop_sent=now if stop_sent is None else stop_sent
            elif failure_deadline is not None and now>=failure_deadline:
                signal_child(signal.SIGKILL)
                stop_sent=now if stop_sent is None else stop_sent
            elif deliberate is not None and stop_sent is None:
                stop_sent=now
            if stop_sent is not None and now-stop_sent>max_grace:
                signal_child(signal.SIGKILL)
                # No stale descendants or inherited pipes may extend the cap.
                if now-stop_sent>2*max_grace: break
            for key,_ in sel.select(0.1):
                kind=streams[key.fileobj]
                block=os.read(key.fd,65536)
                if not block:
                    sel.unregister(key.fileobj)
                    continue
                files[kind].write(block)
                buffers[kind]+=block
                while b"\n" in buffers[kind]:
                    line,buffers[kind]=buffers[kind].split(b"\n",1)
                    consume(kind,line+b"\n")
                if len(buffers[kind])>65536: fail("oversized-line")
    finally:
        sel.close()
        for f in files.values(): f.close()
        if proc.poll() is None: signal_child(signal.SIGKILL)
        proc.wait(timeout=3)
        for pipe in streams: pipe.close()
    if obs_start is not None: fail("observer-read-incomplete")
    if buffers["stderr"]: fail("partial-stderr")
    if deliberate is None and buffers["stdout"]: fail("partial-stdout")
    if proc.returncode not in (0,-signal.SIGTERM,-signal.SIGKILL):
        if not reasons: fail("child-nonzero")
    if deliberate is None and not reasons:
        fail("unexpected-exit")
    if initial is None or last is None:
        fail("no-completed-round")
    if reasons:
        verdict="original-watchdog-observed" if "original-watchdog" in reasons else "diagnostic-failure-or-interruption"
    elif deliberate:
        verdict="not-reproduced-in-bounded-diagnostic"
    else:
        verdict="diagnostic-failure-or-interruption"
    result={"qualification":"not-run","verdict":verdict,"stopReason":deliberate,"failureReasons":reasons,
        "exitCode":proc.returncode,"elapsedMs":round((time.monotonic()-started)*1000),"completeRounds":0 if last is None else last["round"],
        "lastRound":last,"initialMemory":initial,"peakRssGrowthMiB":peak,
        "observerRecords":obs_count,"watchdogMarkers":watchdog_markers,"lastObserverRead":last_obs,"observerReadIncomplete":obs_start is not None,
        "partialTrailingStdoutBytes":len(buffers["stdout"]),"partialTrailingStderrBytes":len(buffers["stderr"]),
        "stdoutSha256":hashlib.sha256((out/"stdout.raw").read_bytes()).hexdigest(),
        "stderrSha256":hashlib.sha256((out/"stderr.raw").read_bytes()).hexdigest()}
    (out/"diagnostic-result.json").write_text(json.dumps(result,sort_keys=True)+"\n")
    return result

def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("--script",type=pathlib.Path,required=True)
    p.add_argument("--output",type=pathlib.Path,required=True)
    args=p.parse_args()
    require(args.script.name=="stress-observed.cjs","requires diagnostic source only")
    require(subprocess.check_output(["node","--version"],text=True).strip()=="v24.24.0","wrong Node version")
    # Public fixture, minimal child environment. No CI tokens or arbitrary env.
    env={k:os.environ[k] for k in ("PATH","LANG","LC_ALL") if k in os.environ}
    env.update(GOMAXPROCS="2",SOAK_SECONDS="1800",MAX_RSS_GROWTH_MIB="256")
    result=capture(["node","--expose-gc",str(args.script.resolve()),"--full"],env,args.output,cwd=args.script.resolve().parent.parent)
    print(json.dumps(result,sort_keys=True),flush=True)
    return 0 if result["verdict"]=="not-reproduced-in-bounded-diagnostic" else 1

if __name__=="__main__": sys.exit(main())
