"""Recheck a completed local observer bundle without running or restarting it.

Internal consistency of transferred evidence is not host attestation.
"""

import argparse
import hashlib
import json
from pathlib import Path
import re
import sys

import check_qualification as c

q = c.q
SECOND = 10**9
TOL = 120 * SECOND
RECORDS = ("start.json", "process.json", "lifecycle.jsonl", "result.json")
STATES = set("RSDTtXZxPWI")


def check(ok, reason):
    q.check(ok, reason)


def fields(data, expected, what):
    check(isinstance(data, dict) and data.keys() == set(expected.split()), f"unexpected {what} fields")


def same_clock(a, b):
    return abs((a["wallNs"] - b["wallNs"]) - (a["monotonicNs"] - b["monotonicNs"])) <= TOL


def time_pair(row):
    return {"wallNs": c.integer(row, "wallNs", 1), "monotonicNs": c.integer(row, "monotonicNs")}


def sha(value):
    return isinstance(value, str) and re.fullmatch("[0-9a-f]{64}", value)


def get_host(row):
    host = row.get("host")
    fields(host, "bootSha256 hostSha256", "host")
    check(all(sha(digest) for digest in host.values()), "invalid host identity")
    return host


def proc(record, name):
    if record is None:
        return None
    fields(record, "pid parentPid startTicks state", name)
    pid = c.integer(record, "pid", 1)
    ppid = c.integer(record, "parentPid")
    ticks = c.integer(record, "startTicks")
    check(pid != ppid and isinstance(record["state"], str) and record["state"] in STATES,
          f"invalid {name} identity")
    live = record["state"] not in ("Z", "X", "x")
    return (pid, ppid, ticks, live)


def observe(log, start, final, run, initial_proc):
    """Validate each observation in order; derive, rather than trust, summary."""
    max_gap = 0
    past = None
    first_sup = first_node = first_node_clock = last_node_clock = None
    sup_id = node_id = None
    node_departed = supervisor_departed = supervisor_exited = False
    count = 0
    hasher = hashlib.sha256()
    check(log.is_file() and not log.is_symlink(), "missing or linked observations")
    check(0 < log.stat().st_size <= 16 * 1024 * 1024, "invalid observation size")
    with log.open("rb") as file:
        for raw in file:
            count += 1
            hasher.update(raw)
            check(raw.endswith(b"\n") and len(raw) <= 4096, "incomplete or oversized observation")
            try:
                row = json.loads(raw, object_pairs_hook=c.unique_fields)
            except (UnicodeError, ValueError):
                raise q.Rejected("invalid observation JSON") from None
            fields(row, "host wallNs monotonicNs supervisor recordedNodePid node supervisorExit", "sample")
            check(get_host(row) == get_host(start), "host/boot identity changed")
            now = time_pair(row)
            check(now["monotonicNs"] >= start["monotonicNs"] and same_clock(now, start),
                  "sample clock inconsistent with observer start")
            if past is None:
                check(now["monotonicNs"] - start["monotonicNs"] <= TOL, "late first observation")
            else:
                gap = now["monotonicNs"] - past["monotonicNs"]
                check(0 < gap <= TOL, "observation gap or nonmonotonic clock")
                max_gap = max(max_gap, gap)
            past = now

            sup = proc(row["supervisor"], "supervisor")
            node = proc(row["node"], "Node")
            exit = row["supervisorExit"]
            check(exit is None or (type(exit) is int and exit == 0), "nonzero observed supervisor exit")
            if supervisor_exited:
                check(exit == 0, "supervisor reappeared after exit")
            if exit == 0:
                supervisor_exited = True
            if sup is not None:
                if sup_id is not None:
                    check(sup[:3] == sup_id, "supervisor PID/start identity changed")
                if sup[3]:
                    check(not supervisor_departed, "supervisor reappeared")
                    if sup_id is None:
                        sup_id = sup[:3]
                        first_sup = row["supervisor"]
            if sup is None or not sup[3]:
                # While a supervisor is still reportedly running, a missing
                # observation is not evidence of continuous supervision.
                check(supervisor_exited, "live supervisor observation missing")
                supervisor_departed = True

            n_pid = row["recordedNodePid"]
            if n_pid is not None:
                check(type(n_pid) is int and n_pid == initial_proc, "recorded Node PID changed")
            if node_id is not None:
                check(n_pid == initial_proc, "recorded Node PID disappeared")
            if node is not None:
                check(n_pid == initial_proc and node[0] == initial_proc and sup_id is not None,
                      "unidentified Node observation")
                check(node[1] == sup_id[0] and node[2] >= sup_id[2], "Node parent/start mismatch")
                if node_id is not None:
                    check(node[:3] == node_id, "Node PID/start identity changed")
                if node[3]:
                    check(not node_departed, "Node reappeared after missing/dead observation")
                    # A sample may race with process exit. Any observation of
                    # live Node still requires a live, matching supervisor.
                    check(sup is not None and sup[3], "Node alive without supervisor observation")
                    if node_id is None:
                        node_id = node[:3]
                        first_node = row["node"]
                        first_node_clock = now
                    last_node_clock = now
            if node_id is not None and (node is None or not node[3]):
                node_departed = True

    check(count > 0 and supervisor_exited, "missing final exit observation")
    check(sup_id is not None and node_id is not None and node_departed,
          "missing supervisor, live Node or final Node departure observation")
    end = time_pair(final)
    check(0 <= end["monotonicNs"] - past["monotonicNs"] <= TOL and same_clock(end, start),
          "observer result clock inconsistent")
    check(0 <= run["startedMs"] * 10**6 - start["wallNs"] <= TOL,
          "observer start not near actual run start")
    check(0 <= first_node_clock["wallNs"] - run["startedMs"] * 10**6 <= TOL,
          "first live Node not near actual run start")
    check(0 <= run["finishedMs"] * 10**6 - last_node_clock["wallNs"] <= TOL
          and 0 <= final["wallNs"] - run["finishedMs"] * 10**6 <= TOL,
          "last live Node not near actual run end")
    check(last_node_clock["monotonicNs"] - first_node_clock["monotonicNs"]
          >= q.DAY * SECOND - 2 * TOL, "live Node observations do not span the run")

    return {"samples": count, "observationSha256": hasher.hexdigest(), "maxObservationGapNs": max_gap,
            "supervisorIdentity": first_sup, "nodeIdentity": first_node,
            "firstLiveNode": first_node_clock, "lastLiveNode": last_node_clock}


