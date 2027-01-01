"""Build pre-release CLI archives twice from independent source/cache copies.

The default version is a rehearsal label. The command creates only local
archives, checksums and a manifest. It never tags, uploads or publishes.
"""

import argparse
import gzip
import hashlib
import io
import json
import os
from pathlib import Path
import re
import subprocess
import tarfile
import tempfile

TARGETS = (("linux", "amd64"), ("linux", "arm64"), ("darwin", "arm64"), ("windows", "amd64"))
VERSION = re.compile(r"v[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?\Z")


def command(*args, **kwargs):
    return subprocess.run(args, check=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE, **kwargs).stdout


def digest(data):
    return hashlib.sha256(data).hexdigest()


def archive(files):
    output = io.BytesIO()
    with gzip.GzipFile(filename="", fileobj=output, mode="wb", mtime=0) as gzip_stream:
        with tarfile.open(fileobj=gzip_stream, mode="w", format=tarfile.USTAR_FORMAT) as tar:
            for name, (content, mode) in sorted(files.items()):
                info = tarfile.TarInfo(name)
                info.size = len(content)
                info.mode = mode
                info.uid = info.gid = info.mtime = 0
                tar.addfile(info, io.BytesIO(content))
    return output.getvalue()


def run(version, output):
    if not VERSION.fullmatch(version):
        raise ValueError("invalid CLI release version")
    if command("git", "status", "--porcelain", "--", "cmd", "internal", "napi", "go.mod", "go.sum", "docs/CLI-NOTICES.txt", "LICENSE"):
        raise ValueError("release inputs must match the reviewed Git revision")
    revision = command("git", "rev-parse", "HEAD").decode().strip()
    go_version = command("go", "env", "GOVERSION").decode().strip()
    if not re.fullmatch(r"go[0-9]+\.[0-9]+\.[0-9]+", go_version):
        raise ValueError("unexpected Go version")
    source = command("git", "archive", "--format=tar", revision)
    output.mkdir(exist_ok=False, parents=True)
    with tempfile.TemporaryDirectory(prefix=".gonapi-cli-rehearsal-", dir=output.parent) as tmp:
        root = Path(tmp)
        copies = [root / name for name in ("a", "b")]
        for copy in copies:
            copy.mkdir()
            command("tar", "-xf", "-", "-C", str(copy), input=source)
        records = []
        for goos, goarch in TARGETS:
            archives = []
            binary_name = "gonapi.exe" if goos == "windows" else "gonapi"
            for i, copy in enumerate(copies):
                destination = root / ("cli-" + str(i))
                env = {**os.environ, "GOOS": goos, "GOARCH": goarch, "CGO_ENABLED": "0",
                       "GOTOOLCHAIN": "local", "GOWORK": "off", "GOCACHE": str(root / ("cache-" + str(i)))}
                command("go", "build", "-trimpath", "-buildvcs=false", "-ldflags=-s -w -X main.releaseVersion=" + version,
                        "-o", str(destination.resolve()), "./cmd/gonapi", cwd=copy, env=env)
                binary = destination.read_bytes()
                for path in (str(Path.cwd()), str(copy.resolve()), str(Path.home()), str(root.resolve())):
                    if len(path) > 3 and path.encode() in binary:
                        raise ValueError("local path in CLI binary")
                archives.append(archive({
                    binary_name: (binary, 0o755),
                    "LICENSE": ((copy / "LICENSE").read_bytes(), 0o644),
                    "THIRD-PARTY-NOTICES.txt": ((copy / "docs/CLI-NOTICES.txt").read_bytes(), 0o644),
                }))
            if archives[0] != archives[1]:
                raise ValueError("CLI archives differ between independent builds")
            filename = f"gonapi-{version}-{goos}-{goarch}.tar.gz"
            (output / filename).write_bytes(archives[0])
            records.append({"os": goos, "arch": goarch, "file": filename, "sha256": digest(archives[0]),
                            "size": len(archives[0])})
            print("Reproducible CLI archive", goos, goarch, records[-1]["sha256"], flush=True)
        manifest = {"revision": revision, "goVersion": go_version, "version": version, "archives": records}
        (output / "cli-archives.json").write_text(json.dumps(manifest, indent=2) + "\n", encoding="utf-8")


def self_test():
    files = {"gonapi": (b"fixture", 0o755), "LICENSE": (b"license", 0o644)}
    first = archive(files)
    assert first == archive(dict(reversed(list(files.items()))))
    assert first != archive({**files, "gonapi": (b"changed", 0o755)})
    with tarfile.open(fileobj=io.BytesIO(first), mode="r:gz") as tar:
        assert tar.getnames() == ["LICENSE", "gonapi"]
        for entry in tar.getmembers():
            assert entry.mtime == entry.uid == entry.gid == 0
            assert entry.mode == files[entry.name][1]
            assert tar.extractfile(entry).read() == files[entry.name][0]


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--version", default="v0.1.0-preview.0")
    parser.add_argument("--out", type=Path)
    parser.add_argument("--self-test", action="store_true")
    args = parser.parse_args()
    try:
        if args.self_test:
            self_test()
        elif args.out:
            run(args.version, args.out.resolve())
        else:
            parser.error("--out is required")
    except (OSError, ValueError, AssertionError, subprocess.CalledProcessError):
        raise SystemExit("CLI rehearsal failed; verify clean inputs, tools and archive reproducibility")
