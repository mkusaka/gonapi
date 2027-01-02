"""One paired, bounded hosted Node-version diagnostic. Never a qualification."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import select
import shutil
import signal
import statistics
import subprocess
import sys
import time
from types import ModuleType, SimpleNamespace

VERSIONS = ("v24.24.0", "v26.15.1")
TARGET = 2723
SECONDS = 7200
BUDGET = 256
MIB = 1048576
PROFILE = "paired-node-runtime-diagnostic"
RSS_LABEL = b"RSS growth exceeded configured budget"
MEMORY = ("rss", "heapTotal", "heapUsed", "external", "arrayBuffers")
STAGES = ("syncMs", "asyncMs", "lifecycleMs", "workerMs")
SMAPS = ("Rss", "Pss", "Pss_Anon", "Pss_File", "Pss_Shmem", "Anonymous",
         "Private_Clean", "Private_Dirty", "LazFree", "Swap")
PINS = {"revision", "sourceSha256", "binarySha256", "packageSha256", "supervisorSha256", "checkerSha256", "node"}
SHA_RE = re.compile(r"[0-9a-f]{64}")


class Invalid(Exception):
    pass


def check(condition, reason):
    if not condition:
        raise Invalid(reason)


def sha(path):
    with path.open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def save(path, data):
    with path.open("xb") as f:
        os.fchmod(f.fileno(), 0o400)
        f.write(json.dumps(data, sort_keys=True).encode() + b"\n")
        f.flush()
        os.fsync(f.fileno())


def read(path):
    return json.loads(path.read_bytes())


def integer(value, minimum=0):
    return type(value) is int and minimum <= value <= (1 << 53) - 1


def validate_pins(pins):
    check(type(pins) is dict and set(pins) == PINS and pins["node"] == VERSIONS[0],
          "invalid original pin schema")
    check(all(type(pins[key]) is str and SHA_RE.fullmatch(pins[key]) for key in PINS - {"revision", "node"}),
          "invalid original pin digests")
    check(type(pins["revision"]) is str and re.fullmatch("[0-9a-f]{40}(?:[0-9a-f]{24})?", pins["revision"]),
          "invalid revision")
    return pins


def memory(obj):
    check(all(integer(obj.get(k)) for k in MEMORY), "invalid memory sample")
    check(obj["rss"] > 0 and obj["heapTotal"] >= obj["heapUsed"], "inconsistent memory sample")


class Transcript:
    """Keep the original bytes separate; validate complete lines and original count/budget rules."""
    def __init__(self):
        self.pending = b""
        self.warmup = None
        self.rows = []

    def feed(self, chunk):
        self.pending += chunk
        check(len(self.pending) <= 2 * MIB, "oversized transcript line")
        while b"\n" in self.pending:
            line, self.pending = self.pending.split(b"\n", 1)
            try:
                row = json.loads(line)
            except (ValueError, UnicodeError):
                raise Invalid("invalid transcript JSON") from None
            check(type(row) is dict, "invalid transcript record")
            if self.warmup is None:
                check(set(row) == {"warmup"} and type(row["warmup"]) is dict
                      and set(row["warmup"]) == set(MEMORY), "missing or invalid warmup")
                memory(row["warmup"])
                self.warmup = row["warmup"]
                continue
            n = len(self.rows) + 1
            check(set(row) == set(MEMORY) | {"round", "sync", "async", "workers", "elapsedMs", "growthMiB", "stages"},
                  "unexpected workload record")
            memory(row)
            counts = ("round", "sync", "async", "workers")
            check(all(integer(row[k], 1) for k in counts)
                  and tuple(row[k] for k in counts) == (n, n * 1000000, n * 100000, n * 100),
                  "invalid workload counts")
            previous = self.rows[-1]["elapsedMs"] if self.rows else 0
            check(integer(row["elapsedMs"], 1) and 0 < row["elapsedMs"] - previous <= (120000 if self.rows else 240000),
                  "invalid sample time")
            check(type(row["growthMiB"]) in (int, float) and row["growthMiB"] == (row["rss"] - self.warmup["rss"]) / MIB,
                  "invalid RSS delta")
            check(type(row["stages"]) is dict and set(row["stages"]) == set(STAGES)
                  and all(integer(row["stages"][k]) for k in STAGES), "invalid stage timing")
            self.rows.append(row)

    @property
    def exceeded(self):
        return any(row["growthMiB"] > BUDGET for row in self.rows)

    def describe(self, n=None):
        n = len(self.rows) if n is None else n
        check(n <= len(self.rows), "missing common prefix")
        if not self.warmup or not n:
            return {"rounds": 0, "workers": 0, "rssWithinBudget": None, "partialTrailingBytes": len(self.pending)}
        rows = self.rows[:n]
        last = rows[-1]
        return {
            "rounds": n, "workers": last["workers"], "sync": last["sync"], "async": last["async"],
            "elapsedMs": last["elapsedMs"], "initialMemory": self.warmup,
            "finalMemory": {k: last[k] for k in MEMORY},
            "deltaMiB": {k: (last[k] - self.warmup[k]) / MIB for k in MEMORY},
            "peakRssGrowthMiB": max(0, *(row["growthMiB"] for row in rows)),
            "rssWithinBudget": not any(row["growthMiB"] > BUDGET for row in rows),
            "partialTrailingBytes": len(self.pending),
        }


def read_transcript(path):
    out = Transcript()
    with path.open("rb") as f:
        for chunk in iter(lambda: f.read(65536), b""):
            out.feed(chunk)
    return out


def process_sample(pid, started, round_count):
    """Optional low-frequency rollup; no addresses, names, maps, paths or environment."""
    try:
        lines = Path(f"/proc/{pid}/smaps_rollup").read_text().splitlines()
        stats = {}
        for line in lines:
            match = re.fullmatch(r"([A-Za-z_]+):\s+(\d+) kB", line)
            if match and match[1] in SMAPS:
                stats[match[1]] = int(match[2])
        if "Rss" not in stats:
            return None
        return {"elapsedMs": int((time.monotonic() - started) * 1000),
                "lastCompleteRound": round_count, "KiB": stats}
    except (OSError, UnicodeError, ValueError):
        return None


def capture(node, env, out, result):
    parser = Transcript()
    started = time.monotonic()
    last_progress = started
    next_sample = started
    stop = None
    stop_time = None
    stderr_hash = hashlib.sha256()
    stdout_hash = hashlib.sha256()
    stderr_length = 0
    stderr_tail = b""
    marker = False
    with (out / "lifecycle.jsonl").open("xb", buffering=0) as log, (out / "process-memory.jsonl").open("xb", buffering=0) as mem:
        os.fchmod(log.fileno(), 0o400)
        os.fchmod(mem.fileno(), 0o400)
        with subprocess.Popen([node, "--expose-gc", "verification/stress.cjs", "--full"],
                              stdout=subprocess.PIPE, stderr=subprocess.PIPE, env=env) as child:
            result["pid"] = child.pid
            save(out / "process.json", {"pid": child.pid})
            streams = [child.stdout, child.stderr]

            def observe():
                sample = process_sample(child.pid, started, len(parser.rows))
                if sample:
                    mem.write(json.dumps(sample, sort_keys=True).encode() + b"\n")

            def request_stop(reason):
                nonlocal stop, stop_time
                if stop is None:
                    stop = reason
                    stop_time = time.monotonic()
                    observe()
                    if child.poll() is None and reason != "rss-budget-exceeded":
                        child.terminate()

            try:
                while streams:
                    now = time.monotonic()
                    if now >= next_sample:
                        observe()
                        next_sample = now + 60
                    if stop is None and now >= started + SECONDS:
                        request_stop("duration-limit")
                    elif stop is None and now - last_progress >= 300:
                        request_stop("missing-progress")
                    if stop_time is not None and now - stop_time >= 10 and child.poll() is None:
                        child.kill()
                        result["forcedChildKillAfterStop"] = True
                    # Retain original stdout and classify stderr by the fixed assertion label.
                    ready, _, _ = select.select(streams, [], [], 2)
                    for stream in ready:
                        chunk = os.read(stream.fileno(), 65536)
                        if not chunk:
                            streams.remove(stream)
                            continue
                        if stream is child.stderr:
                            stderr_hash.update(chunk)
                            stderr_length += len(chunk)
                            marker = marker or RSS_LABEL in stderr_tail + chunk
                            stderr_tail = chunk[-len(RSS_LABEL):]
                        else:
                            check(log.write(chunk) == len(chunk), "short transcript write")
                            stdout_hash.update(chunk)
                            os.fsync(log.fileno())
                            parser.feed(chunk)
                            last_progress = time.monotonic()
                            if parser.exceeded:
                                request_stop("rss-budget-exceeded")
                            elif len(parser.rows) >= TARGET:
                                request_stop("target-observed")
                    if stderr_length and stop is None:
                        request_stop("rss-budget-exceeded" if marker else "unexpected-stderr")
                child.wait(timeout=30)
            finally:
                if child.poll() is None:
                    child.kill()
                    child.wait()
                result.update(exitCode=child.returncode, stopReason=stop or "natural-exit",
                              supervisedMs=int((time.monotonic()-started)*1000),
                              logSha256=stdout_hash.hexdigest(), stderrBytes=stderr_length,
                              stderrSha256=stderr_hash.hexdigest(), rssAssertionMarkerSeen=marker)
    return parser


def verdict(capture, parser):
    if parser.exceeded:
        return "rss-budget-exceeded"
    if capture.get("stderrBytes") or capture.get("forcedChildKillAfterStop"):
        return "unexpected-or-interrupted"
    if capture.get("stopReason") == "target-observed" and len(parser.rows) >= TARGET and capture.get("exitCode") in (-15, 0):
        return "target-samples-observed"
    if capture.get("stopReason") in ("duration-limit", "natural-exit") and (
        capture.get("supervisedMs", 0) >= SECONDS * 1000 and (len(parser.rows) >= 10)
        and capture.get("exitCode") in (-15, 0)
    ):
        return "time-bound-observed"
    return "unexpected-or-interrupted"


def setup(root, pins, version):
    check(sys.platform == "linux" and os.uname().machine == "x86_64", "Linux x64 required")
    path = root / "verification/qualify.py"
    raw = path.read_bytes()
    check(hashlib.sha256(raw).hexdigest() == pins["supervisorSha256"], "supervisor hash mismatch")
    q = ModuleType("pinned_supervisor")
    q.__file__ = str(path)
    exec(compile(raw, str(path), "exec"), q.__dict__)
    check(q.DAY == 86400, "private helper unexpectedly changed qualification duration")
    check(sha(root / "verification/candidate.cjs") == pins["checkerSha256"], "checker mismatch")
    node = shutil.which("node")
    check(node is not None, "Node missing")
    node = str(Path(node).resolve(strict=True))
    env = {k: v for k, v in os.environ.items()
           if k not in ("NODE_OPTIONS", "NODE_PATH", "LD_PRELOAD", "GOGC", "GOMEMLIMIT", "GODEBUG", "GLIBC_TUNABLES")
           and not k.startswith("MALLOC_")}
    env.update(GOMAXPROCS="2", SOAK_SECONDS=str(SECONDS), MAX_RSS_GROWTH_MIB=str(BUDGET))
    args = SimpleNamespace(revision=pins["revision"], source_sha256=pins["sourceSha256"], binary_sha256=pins["binarySha256"])

    def identity():
        candidate = q.identity(args)
        check(all(candidate.get(k) == pins[k] for k in PINS - {"checkerSha256", "node"}), "candidate pin mismatch")
        data = json.loads(q.command(node, "-p", "JSON.stringify({node:process.version,v8:process.versions.v8,napi:process.versions.napi})", env=env))
        check(data["node"] == version, "unexpected executed Node version")
        return {"candidate": candidate, "checkerSha256": sha(root / "verification/candidate.cjs"),
                "runtime": data, "nodeExecutableSha256": sha(Path(node)),
                "bootSha256": sha(Path("/proc/sys/kernel/random/boot_id")),
                "libc": q.command("getconf", "GNU_LIBC_VERSION").decode(), "platform": "linux-x64",
                "GOMAXPROCS": "2", "logicalCpus": os.cpu_count()}
    return q, node, env, identity


def run_arm(root, pins, version, output):
    root = root.resolve(strict=True)
    output = output.absolute()
    check(not output.exists() and output.parent.is_dir() and root not in output.parents, "new external output folder required")
    os.chdir(root)
    q, node, env, identity = setup(root, pins, version)
    before = identity()
    check(before["checkerSha256"] == pins["checkerSha256"], "checker integrity mismatch")
    output.mkdir(mode=0o700)
    start = {"diagnosticProfile": PROFILE, "qualification": "not-run", "candidatePins": pins,
             "executedNode": version, "identity": before, "rssBudgetMiB": BUDGET,
             "maxSeconds": SECONDS, "targetRounds": TARGET, "startedMs": time.time_ns()//1000000}
    save(output / "diagnostic-start.json", start)
    final = {"diagnosticProfile": PROFILE, "qualification": "not-run",
             "start": start, "capture": {}, "verdict": "unexpected-or-interrupted"}
    try:
        parser = capture(node, env, output, final["capture"])
        final["verdict"] = verdict(final["capture"], parser)
    except (Exception, KeyboardInterrupt):
        final["failure"] = "capture interrupted or invalid"
    finally:
        try:
            final["endIdentity"] = identity()
            final["inputsMatchAtEnd"] = final["endIdentity"] == before
            parser = read_transcript(output / "lifecycle.jsonl")
            final["observed"] = parser.describe()
            final["rawLogSha256"] = sha(output / "lifecycle.jsonl")
            final["memoryLogSha256"] = sha(output / "process-memory.jsonl")
            final["processSha256"] = sha(output / "process.json")
            check(final["inputsMatchAtEnd"] and final["rawLogSha256"] == final["capture"].get("logSha256"),
                  "candidate or log identity changed")
        except (Exception, KeyboardInterrupt):
            final["failure"] = "end identity or transcript recheck failed"
            final["verdict"] = "unexpected-or-interrupted"
        final["finishedMs"] = time.time_ns()//1000000
        save(output / "diagnostic-result.json", final)
    print(json.dumps(final, sort_keys=True))
    return int(final["verdict"] == "unexpected-or-interrupted")


def slopes(rows):
    x = [r["workers"] for r in rows]
    mx = statistics.mean(x)
    denom = sum((a - mx)**2 for a in x)
    if denom == 0:
        return None
    out = {}
    for k in MEMORY:
        my = statistics.mean(r[k] for r in rows)
        out[k] = sum((a-mx)*(r[k]-my) for a, r in zip(x, rows))/denom
    return out


def jumps(rows):
    return [{"round": b["round"], "heapTotalDeltaMiB": (b["heapTotal"]-a["heapTotal"])/MIB,
             "rssDeltaMiB": (b["rss"]-a["rss"])/MIB}
            for a,b in zip(rows,rows[1:]) if abs(b["heapTotal"]-a["heapTotal"]) >= MIB]


def read_arm(folder, pins, version):
    result = read(folder / "diagnostic-result.json")
    start = read(folder / "diagnostic-start.json")
    parser = read_transcript(folder / "lifecycle.jsonl")
    check(result["diagnosticProfile"] == PROFILE and result["qualification"] == "not-run"
          and result["start"] == start and start["candidatePins"] == pins and start["executedNode"] == version,
          "arm candidate identity mismatch")
    check(start["identity"] == result["endIdentity"] and result["inputsMatchAtEnd"], "arm identity changed")
    check(start["identity"]["runtime"]["node"] == version, "wrong runtime identity")
    check(all(start["identity"]["candidate"].get(k) == pins[k] for k in PINS-{"checkerSha256","node"})
          and start["identity"]["checkerSha256"] == pins["checkerSha256"], "arm pin mismatch")
    check(result["observed"] == parser.describe() and result["verdict"] == verdict(result["capture"], parser),
          "arm summary mismatch")
    check(result["rawLogSha256"] == result["capture"]["logSha256"] == sha(folder / "lifecycle.jsonl")
          and result["memoryLogSha256"] == sha(folder / "process-memory.jsonl")
          and result["processSha256"] == sha(folder / "process.json"), "arm log mismatch")
    check(result["verdict"] != "unexpected-or-interrupted" and len(parser.rows) >= 10, "arm incomplete")
    return result, parser


def compare(a, b, pins, output):
    first, x = read_arm(a, pins, VERSIONS[0])
    second, y = read_arm(b, pins, VERSIONS[1])
    ia = first["start"]["identity"]; ib = second["start"]["identity"]
    check(all(ia[k] == ib[k] for k in ("bootSha256", "libc", "platform", "GOMAXPROCS", "logicalCpus", "candidate", "checkerSha256")),
          "different runner or candidate")
    check(first["finishedMs"] <= second["start"]["startedMs"], "arms not sequential")
    n = min(len(x.rows),len(y.rows),TARGET)
    arms = {VERSIONS[0]: x, VERSIONS[1]: y}
    changes = {version: jumps(t.rows[:n]) for version,t in arms.items()}
    boundaries = sorted({101,n+1} | {j["round"] for js in changes.values() for j in js if 101<j["round"]<=n})
    ranges = [(101,n)] if n >= 200 else []
    ranges += [(lo,hi-1) for lo,hi in zip(boundaries,boundaries[1:]) if hi-lo>=100]
    # Common windows and breakpoints from both arms, not individually cherry-picked.
    samples = [{"firstRound":lo,"lastRound":hi,
                "bytesPerWorker":{version:slopes(t.rows[lo-1:hi]) for version,t in arms.items()}}
               for lo,hi in ranges]
    report = {"diagnosticProfile":PROFILE,"qualification":"not-run","comparison":"observed diagnostics only",
              "candidatePins":pins,"commonRounds":n,"commonWorkers":n*100,
              "arms":{VERSIONS[0]:{"verdict":first["verdict"],"commonPrefix":x.describe(n)},
                      VERSIONS[1]:{"verdict":second["verdict"],"commonPrefix":y.describe(n)}},
              "heapTotalJumps":changes,"commonWindowSlopes":samples,
              "note":"heapTotal and RSS are not interchangeable accounting; no subtraction or budget credit"}
    save(output,report)
    print(json.dumps(report,sort_keys=True))
    return 0


def interruption(*_):
    raise KeyboardInterrupt


def main():
    p = argparse.ArgumentParser(description=__doc__)
    sp = p.add_subparsers(dest="command",required=True)
    r = sp.add_parser("arm")
    r.add_argument("--root",type=Path,required=True)
    r.add_argument("--pins",type=Path,required=True)
    r.add_argument("--node",choices=VERSIONS,required=True)
    r.add_argument("--output",type=Path,required=True)
    c = sp.add_parser("compare")
    c.add_argument("--node24",type=Path,required=True)
    c.add_argument("--node26",type=Path,required=True)
    c.add_argument("--pins",type=Path,required=True)
    c.add_argument("--output",type=Path,required=True)
    a=p.parse_args()
    pins=validate_pins(read(a.pins))
    signal.signal(signal.SIGTERM,interruption)
    if a.command=="arm":
        return run_arm(a.root,pins,a.node,a.output)
    return compare(a.node24,a.node26,pins,a.output)


if __name__=="__main__":
    try:
        sys.exit(main())
    except (Exception,KeyboardInterrupt):
        sys.exit("diagnostic input, setup or evidence error; no qualification credit")
