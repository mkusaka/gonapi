"""Observe one real, unmodified Linux qualification. Never restart the run.

This wrapper records independent local process observations, not a third-party
attestation. Its own output does not qualify anything on an absent/failed run.
"""

import argparse
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import re
import signal
import socket
import subprocess
import sys
import time
from types import SimpleNamespace

ROOT = "/proc"
OBSERVER = Path(__file__).resolve()


def sha(path):
    with path.open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def host():
    boot = Path(ROOT, "sys/kernel/random/boot_id").read_text().strip()
    return {"bootSha256": hashlib.sha256(boot.encode()).hexdigest(),
            "hostSha256": hashlib.sha256(socket.gethostname().encode()).hexdigest()}


def process(pid):
    try:
        tail = Path(ROOT, str(pid), "stat").read_text().rsplit(") ", 1)[1].split()
        return {"pid": pid, "state": tail[0], "parentPid": int(tail[1]), "startTicks": int(tail[19])}
    except (OSError, IndexError, ValueError):
        return None


def clock():
    return {"wallNs": time.time_ns(), "monotonicNs": time.monotonic_ns()}


def emit(f, obj):
    f.write(json.dumps(obj, sort_keys=True).encode() + b"\n")
    f.flush()
    os.fsync(f.fileno())


def exclusive(path):
    fd = path.open("xb")
    os.fchmod(fd.fileno(), 0o400)
    return fd


def stop(*args):
    raise KeyboardInterrupt


def load_verified(path, expected_sha):
    if sha(path) != expected_sha:
        raise ValueError("supervisor/checker pin mismatch")
    spec = importlib.util.spec_from_file_location("qualify", path)
    obj = importlib.util.module_from_spec(spec)
    # Compile the pinned source bytes, rather than a pre-existing cache.
    raw = path.read_bytes()
    if hashlib.sha256(raw).hexdigest() != expected_sha:
        raise ValueError("supervisor changed while reading")
    exec(compile(raw, str(path), "exec"), obj.__dict__)
    return obj


def node_pid(path):
    try:
        pid = json.loads(path.read_bytes())["pid"]
        if type(pid) is not int or pid <= 0:
            return None
        return pid
    except (OSError, KeyError, ValueError, TypeError):
        return None


