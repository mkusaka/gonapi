"""Independently recheck a transferred, completed qualification; never resume it."""

import argparse
import json
import os
from pathlib import Path
import re
import subprocess
import sys

import qualify as q

DIGEST_FIELDS = {"sourceSha256", "binarySha256", "packageSha256", "supervisorSha256", "checkerSha256"}


def unique_fields(pairs):
    record = {}
    for key, value in pairs:
        q.check(key not in record, "duplicate metadata field")
        record[key] = value
    return record


def record(path):
    q.check(path.is_file() and not path.is_symlink(), f"missing or linked {path.name}")
    # Supervisor metadata is small; the much larger transcript is checked separately.
    q.check(path.stat().st_size <= 64 * 1024, "unexpected metadata size")
    try:
        obj = json.loads(path.read_bytes(), object_pairs_hook=unique_fields)
    except (UnicodeError, ValueError):
        raise q.Rejected("invalid metadata JSON") from None
    q.check(isinstance(obj, dict), "invalid metadata record")
    return obj


def integer(obj, field, minimum=0):
    n = obj.get(field)
    q.check(type(n) is int and n >= minimum, f"invalid {field}")
    return n


def check_bundle(folder, pins):
    q.check(set(pins) == DIGEST_FIELDS | {"revision", "node"}, "incorrect pin schema")
    q.check(all(isinstance(v, str) for v in pins.values()), "invalid pin type")
    q.check(all(re.fullmatch("[0-9a-f]{64}", pins[k]) for k in DIGEST_FIELDS)
            and re.fullmatch("[0-9a-f]{40}([0-9a-f]{24})?", pins["revision"])
            and re.fullmatch(r"v\d+\.\d+\.\d+", pins["node"]), "invalid candidate pins")
    tools = Path(__file__).resolve().parent
    checker = tools / "candidate.cjs"
    q.check(q.digest(checker) == pins["checkerSha256"]
            and q.digest(tools / "qualify.py") == pins["supervisorSha256"],
            "local checker or supervisor does not match candidate")

    # Insist on a physical path to the copied bundle, including its ancestors.
    path = folder.absolute()
    q.check(not any(p.is_symlink() for p in (path, *path.parents)), "linked evidence directory")
    q.check(path.is_dir(), "evidence directory missing")
    start = record(folder / "start.json")
    proc = record(folder / "process.json")
    final = record(folder / "result.json")
    expected_start = (pins.keys() - {"checkerSha256"}) | {"mode", "startedMs"}
    q.check(start.keys() == expected_start and proc.keys() == {"pid"}, "unexpected metadata fields")
    q.check(final.get("passed") is True and "failure" not in final, "supervisor did not record success")
    q.check(final.keys() == expected_start | {"passed", "exitCode", "supervisedMs", "finishedMs",
                                               "pid", "logSha256"}, "unexpected result fields")
    for key in pins.keys() - {"checkerSha256"}:
        q.check(start.get(key) == pins[key] and final.get(key) == pins[key], f"{key} does not match candidate")
    q.check(start.get("mode") in ("git", "export") and final.get("mode") == start["mode"], "mode mismatch")
    q.check(integer(start, "startedMs", 1) == integer(final, "startedMs", 1), "start time mismatch")
    q.check(integer(proc, "pid", 1) == integer(final, "pid", 1), "process mismatch")
    q.check(integer(final, "exitCode") == 0, "supervisor did not record success")
    integer(final, "finishedMs", 1)
    # capture() allows five minutes for the final sample, then at most 30s
    # after both streams reach EOF for the child to terminate.
    q.check(integer(final, "supervisedMs", q.DAY * 1000) <= (q.DAY + 300 + 30) * 1000,
            "supervisor deadline exceeded")
    log = folder / "lifecycle.jsonl"
    q.check(log.is_file() and not log.is_symlink(), "missing or linked lifecycle.jsonl")
    q.check(q.digest(log) == final.get("logSha256"), "transcript digest mismatch")

    # Never execute code from the evidence directory or opt into the short profile.
    env = {k: v for k, v in os.environ.items() if k not in ("NODE_OPTIONS", "NODE_PATH")}
    try:
        summary = json.loads(q.command("node", str(checker), str(log.resolve()), env=env))
    except subprocess.TimeoutExpired:
        raise q.Rejected("transcript checker timed out") from None
    q.check(summary["elapsedMs"] <= (q.DAY + 300) * 1000, "transcript exceeds capture deadline")
    q.verify(summary, final)
    return {"evidence": "internally-consistent", "revision": pins["revision"],
            "sourceSha256": pins["sourceSha256"], "binarySha256": pins["binarySha256"],
            "packageSha256": pins["packageSha256"], "node": pins["node"],
            "summary": summary}


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("bundle", type=Path, help="folder containing the four original supervisor records")
    p.add_argument("--pins", type=Path, required=True, help="trusted candidate pins, independent of bundle")
    args = p.parse_args()
    try:
        print(json.dumps(check_bundle(args.bundle, record(args.pins)), sort_keys=True))
    except q.Rejected as exc:
        sys.exit(str(exc))
    except (OSError, ValueError, KeyError, TypeError):
        sys.exit("could not verify qualification evidence")
