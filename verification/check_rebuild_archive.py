"""Check a candidate rebuild ZIP and trusted Git inputs without extracting or executing it.

Pass the ZIP SHA-256 and revision independently confirmed from the successful
qualification-rebuild workflow's artifact/run metadata, not from the ZIP.
This checks consistency and transfer identity, not runtime qualification or a
cryptographic attestation of how the candidate was built.
"""

import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import stat
import struct
import subprocess
import sys
import zipfile
import zlib

# Always run the trusted local reader, never code from the received archive.
from qualify import INPUTS
from rebuild_candidate import NPM_FILES as NPM, FILES as DIST, PINS

METADATA = {"candidate-pins.json", "build-evidence.json", "dist-sha256.txt"}
MEMBERS = METADATA | {"dist/" + name for name in DIST}
DIGESTS = PINS - {"revision", "node"}
SHA = re.compile(r"[0-9a-f]{64}")
OID = re.compile(r"[0-9a-f]{40}(?:[0-9a-f]{24})?")
MIB = 1024 * 1024


class Rejected(Exception):
    pass


def check(condition, reason):
    if not condition:
        raise Rejected(reason)


def digest(data):
    return hashlib.sha256(data).hexdigest()


def manifest(entries):
    # Mirrors qualify.py's content-path manifest, not ZIP ordering/timestamps.
    return digest(json.dumps(entries, sort_keys=True).encode())


def unique(pairs):
    obj = {}
    for key, value in pairs:
        check(key not in obj, "duplicate metadata field")
        obj[key] = value
    return obj


def record(data):
    try:
        obj = json.loads(data, object_pairs_hook=unique)
    except (UnicodeError, ValueError):
        raise Rejected("invalid JSON metadata") from None
    check(type(obj) is dict, "invalid metadata structure")
    return obj


def git(repo, *args):
    # Never let a repository's partial-clone configuration fetch missing
    # objects. No checkout, filters, hooks, or source-code execution.
    env = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
    env.update(GIT_NO_LAZY_FETCH="1", GIT_TERMINAL_PROMPT="0", GIT_OPTIONAL_LOCKS="0")
    result = subprocess.run(["git", "--no-pager", "--no-replace-objects", "-C",
                             str(repo), *args], env=env, stdout=subprocess.PIPE,
                            stderr=subprocess.DEVNULL, timeout=10, check=False)
    check(result.returncode == 0, "cannot read trusted Git revision locally")
    return result.stdout


def source_identity(repo, revision):
    check(OID.fullmatch(revision), "expected full Git revision")
    check(git(repo, "rev-parse", "--verify", revision + "^{commit}").decode().strip() == revision,
          "trusted commit identity mismatch")
    # Get the exact commit's blobs, not currently modified/staged/ignored files.
    rows = git(repo, "ls-tree", "-r", "-z", "--full-tree", revision, "--", *INPUTS)
    entries = {}
    for row in rows.split(b"\0"):
        if not row:
            continue
        meta, name = row.split(b"\t", 1)
        mode, kind, oid = meta.decode("ascii").split()
        name = name.decode("utf-8")
        check(mode in {"100644", "100755"} and kind == "blob" and OID.fullmatch(oid),
              "unexpected linked or special source input")
        check(any(name == i or name.startswith(i+"/") for i in INPUTS) and name not in entries,
              "unexpected source path")
        entries[name] = digest(git(repo, "cat-file", "blob", oid))
    check(all(any(name == i or name.startswith(i+"/") for name in entries) for i in INPUTS),
          "missing qualification source inputs")
    return {"revision": revision, "sourceSha256": manifest(entries),
            "supervisorSha256": entries["verification/qualify.py"],
            "checkerSha256": entries["verification/candidate.cjs"], "node":"v24.24.0"}


def load_archive(path, expected_sha):
    check(SHA.fullmatch(expected_sha), "expected full archive SHA-256")
    path = path.absolute()
    check(not any(p.is_symlink() for p in (path, *path.parents)) and path.is_file(),
          "expected physical ZIP file")
    files = {}
    with path.open("rb") as fh:
        initial = os.fstat(fh.fileno())
        check(stat.S_ISREG(initial.st_mode) and 0 < initial.st_size <= 64*MIB, "unexpected ZIP size")
        check(hashlib.file_digest(fh,"sha256").hexdigest() == expected_sha, "archive SHA-256 mismatch")
        fh.seek(0)
        with zipfile.ZipFile(fh) as z:
            seen = set()
            total = 0
            for member in z.infolist():
                name = member.filename
                # ZIP path truncation at embedded NUL must never alias a valid name.
                check(name == member.orig_filename and name not in seen, "duplicate or malformed ZIP member")
                seen.add(name)
                mode = member.external_attr >> 16
                kind = stat.S_IFMT(mode)
                check(member.compress_type in (zipfile.ZIP_STORED, zipfile.ZIP_DEFLATED)
                      and not (member.flag_bits & 1), "unsupported ZIP member encoding")
                if name == "dist/":
                    check(member.is_dir() and kind in (0, stat.S_IFDIR) and member.file_size == 0,
                          "unexpected ZIP directory")
                    continue
                check(name in MEMBERS and not member.is_dir() and kind in (0, stat.S_IFREG),
                      "unexpected ZIP member or nonregular file")
                limit = 32*MIB if name == "dist/addon.node" else 256*1024
                check(0 < member.file_size <= limit, "unexpected ZIP member size")
                total += member.file_size
                check(total <= 40*MIB, "unexpected expanded ZIP size")
                # zipfile checks CRC on the full read. No paths are extracted.
                data = z.read(member)
                check(len(data) == member.file_size, "short ZIP member")
                files[name] = data
            check(set(files) == MEMBERS, "ZIP candidate inventory mismatch")
        finished = os.fstat(fh.fileno())
        check((finished.st_dev,finished.st_ino,finished.st_size,finished.st_mtime_ns,finished.st_ctime_ns)
              == (initial.st_dev,initial.st_ino,initial.st_size,initial.st_mtime_ns,initial.st_ctime_ns),
              "ZIP changed during read")
    return files


