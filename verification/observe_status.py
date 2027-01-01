"""Summarize a copied or growing qualification bundle; not a qualification check."""

import argparse
import json
from pathlib import Path
import re
import statistics
import sys
import time

import check_qualification as c

DAY_MS = c.q.DAY * 1000
FRESH_NS = 120 * 10**9
MIB = 1048576
MAX_LOG = 128 * MIB
LIVE = frozenset("RSDTtPWI")


def read_record(path, warnings, required=False):
    if not path.exists() and not path.is_symlink():
        if required:
            warnings.append(f"missing {path.name}")
        return None
    try:
        return c.record(path)
    except (OSError, ValueError, c.q.Rejected):
        warnings.append(f"unreadable or incomplete {path.name}")
        return None


def rows(path, warnings):
    """Read at most the bytes present at snapshot time; ignore only a tail in flight."""
    if path.is_symlink() or not path.is_file():
        warnings.append(f"missing or linked {path.name}")
        return
    try:
        limit = path.stat().st_size
        if limit > MAX_LOG:
            warnings.append(f"{path.name} exceeds status snapshot limit")
            return
        with path.open("rb") as f:
            raw = f.read(limit)
        parts = raw.split(b"\n")
        if parts[-1]:
            warnings.append(f"trailing incomplete line ignored in {path.name}")
        # Only newline-terminated records may be used, including during capture.
        for line in parts[:-1]:
            try:
                obj = json.loads(line, object_pairs_hook=c.unique_fields)
                if not isinstance(obj, dict):
                    raise ValueError()
            except (ValueError, UnicodeError, c.q.Rejected):
                warnings.append(f"invalid complete line in {path.name}")
                return
            yield obj
    except OSError:
        warnings.append(f"unreadable {path.name}")


def integer(x):
    return type(x) is int and x >= 0


def live_identity(p):
    if not isinstance(p, dict):
        return None
    pid, parent, ticks = (p.get(k) for k in ("pid","parentPid","startTicks"))
    if not all(integer(i) for i in (pid,parent,ticks)) or pid == 0 or parent == pid:
        return None
    if not isinstance(p.get("state"), str) or p["state"] not in LIVE:
        return None
    return pid, parent, ticks


