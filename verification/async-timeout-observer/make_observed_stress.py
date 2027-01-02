#!/usr/bin/env python3
"""Generate a separate diagnostic stress copy; never use it for qualification."""
import argparse
import hashlib
import pathlib

STRESS_SHA256 = "6a81186d11875b78fe08f15635e0d43efabceeafe11c36a3926293568b65d71e"

def transform(source):
    if hashlib.sha256(source).hexdigest() != STRESS_SHA256:
        raise ValueError("stress source does not match candidate 825d9444")
    body = source.decode("utf-8")
    replacements = [
        ("let phase = 'startup'\n", "let phase = 'startup'\nconst observation = isMainThread ? require('./async-observe.cjs').createObserver(addon) : null\n"),
        ("  run().catch(error => {\n", "  run().catch(error => {\n    observation.failure(phase)\n"),
        ("  const asyncStart = performance.now()\n", "  const asyncStart = performance.now()\n  observation.begin(promiseCount)\n"),
        ("    const batch = Array.from({ length: Math.min(limit, promiseCount - start) },\n", "    observation.batchStarting(start, Math.min(limit, promiseCount - start))\n    const batch = Array.from({ length: Math.min(limit, promiseCount - start) },\n"),
        ("    const results = await Promise.all(batch)\n", "    observation.batchSubmitted(batch.length)\n    const results = await Promise.all(batch)\n    observation.batchResolved()\n"),
        ("      if (value !== 2 * (start + i)) throw Error('async result mismatch')\n    }\n  }\n\n  stages.asyncMs", "      if (value !== 2 * (start + i)) throw Error('async result mismatch')\n    }\n    observation.batchValidated(results.length)\n  }\n  observation.end()\n\n  stages.asyncMs"),
        ("    console.error('warmup timeout: ' + phase)\n", "    console.error('warmup timeout: ' + phase)\n    observation.timeout(phase, 'warmup')\n"),
        ("  await exercise(10000, 1000, 2)\n", "  observation.setRound(0)\n  await exercise(10000, 1000, 2)\n"),
        ("      console.error('round timeout: ' + phase)\n", "      console.error('round timeout: ' + phase)\n      observation.timeout(phase, 'round')\n"),
        ("    const stages = await exercise(...sizes)\n", "    observation.setRound(round + 1)\n    const stages = await exercise(...sizes)\n"),
    ]
    for old, new in replacements:
        if body.count(old) != 1:
            raise ValueError("nonunique transformation anchor")
        body = body.replace(old, new, 1)
    return body.encode("utf-8")

def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("source", type=pathlib.Path, help="fixed, original candidate verification/stress.cjs (read only)")
    parser.add_argument("output_dir", type=pathlib.Path, help="new independent verification directory in a diagnostic-only staging root")
    args = parser.parse_args()
    source = args.source.resolve()
    out = args.output_dir.resolve()
    candidate_root = source.parent.parent
    if out == candidate_root or candidate_root in out.parents:
        parser.error("output must be beside a diagnostic copy of dist, not under the original candidate root")
    data = transform(source.read_bytes())
    observer = pathlib.Path(__file__).with_name("async-observe.cjs").read_bytes()
    out.mkdir(parents=True, exist_ok=False)
    with (out / "stress-observed.cjs").open("xb") as f:
        f.write(data)
    with (out / "async-observe.cjs").open("xb") as f:
        f.write(observer)
    print("generated diagnostic copy", hashlib.sha256(data).hexdigest())

if __name__ == "__main__":
    main()
