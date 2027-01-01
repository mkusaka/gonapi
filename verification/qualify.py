"""Supervise one uninterrupted Linux qualification from the repository root."""

import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import select
import signal
import subprocess
import sys
import time

DAY = 86_400
INPUTS = ("go.mod", "go.sum", "cmd", "internal", "examples/basic", "napi",
          "verification/stress.cjs", "verification/candidate.cjs", "verification/qualify.py")


class Rejected(Exception):
    """Only fixed, public-safe diagnostics belong here."""


def check(ok, reason):
    if not ok:
        raise Rejected(reason)


def digest(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def manifest(names):
    entries = {}
    for name in names:
        root = Path(name)
        check(root.exists() and not root.is_symlink(), "missing or linked input")
        for path in root.rglob("*") if root.is_dir() else [root]:
            check(not path.is_symlink(), "linked input")
            if not path.is_dir():
                check(path.is_file(), "unexpected input type")
                entries[path.as_posix()] = digest(path)
    return hashlib.sha256(json.dumps(entries, sort_keys=True).encode()).hexdigest()


def command(*args, env=None):
    result = subprocess.run(args, env=env, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                            timeout=60, check=False)
    check(result.returncode == 0, "verification command failed")
    return result.stdout.strip()


def identity(args):
    source = manifest(INPUTS)
    if Path(".git").exists():
        check(command("git", "rev-parse", "HEAD").decode() == args.revision, "wrong revision")
        check(not command("git", "status", "--porcelain", "--", *INPUTS), "modified sources")
        mode = "git"
    else:
        check(args.source_sha256, "export requires a trusted source digest")
        mode = "export"
    if args.source_sha256:
        check(source == args.source_sha256, "source digest mismatch")
    package = manifest(("dist",))
    check(not any(Path("dist" + ext).exists() for ext in (".js", ".json", ".node")),
          "ambiguous addon resolution")
    check(json.loads(Path("dist/package.json").read_bytes()).get("main") == "index.js"
          and Path("dist/index.js").read_text().strip() == "'use strict'\nmodule.exports = require('./addon.node')",
          "unexpected package loader")
    check(digest(Path("dist/addon.node")) == args.binary_sha256, "binary digest mismatch")
    return dict(revision=args.revision, mode=mode, sourceSha256=source, packageSha256=package,
                binarySha256=args.binary_sha256, supervisorSha256=digest(Path(__file__)))


def exclusive(path):
    # Only the initial descriptor can write normally. Digest checks detect changes.
    stream = path.open("xb", buffering=0)
    os.fchmod(stream.fileno(), 0o400)
    return stream


def save(path, data):
    with exclusive(path) as stream:
        raw = json.dumps(data, sort_keys=True).encode() + b"\n"
        check(stream.write(raw) == len(raw), "short metadata write")
        os.fsync(stream.fileno())


def capture(log, env, result):
    total = hashlib.sha256()
    with exclusive(log) as output:
        start = time.monotonic()
        with subprocess.Popen(["node", "--expose-gc", "verification/stress.cjs", "--full"],
                              stdout=subprocess.PIPE, stderr=subprocess.PIPE, env=env) as child:
            result["pid"] = child.pid
            try:
                save(log.parent / "process.json", {"pid": child.pid})
                streams = [child.stdout, child.stderr]
                while streams:
                    remaining = DAY + 300 - (time.monotonic() - start)
                    check(remaining > 0, "supervisor deadline exceeded")
                    ready, _, _ = select.select(streams, [], [], min(300, remaining))
                    check(ready, "missing progress for five minutes")
                    for stream in ready:
                        chunk = os.read(stream.fileno(), 65536)
                        if not chunk:
                            streams.remove(stream)
                        elif stream is child.stderr:
                            for reason in ("warmup timeout: sync", "warmup timeout: async", "warmup timeout: lifecycle", "warmup timeout: workers", "warmup timeout", "round timeout: sync", "round timeout: async", "round timeout: lifecycle", "round timeout: workers", "round timeout", "Worker startup timed out",
                                           "Work settled before termination", "RSS growth exceeded configured budget"):
                                if reason.encode() in chunk:
                                    raise Rejected(reason)
                            raise Rejected("stress process wrote to stderr")
                        else:
                            check(output.write(chunk) == len(chunk), "short log write")
                            total.update(chunk)
                            os.fsync(output.fileno())
                result["exitCode"] = child.wait(timeout=30)
            finally:
                if child.poll() is None:
                    child.kill()
                    child.wait()
                result["exitCode"] = child.returncode
                result["supervisedMs"] = int((time.monotonic() - start) * 1000)
                result["logSha256"] = total.hexdigest()
    check(result["exitCode"] == 0, "stress process failed")


def verify(summary, result):
    elapsed = result["supervisedMs"]
    check(summary["sha256"] == result["logSha256"], "candidate digest mismatch")
    check(summary["profile"] == "24h" and DAY * 1000 <= summary["elapsedMs"] <= elapsed
          and elapsed - summary["elapsedMs"] <= 120000, "elapsed clocks disagree")
    check(abs(result["finishedMs"] - result["startedMs"] - elapsed) <= 120000,
          "wall clock discontinuity")


def run(args):
    check(sys.platform == "linux", "Linux required")
    check(re.fullmatch(r"[0-9a-f]{40}(?:[0-9a-f]{24})?", args.revision), "invalid revision")
    check(re.fullmatch(r"[0-9a-f]{64}", args.binary_sha256), "invalid binary digest")
    before = identity(args)
    env = {k: v for k, v in os.environ.items() if k not in ("NODE_OPTIONS", "NODE_PATH")}
    env.update(SOAK_SECONDS=str(DAY), MAX_RSS_GROWTH_MIB="256")
    version = command("node", "--version", env=env).decode()
    check(re.fullmatch(r"v[0-9]+\.[0-9]+\.[0-9]+", version), "unexpected Node version")
    folder = Path(args.output)
    folder.mkdir(mode=0o700, exist_ok=False)
    log = folder / "lifecycle.jsonl"
    result = dict(**before, node=version, startedMs=time.time_ns() // 1000000)
    save(folder / "start.json", result)
    result["passed"] = False
    try:
        capture(log, env, result)
        result["finishedMs"] = time.time_ns() // 1000000
        check(identity(args) == before, "inputs changed during qualification")
        summary = json.loads(command("node", "verification/candidate.cjs", log, env=env))
        verify(summary, result)
        check(digest(log) == result["logSha256"], "log changed during qualification")
        result["passed"] = True
    except Rejected as error:
        result["failure"] = str(error)
        raise
    finally:
        result.setdefault("finishedMs", time.time_ns() // 1000000)
        save(folder / "result.json", result)
    print(json.dumps(result, sort_keys=True))


def stop(*_):
    raise Rejected("supervisor interrupted")


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--print-source-sha256", action="store_true")
    parser.add_argument("--revision")
    parser.add_argument("--binary-sha256")
    parser.add_argument("--source-sha256")
    parser.add_argument("--output")
    args = parser.parse_args()
    signal.signal(signal.SIGTERM, stop)
    if args.print_source_sha256:
        print(manifest(INPUTS))
    else:
        check(args.revision and args.binary_sha256 and args.output, "missing qualification arguments")
        run(args)


if __name__ == "__main__":
    try:
        main()
    except Rejected as exc:
        sys.exit(str(exc))
    except (Exception, KeyboardInterrupt):
        sys.exit("qualification failed or output already exists")