def run(root, output, pins_path):
    if sys.platform != "linux":
        raise ValueError("Linux required")
    pins = json.loads(pins_path.read_text())
    fields = {"revision", "node", "sourceSha256", "binarySha256", "packageSha256",
              "supervisorSha256", "checkerSha256"}
    if set(pins) != fields or not all(isinstance(v, str) for v in pins.values()):
        raise ValueError("invalid pin schema")
    if not re.fullmatch("[0-9a-f]{40}([0-9a-f]{24})?", pins["revision"]):
        raise ValueError("invalid revision pin")
    q = load_verified(root/"verification/qualify.py", pins["supervisorSha256"])
    if sha(root/"verification/candidate.cjs") != pins["checkerSha256"]:
        raise ValueError("checker pin mismatch")
    os.chdir(root)
    folder = output/"run"
    a = SimpleNamespace(revision=pins["revision"], binary_sha256=pins["binarySha256"],
                        source_sha256=pins["sourceSha256"], output=str(folder))
    before = q.identity(a)
    if any(before.get(k) != v for k,v in pins.items() if k not in ("checkerSha256","node")):
        raise ValueError("input candidate does not match all pins")
    env = {k:v for k,v in os.environ.items() if k not in ("NODE_PATH","NODE_OPTIONS")}
    env["GOMAXPROCS"] = "2"
    if q.command("node", "--version", env=env).decode() != pins["node"]:
        raise ValueError("node version mismatch")
    current_host = host()
    output.mkdir(mode=0o700, exist_ok=False)
    command = [sys.executable,"-B","verification/qualify.py","--revision",a.revision,
               "--source-sha256",a.source_sha256,"--binary-sha256",a.binary_sha256,
               "--output",a.output]
    initial = {"purpose":"full continuous qualification observer","candidate":before,
               "nodeVersion":pins["node"],"GOMAXPROCS":env["GOMAXPROCS"],"host":current_host,"observerSha256":sha(OBSERVER),**clock()}
    final = {"candidate":before,"nodeVersion":pins["node"],"host":current_host,"initial":initial,
             "samples":0,"issues":[]}
    proc = None
    supervisor_id = None
    node_id = None
    node_departed = False
    previous_sample_ns = None
    first_live_node = None
    last_live_node = None
    max_gap_ns = 0
    issues = final["issues"]
    def issue(name):
        if name not in issues:
            issues.append(name)
    def same_process(sample, known):
        return sample is not None and sample["state"] not in ("Z","X") and (
            known is None or (sample["pid"], sample["startTicks"]) == (known["pid"],known["startTicks"]))
    sample_path = output/"host-observations.jsonl"
    try:
        with exclusive(output/"observer-start.json") as f:
            emit(f, initial)
        with exclusive(output/"supervisor.stdout") as out, exclusive(output/"supervisor.stderr") as err, exclusive(sample_path) as observations:
            proc = subprocess.Popen(command, env=env, stdout=out, stderr=err)
            # Start observation immediately, then poll for process.json every 200ms
            # during startup. After Node appears, poll every minute; on natural
            # supervisor exit wait(timeout=...) wakes immediately.
            def observe():
                nonlocal supervisor_id, node_id, node_departed, previous_sample_ns, max_gap_ns, first_live_node, last_live_node
                s = process(proc.pid)
                n_pid = node_pid(folder/"process.json")
                n = process(n_pid) if n_pid is not None else None
                h = host()
                if h != current_host:
                    issue("host or boot identity changed")
                if not same_process(s, supervisor_id):
                    if proc.poll() is None:
                        issue("supervisor identity not observed")
                elif supervisor_id is None:
                    supervisor_id = s
                if n is not None and n["parentPid"] != proc.pid and n["state"] not in ("Z","X"):
                    issue("recorded Node process is not supervisor child")
                now = clock()
                if same_process(n, node_id):
                    if node_departed:
                        issue("Node process reappeared after departure")
                    if node_id is None:
                        node_id = n
                        first_live_node = now
                    last_live_node = now
                elif node_id is not None:
                    node_departed = True
                    # The supervisor can still be checking its final evidence
                    # after Node has exited. Do not treat that as an interruption.
                    if n is not None and (n["pid"], n["startTicks"]) != (node_id["pid"], node_id["startTicks"]):
                        issue("Node start identity changed")
                if node_id is not None and n_pid is not None and node_id["pid"] != n_pid:
                    issue("recorded Node process changed")
                if previous_sample_ns is not None:
                    if now["monotonicNs"] <= previous_sample_ns:
                        issue("observation clock not strictly monotonic")
                    max_gap_ns = max(max_gap_ns, now["monotonicNs"]-previous_sample_ns)
                previous_sample_ns = now["monotonicNs"]
                final["samples"] += 1
                emit(observations, {**now,"host":h,"supervisor":s,"recordedNodePid":n_pid,
                                    "node":n,"supervisorExit":proc.poll()})
            observe()
            started = time.monotonic()
            while proc.poll() is None and node_id is None and time.monotonic()-started < 120:
                try:
                    proc.wait(timeout=0.2)
                except subprocess.TimeoutExpired:
                    pass
                observe()
            if node_id is None:
                issue("Node startup identity not observed")
            while proc.poll() is None:
                try:
                    proc.wait(timeout=60)
                except subprocess.TimeoutExpired:
                    observe()
            observe()
    except KeyboardInterrupt:
        issue("observer interrupted")
        if proc is not None and proc.poll() is None:
            # Only this wrapper's own directly spawned supervisor can be stopped.
            proc.send_signal(signal.SIGTERM)
            proc.wait(timeout=60)
    except Exception:
        issue("observer failed")
        # Do not invalidate the official workload solely because supplementary
        # host observation failed. Keep waiting; the supervisor has its own
        # watchdog. Only an explicit stop signal to this observer may stop
        # its own, directly spawned supervisor.
        if proc is not None and proc.poll() is None:
            try:
                proc.wait()
            except KeyboardInterrupt:
                issue("observer interrupted")
                proc.send_signal(signal.SIGTERM)
                proc.wait(timeout=60)
    finally:
        final.update(clock(),supervisorIdentity=supervisor_id,nodeIdentity=node_id,
                     maxObservationGapNs=max_gap_ns,
                     firstLiveNode=first_live_node,lastLiveNode=last_live_node,
                     exitCode=proc.poll() if proc is not None else None)
        if max_gap_ns > 120*10**9:
            issue("observation gap exceeded two minutes")
        if sample_path.exists():
            final["observationSha256"] = sha(sample_path)
        for name in ("start.json","process.json","lifecycle.jsonl","result.json"):
            p = folder/name
            if p.is_file():
                final[name+"Sha256"] = sha(p)
        if final["exitCode"] == 0:
            try:
                summary = json.loads(q.command(sys.executable,"-B","verification/check_qualification.py",
                                               str(folder),"--pins",str(pins_path),env=env))
                final["offlineRecheck"] = summary
                final["inputsMatch"] = before == q.identity(a)
                result = json.loads((folder/"result.json").read_bytes())
                original_start_ns = result["startedMs"] * 10**6
                original_finish_ns = result["finishedMs"] * 10**6
                # Require actual observations near both ends of the supervised
                # lifetime, not merely a single early observation.
                tolerance = 120*10**9
                if first_live_node is None or last_live_node is None or not (
                    0 <= first_live_node["wallNs"]-original_start_ns <= tolerance and
                    0 <= original_finish_ns-last_live_node["wallNs"] <= tolerance and
                    last_live_node["monotonicNs"]-first_live_node["monotonicNs"] >= q.DAY*10**9-2*tolerance
                ):
                    issue("live Node observations do not span the completed run")
                if node_id is None or result.get("pid") != node_id["pid"] or node_id["parentPid"] != proc.pid:
                    issue("Node process identity does not match result")
                if supervisor_id is None or result.get("finishedMs",0)*10**6 > final["wallNs"]+120*10**9:
                    issue("supervisor process identity or clock not observed")
            except Exception:
                issue("offline evidence recheck failed")
        else:
            issue("supervisor did not exit zero")
        if final.get("inputsMatch") is not True:
            issue("completed candidate identity not rechecked")
        final["localObservationComplete"] = not issues
        with exclusive(output/"observer-result.json") as f:
            emit(f, final)
    print(json.dumps(final,sort_keys=True))
    return 0 if final["localObservationComplete"] else 1


if __name__=="__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--root",type=Path,required=True)
    p.add_argument("--output",type=Path,required=True)
    p.add_argument("--pins",type=Path,required=True)
    a = p.parse_args()
    signal.signal(signal.SIGTERM,stop)
    try:
        sys.exit(run(a.root.resolve(strict=True),a.output.resolve(),a.pins.resolve(strict=True)))
    except (Exception,KeyboardInterrupt):
        sys.exit("observer failed or interrupted; preserve any records, do not resume")