def process_observations(path, start, process, now, warnings):
    observation_warnings_before = len(warnings)
    prev = None
    supervisor = node = None
    departed_node = False
    departed_supervisor = False
    exited = False
    consistent = True
    last = last_live = None
    expected = process.get("pid") if isinstance(process, dict) else None
    if not integer(expected) or expected == 0:
        expected = None
    host = start.get("host") if isinstance(start, dict) else None
    if (not isinstance(host,dict) or host.keys()!={"bootSha256","hostSha256"}
            or not all(isinstance(x,str) and re.fullmatch("[0-9a-f]{64}",x) for x in host.values())):
        host = None
    for row in rows(path, warnings):
        a,b = row.get("monotonicNs"), row.get("wallNs")
        if not integer(a) or not integer(b) or not b or row.get("host") != host or host is None:
            warnings.append("observation clock or host identity inconsistent")
            consistent = False
            break
        if prev is not None and (not 0 < a-prev["monotonicNs"] <= FRESH_NS
                                 or abs(b-prev["wallNs"]-(a-prev["monotonicNs"])) > FRESH_NS):
            warnings.append("observation clock or sampling gap inconsistent")
            consistent = False
            break
        prev = row
        s = live_identity(row.get("supervisor"))
        n = live_identity(row.get("node"))
        rc = row.get("supervisorExit")
        if rc is not None and type(rc) is not int:
            warnings.append("invalid observed exit status")
            consistent = False
            break
        if exited and rc is None:
            warnings.append("supervisor exit observation followed by a live observation")
            consistent = False
            break
        exited = exited or rc is not None
        if s is not None:
            if departed_supervisor or supervisor is not None and s != supervisor:
                warnings.append("supervisor identity changed or reappeared")
                consistent = False
                break
            supervisor = s
        elif supervisor is not None:
            departed_supervisor = True
        if n is not None:
            if (s is None or n[1] != s[0] or n[2] < s[2] or n[0] != expected
                or row.get("recordedNodePid") != expected or departed_node
                or node is not None and n != node):
                warnings.append("Node identity changed, reappeared, or does not match supervisor")
                consistent = False
                break
            node = n
        elif node is not None:
            departed_node = True
        last = row
        if rc is None and s is not None and n is not None:
            last_live = row
        if rc is None and s is None:
            warnings.append("supervisor liveness observation missing")
            consistent = False
            break
    added = warnings[observation_warnings_before:]
    if any(x.startswith(("invalid complete", "unreadable", "missing or linked", "host-observations.jsonl exceeds")) for x in added):
        consistent = False
    summary = {"consistentPrefix": consistent,
               "latestObservationUnixMs": last["wallNs"]//10**6 if last else None,
               "lastLiveObservationUnixMs": last_live["wallNs"]//10**6 if last_live else None}
    age = None if not last_live else now-last_live["wallNs"]
    summary["lastLiveObservationAgeSeconds"] = None if age is None else round(age / 10**9,3)
    summary["freshLiveObservation"] = bool(consistent and age is not None and 0 <= age <= FRESH_NS
                                           and last is last_live and not exited)
    if age is None:
        warnings.append("no live Node observation")
    elif age < 0 or age > FRESH_NS:
        warnings.append("last live observation is stale or has a future timestamp")
    elif last is not last_live:
        warnings.append("latest observation does not show live Node and supervisor together")
    summary["observedExitCode"] = last.get("supervisorExit") if last else None
    if last_live and any(last_live[name].get("state") in ("T","t") for name in ("node","supervisor")):
        warnings.append("last live observation includes a stopped/traced process; not evidence of progress")
    return summary


def slope(xs, ys):
    if len(xs) < 2:
        return None
    xm, ym = statistics.mean(xs), statistics.mean(ys)
    denom = sum((x-xm)**2 for x in xs)
    if not denom:
        return None
    return sum((x-xm)*(y-ym) for x,y in zip(xs,ys))/denom


def summarize_block(block, prior):
    growth = [s["growthMiB"] for s in block]
    median = statistics.median(growth)
    rs = slope([s["round"] for s in block], growth)
    ts = slope([s["elapsedMs"]/3600000 for s in block], growth)
    return {"firstRound":block[0]["round"],"lastRound":block[-1]["round"],"samples":len(block),
            "completeHundred": len(block)==100,
            "medianRssGrowthMiB":median,
            "medianHeapUsedMiB":statistics.median([s["heapUsed"]/MIB for s in block]),
            "medianExternalMiB":statistics.median([s["external"]/MIB for s in block]),
            "slopeRssMiBPer100Rounds":None if rs is None else round(rs*100,6),
            "slopeRssMiBPerHour":None if ts is None else round(ts,6),
            "medianChangeFromPreviousBlockMiB":None if prior is None else median-prior}


def lifecycle(path, warnings, blocks):
    valid = []
    warmup = None
    peak = None
    for row in rows(path, warnings):
        if warmup is None:
            m = row.get("warmup")
            if row.keys() != {"warmup"} or not isinstance(m,dict) or not integer(m.get("rss")) or not m["rss"]:
                warnings.append("missing or invalid RSS baseline")
                break
            warmup = m["rss"]
            peak = warmup
            continue
        roundno = len(valid)+1
        if (not all(integer(row.get(k)) for k in ("round","elapsedMs","sync","async","workers","rss","heapUsed","external"))
            or row["round"] != roundno or row["sync"] != roundno*1000000
            or row["async"] != roundno*100000 or row["workers"] != roundno*100
            or row["rss"] == 0 or row["elapsedMs"] <= (valid[-1]["elapsedMs"] if valid else 0)
            or type(row.get("growthMiB")) not in (float,int)
            or row["growthMiB"] != (row["rss"]-warmup)/MIB):
            warnings.append("lifecycle counter, time or RSS sample inconsistent; reporting valid prefix only")
            break
        peak = max(peak,row["rss"])
        valid.append(row)
    last = valid[-1] if valid else {}
    recent = []
    previous = None
    for offset in range(0,len(valid),100):
        stats = summarize_block(valid[offset:offset+100],previous)
        previous = stats["medianRssGrowthMiB"]
        recent.append(stats)
    if peak is None:
        warnings.append("no usable lifecycle baseline")
    growth = (peak-warmup)/MIB if peak is not None else None
    n = len(valid)
    if n == 0:
        warnings.append("no complete measured rounds")
    if growth is not None and growth > 256:
        warnings.append("recorded peak exceeds 256 MiB RSS budget")
    return {"rounds":n,"elapsedMs":last.get("elapsedMs"),
            "durationProgressPercent":None if not last else min(100,round(100*last["elapsedMs"]/DAY_MS,4)),
            "sync":last.get("sync"),"async":last.get("async"),"workers":last.get("workers"),
            "initialRssMiB":None if warmup is None else warmup/MIB,
            "peakRssMiB":None if peak is None else peak/MIB,
            "peakGrowthMiB":growth,"lastGrowthMiB":last.get("growthMiB"),
            "rssBudgetMiB":256,"recentHundredRoundBlocks":recent[-blocks:]}


def status(folder, blocks=5, now=None):
    if now is None:
        now = time.time_ns()
    physical = folder.absolute()
    c.q.check(physical.is_dir() and not any(p.is_symlink() for p in (physical,*physical.parents)),
              "missing or linked evidence directory")
    run = physical/"run"
    c.q.check(not run.is_symlink(), "linked run directory")
    warnings = []
    start = read_record(physical/"observer-start.json",warnings,required=True)
    original_start = read_record(run/"start.json",warnings,required=True)
    process = read_record(run/"process.json",warnings,required=True)
    terminal = read_record(run/"result.json",warnings)
    observer_terminal = read_record(physical/"observer-result.json",warnings)
    obs = process_observations(physical/"host-observations.jsonl",start,process,now,warnings)
    measures = lifecycle(run/"lifecycle.jsonl",warnings,blocks)
    if terminal is not None or observer_terminal is not None or obs["observedExitCode"] is not None:
        state = "terminal-recorded"
    elif obs["freshLiveObservation"]:
        state = "recent-live-observation"
    else:
        state = "inconclusive"
    if start is None or original_start is None or process is None:
        if state == "recent-live-observation":
            state = "inconclusive"
    if start and original_start:
        candidate = start.get("candidate")
        if not isinstance(candidate,dict) or any(original_start.get(k)!=v
                                                  for k,v in candidate.items()):
            warnings.append("observer and supervisor start candidate identities differ")
            if state == "recent-live-observation":
                state = "inconclusive"
    elapsed = measures["elapsedMs"]
    start_ms = original_start.get("startedMs") if original_start is not None else None
    age_ms = None
    if elapsed is not None and integer(start_ms):
        age_ms = now//10**6-start_ms-elapsed
        if age_ms < -120000:
            warnings.append("recorded elapsed time exceeds available wall time")
            if state == "recent-live-observation":
                state = "inconclusive"
        elif age_ms > 240000 and state != "terminal-recorded":
            warnings.append("last complete workload sample is old; process observations alone do not show progress")
    measures["approxLastRoundAgeSeconds"] = None if age_ms is None else round(age_ms/1000,3)
    if any((path.exists() or path.is_symlink()) for path in (run/"result.json",physical/"observer-result.json")):
        if terminal is None and observer_terminal is None:
            warnings.append("terminal record exists but is incomplete or unreadable")
            state = "inconclusive"
    return {"state":state,"asOfUnixMs":now//10**6,
            "qualification":"not-checked",
            "revision":None if original_start is None else original_start.get("revision"),
            "binarySha256":None if original_start is None else original_start.get("binarySha256"),
            "startedUnixMs":None if original_start is None else original_start.get("startedMs"),
            "observations":obs,"progress":measures,
            "reportedSupervisorResult":None if terminal is None else {
                "passed":terminal.get("passed"),"exitCode":terminal.get("exitCode"),
                "finishedUnixMs":terminal.get("finishedMs")},
            "reportedObserverResult":None if observer_terminal is None else {
                "exitCode":observer_terminal.get("exitCode"),
                "localObservationComplete":observer_terminal.get("localObservationComplete")},
            "warnings":warnings}


if __name__=="__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("bundle",type=Path)
    p.add_argument("--recent-blocks",type=int,default=5)
    args = p.parse_args()
    if not 1 <= args.recent_blocks <= 24:
        p.error("--recent-blocks must be 1 through 24")
    try:
        print(json.dumps(status(args.bundle,args.recent_blocks),sort_keys=True,allow_nan=False))
    except (OSError,ValueError,OverflowError,c.q.Rejected):
        sys.exit("could not read qualification status")