def check_contents(files, trusted):
    check(set(files) == MEMBERS, "unexpected candidate inventory")
    pins = record(files["candidate-pins.json"])
    check(set(pins) == PINS and all(type(v) is str for v in pins.values())
          and all(SHA.fullmatch(pins[x]) for x in DIGESTS), "invalid candidate pin schema")
    check(all(pins.get(k) == v for k,v in trusted.items()), "candidate source or tool identity mismatch")
    dist = {name:digest(files["dist/"+name]) for name in sorted(DIST)}
    expected_manifest = "".join(f"{sha}  dist/{name}\n" for name,sha in dist.items()).encode()
    check(files["dist-sha256.txt"] == expected_manifest, "dist hash list mismatch")
    check(pins["binarySha256"] == dist["addon.node"]
          and pins["packageSha256"] == manifest({"dist/"+n:sha for n,sha in dist.items()}),
          "candidate binary or package identity mismatch")
    check(record(files["dist/.gonapi-output"]) == {name:dist[name] for name in NPM},
          "generated output receipt mismatch")

    # Reject accidental runner/home or build locations; never output raw bytes
    # or matches. This is a narrow path check, not a proof of secret absence.
    for name in DIST:
        data = files["dist/"+name]
        for path in ("/home/runner/work/", "/home/runner/.cache/", "/home/runner/.npm/",
                     "/home/runner/go/", "/tmp/gonapi-qualification-rebuild/",
                     "/home/runner/work/_temp/"):
            check(path.encode() not in data and path.encode("utf-16le") not in data,
                  "runner build location embedded in candidate")
    # ELF class, little endian, version, type and machine; no dlopen or ldd.
    native = files["dist/addon.node"]
    check(len(native) >= 64 and native[:7] == b"\x7fELF\x02\x01\x01"
          and struct.unpack_from("<HH", native, 16) == (3,62),
          "candidate not a Linux x64 shared object")
    pack = record(files["dist/package.json"])
    expected_exports = {".":{"types":"./index.d.ts", "import":"./index.mjs", "require":"./index.js"},
                        "./stream":{"import":{"types":"./stream.d.mts","default":"./stream.mjs"},
                                    "require":{"types":"./stream.d.cts","default":"./stream.cjs"}}}
    expected_pack = {"name":"basic","version":"0.0.0","engines":{"node":">=22"},
                     "main":"index.js","types":"index.d.ts","exports":expected_exports,
                     "os":["linux"],"cpu":["x64"],"libc":["glibc"]}
    check(set(pack) == set(expected_pack) | {"files"} and
          all(pack.get(k) == v for k,v in expected_pack.items()), "unexpected standalone manifest")
    declared = pack["files"]
    check(type(declared) is list and len(declared) == len(NPM)-1
          and all(type(n) is str for n in declared) and set(declared) == NPM-{"package.json"},
          "unexpected npm allowlist")
    check(files["dist/index.js"] == b"'use strict'\nmodule.exports = require('./addon.node')\n",
          "unexpected standalone loader")

    evidence = record(files["build-evidence.json"])
    expected_keys = {"revision","go","node","zig","npm","libc","target","independentBuilds",
                     "identicalDistContents","qualification","primary","independent"}
    check(set(evidence) == expected_keys, "unexpected build evidence schema")
    expected = {"revision":pins["revision"],"go":"go1.27.5","node":"v24.24.0","zig":"0.14.1",
                "target":"linux-x64-gnu","independentBuilds":2,"identicalDistContents":True,
                "qualification":"not-run"}
    check(all(type(evidence[k]) is type(v) and evidence[k] == v for k,v in expected.items()),
          "build receipt was not two matching non-qualification builds")
    check(type(evidence["npm"]) is str and re.fullmatch(r"\d+\.\d+\.\d+", evidence["npm"])
          and type(evidence["libc"]) is str and re.fullmatch(r"glibc \d+\.\d+", evidence["libc"]),
          "invalid build runtime versions")
    expected_arm = {"pins":pins,"distFiles":dist}
    check(evidence["primary"] == evidence["independent"] == expected_arm,
          "independent build receipt mismatch")
    return {"candidatePins":pins,"verifiedDistFiles":len(dist),
            "verifiedZipFiles":len(files),"declaredIndependentBuilds":2,
            "evidence":"internally-consistent","qualification":"not-run"}


def inspect(path, expected_sha, repo, revision):
    files = load_archive(path, expected_sha)
    result = check_contents(files,source_identity(repo,revision))
    return result | {"archiveSha256":expected_sha}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("archive", type=Path)
    parser.add_argument("--sha256", required=True, help="independently confirmed ZIP digest")
    parser.add_argument("--source-repo", type=Path, required=True, help="trusted local Git repository")
    parser.add_argument("--revision", required=True, help="independently confirmed full commit ID")
    args = parser.parse_args()
    # Artifact API may return sha256:<hex>.
    expected_sha = args.sha256.removeprefix("sha256:")
    print(json.dumps(inspect(args.archive, expected_sha, args.source_repo, args.revision),sort_keys=True))


if __name__ == "__main__":
    try:
        main()
    except Rejected as exc:
        sys.exit(str(exc))
    except (OSError, ValueError, TypeError, KeyError, RuntimeError, zipfile.BadZipFile, zlib.error, subprocess.TimeoutExpired):
        sys.exit("could not check transferred candidate")
