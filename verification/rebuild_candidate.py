"""Validate two independently built standalone candidates before artifact staging."""

import argparse
import json
import os
from pathlib import Path
import re
import shutil
import sys

import qualify as q

# Matches the existing npm install allowlist in tests/basic.test.cjs.
NPM_FILES = set(("addon.node", "index.js", "index.mjs", "index.d.ts", "package.json",
             "THIRD-PARTY-NOTICES.txt", "stream.cjs", "stream.mjs", "stream.d.cts",
             "stream.d.mts"))
# The generated local output receipt is not an npm member, but it is part of
# the exact standalone dist hashed by the continuous qualification.
FILES = NPM_FILES | {".gonapi-output"}
PINS = set(("revision", "sourceSha256", "binarySha256", "packageSha256",
            "supervisorSha256", "checkerSha256", "node"))


def check(ok, reason):
    q.check(ok, reason)


def read(path):
    check(path.is_file() and not path.is_symlink(), "missing or linked metadata")
    try:
        data = json.loads(path.read_bytes())
    except (ValueError, UnicodeError):
        raise q.Rejected("invalid metadata") from None
    check(isinstance(data, dict), "invalid metadata record")
    return data


def package_files(path):
    check(path.is_dir() and not path.is_symlink(), "missing or linked dist")
    check({p.name for p in path.iterdir()} == FILES, "unexpected standalone package files")
    hashes = {}
    for name in sorted(FILES):
        p = path / name
        check(p.is_file() and not p.is_symlink(), "invalid or linked dist member")
        data = p.read_bytes()
        # The builder itself checks release binary locations. Also check
        # the JS/metadata surface to prevent accidental build paths in a
        # public artifact; do not print matching private values.
        private = [Path(__file__).resolve().parent.parent, path.resolve().parent,
                   path.resolve().parent.parent, Path.home()]
        if os.environ.get("RUNNER_TEMP"):
            private.append(Path(os.environ["RUNNER_TEMP"]))
        for loc in private:
            text = str(loc)
            if len(text) > 3 and loc.is_absolute():
                check(text.encode() not in data and text.encode("utf-16le") not in data,
                      "build location embedded in candidate")
        hashes[name] = q.digest(p)
    check(read(path/".gonapi-output") == {name:hashes[name] for name in NPM_FILES},
          "generated output receipt mismatch")
    manifest = read(path/"package.json")
    check(manifest.get("main") == "index.js" and manifest.get("name") == "basic"
          and (path/"index.js").read_text().strip() == "'use strict'\nmodule.exports = require('./addon.node')",
          "unexpected standalone loader")
    declared = manifest.get("files")
    check(isinstance(declared,list) and len(declared)==len(NPM_FILES)-1
          and set(declared) == NPM_FILES - {"package.json"}, "incorrect npm allowlist")
    return hashes


def collect(arm, pins):
    check(set(pins) == PINS - {"binarySha256","packageSha256"}, "invalid candidate pin fields")
    check(re.fullmatch(r"[0-9a-f]{40}(?:[0-9a-f]{24})?", pins["revision"])
          and all(re.fullmatch(r"[0-9a-f]{64}", pins[k])
                  for k in ("sourceSha256","supervisorSha256","checkerSha256"))
          and pins["node"] == "v24.24.0", "invalid candidate pins")
    prior = Path.cwd()
    os.chdir(arm)
    try:
        check(q.manifest(q.INPUTS) == pins["sourceSha256"], "export source digest mismatch")
        check(q.digest(Path("verification/qualify.py")) == pins["supervisorSha256"]
              and q.digest(Path("verification/candidate.cjs")) == pins["checkerSha256"],
              "export supervisor or checker mismatch")
        files = package_files(Path("dist"))
        return {"pins":pins | {"binarySha256":files["addon.node"],
                              "packageSha256":q.manifest(("dist",))},
                "distFiles":files}
    finally:
        os.chdir(prior)


def emit(path, value):
    with path.open("x", encoding="utf-8") as file:
        json.dump(value,file,indent=2,sort_keys=True)
        file.write("\n")


def stage(primary, independent, output, npm, libc):
    check(primary.resolve() != independent.resolve(), "requires two distinct build directories")
    a,b = read(primary/"receipt.json"),read(independent/"receipt.json")
    check(a == b and set(a) == {"pins","distFiles"} and set(a["pins"]) == PINS,
          "independent candidate digests differ")
    check(set(a["distFiles"]) == FILES, "unexpected candidate inventory")
    inputs = {k:v for k,v in a["pins"].items() if k not in ("binarySha256","packageSha256")}
    # Independently reconstruct each receipt from source and package on disk.
    for d in (primary,independent):
        check(collect(d/"source",inputs) == a, "candidate changed since its tests")
    check(re.fullmatch(r"\d+\.\d+\.\d+",npm)
          and re.fullmatch(r"glibc \d+\.\d+",libc), "invalid toolchain evidence")
    output.mkdir(mode=0o700, exist_ok=False)
    shutil.copytree(primary/"source"/"dist",output/"dist")
    check(package_files(output/"dist") == a["distFiles"], "artifact copy digest mismatch")
    old = Path.cwd()
    os.chdir(output)
    try:
        check(q.manifest(("dist",)) == a["pins"]["packageSha256"], "artifact package digest mismatch")
        emit(Path("candidate-pins.json"),a["pins"])
        emit(Path("build-evidence.json"),{"revision":a["pins"]["revision"],"go":"go1.27.5",
                                            "node":a["pins"]["node"],"zig":"0.14.1","npm":npm,"libc":libc,
                                            "target":"linux-x64-gnu","independentBuilds":2,
                                            "identicalDistContents":True,"qualification":"not-run",
                                            "primary":a,"independent":b})
        with Path("dist-sha256.txt").open("x",encoding="utf-8") as manifest:
            for name,digest in sorted(a["distFiles"].items()):
                manifest.write(f"{digest}  dist/{name}\n")
    finally:
        os.chdir(old)


def main():
    p=argparse.ArgumentParser(description=__doc__)
    sub=p.add_subparsers(dest="command",required=True)
    single=sub.add_parser("collect")
    for field in ("revision","source-sha256","supervisor-sha256","checker-sha256","node-version"):
        single.add_argument("--"+field,required=True)
    single.add_argument("--arm",type=Path,required=True)
    single.add_argument("--receipt",type=Path,required=True)
    both=sub.add_parser("stage")
    for field in ("primary","independent","output"):
        both.add_argument("--"+field,type=Path,required=True)
    both.add_argument("--npm-version",required=True)
    both.add_argument("--libc-version",required=True)
    a=p.parse_args()
    if a.command=="collect":
        pins={"revision":a.revision,"sourceSha256":a.source_sha256,
              "supervisorSha256":a.supervisor_sha256,"checkerSha256":a.checker_sha256,
              "node":a.node_version}
        emit(a.receipt,collect(a.arm,pins))
    else:
        stage(a.primary,a.independent,a.output,a.npm_version,a.libc_version)


if __name__=="__main__":
    try:
        main()
    except q.Rejected as exc:
        sys.exit(str(exc))
    except (OSError,ValueError,TypeError,KeyError):
        sys.exit("could not verify candidate rebuild evidence")