def check_prior_summary(receipt, summary, pins):
    # The real observer launched with the original four-field result schema.
    # Later offline readers also report source, package and Node identities.
    # Both schemas are closed: compare ALL provided fields; never accept arbitrary
    # subsets or ignore unknown fields, and verify the full candidate above.
    legacy = {"evidence", "revision", "binarySha256", "summary"}
    expanded = legacy | {"sourceSha256", "packageSha256", "node"}
    check(isinstance(receipt, dict) and receipt.keys() in (legacy, expanded),
          "unknown offline summary schema")
    expected = summary | {k:pins[k] for k in ("sourceSha256", "packageSha256", "node")}
    check(receipt == {k:expected[k] for k in receipt}, "offline summary mismatch")


def check_observer(folder, pins, observer_sha):
    check(sha(observer_sha), "invalid observer pin")
    observer = Path(__file__).resolve().parent/"observe_qualification.py"
    check(q.digest(observer) == observer_sha, "local observer code does not match pin")
    # Re-run the original checker to enforce every workload/duration/digest
    # invariant. Never call code shipped alongside the transferred records.
    summary = c.check_bundle(folder / "run", pins)
    start = c.record(folder / "observer-start.json")
    final = c.record(folder / "observer-result.json")
    fields(start, "purpose candidate nodeVersion GOMAXPROCS host observerSha256 wallNs monotonicNs",
           "observer start")
    fields(final, "candidate nodeVersion host initial samples issues wallNs monotonicNs "
           "supervisorIdentity nodeIdentity maxObservationGapNs firstLiveNode lastLiveNode "
           "exitCode observationSha256 start.jsonSha256 process.jsonSha256 lifecycle.jsonlSha256 "
           "result.jsonSha256 offlineRecheck inputsMatch localObservationComplete", "observer result")
    check(start["purpose"] == "full continuous qualification observer"
          and start["GOMAXPROCS"] == "2" and start["observerSha256"] == observer_sha,
          "observer code or configured profile mismatch")
    time_pair(start)
    time_pair(final)
    check(final["initial"] == start and get_host(final) == get_host(start)
          and start["candidate"] == final["candidate"] and start["nodeVersion"] == final["nodeVersion"] == pins["node"],
          "observer metadata mismatch")
    check(final["issues"] == [] and final["localObservationComplete"] is True
          and final["inputsMatch"] is True and c.integer(final, "exitCode") == 0,
          "observer did not record success")
    check_prior_summary(final["offlineRecheck"], summary, pins)
    inner = c.record(folder / "run" / "start.json")
    candidate = {k:v for k,v in inner.items() if k not in ("node", "startedMs")}
    check(start["candidate"] == candidate, "observer/candidate identity mismatch")
    for filename in RECORDS:
        check(q.digest(folder / "run" / filename) == final[filename + "Sha256"], "supervised file digest mismatch")
    result = c.record(folder / "run" / "result.json")
    # The observed supervisor's actual terminal stdout must agree with the
    # retained result, and stderr must be empty.
    check(c.record(folder / "supervisor.stdout") == result, "supervisor terminal record mismatch")
    stderr = folder / "supervisor.stderr"
    check(stderr.is_file() and not stderr.is_symlink() and stderr.stat().st_size == 0,
          "missing, linked or nonempty supervisor stderr")
    log = folder / "host-observations.jsonl"
    observed = observe(log, start, final, result, c.record(folder/"run"/"process.json")["pid"])
    check(q.digest(log) == observed["observationSha256"] == final["observationSha256"],
          "observation digest mismatch")
    for k, v in observed.items():
        check(final[k] == v, "derived observation summary mismatch")
    return {"evidence": "internally-consistent-local-observer", "qualification": summary,
            "observations": observed}


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("bundle", type=Path)
    p.add_argument("--pins", type=Path, required=True)
    p.add_argument("--observer-sha256", required=True,
                   help="independently recorded observer code digest, not taken from bundle")
    args = p.parse_args()
    try:
        print(json.dumps(check_observer(args.bundle, c.record(args.pins), args.observer_sha256), sort_keys=True))
    except q.Rejected as exc:
        sys.exit(str(exc))
    except (OSError, ValueError, KeyError, TypeError):
        sys.exit("could not verify observation evidence")
