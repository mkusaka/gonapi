"""Synthetic archive corruption tests; never load or execute a native addon."""

import json
from pathlib import Path
import stat
import struct
from tempfile import TemporaryDirectory
from unittest import TestCase,main
import warnings
import zipfile
import zlib

import check_rebuild_archive as a


class ArchiveCheck(TestCase):
    def setUp(self):
        temporary = TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        self.path = self.root/"candidate.zip"
        self.trusted = {"revision":"2"*64,"sourceSha256":"3"*64,"node":"v24.24.0",
                        "checkerSha256":"4"*64,"supervisorSha256":"5"*64}
        self.files = {"dist/"+name:b"synthetic fixture; not executable" for name in a.DIST}
        native = bytearray(64)
        native[:7]=b"\x7fELF\x02\x01\x01"
        struct.pack_into("<HH",native,16,3,62)
        self.files["dist/addon.node"] = bytes(native)
        self.files["dist/index.js"]=b"'use strict'\nmodule.exports = require('./addon.node')\n"
        self.files["dist/package.json"]=json.dumps({
            "name":"basic","version":"0.0.0","engines":{"node":">=22"},"main":"index.js",
            "types":"index.d.ts","os":["linux"],"cpu":["x64"],"libc":["glibc"],
            "exports":{".":{"types":"./index.d.ts","import":"./index.mjs","require":"./index.js"},
                       "./stream":{"import":{"types":"./stream.d.mts","default":"./stream.mjs"},
                                   "require":{"types":"./stream.d.cts","default":"./stream.cjs"}}},
            "files":sorted(a.NPM-{"package.json"})}).encode()
        self.restamp()

    def restamp(self):
        self.files["dist/.gonapi-output"]=json.dumps(
            {name:a.digest(self.files["dist/"+name]) for name in a.NPM}).encode()
        dist = {name:a.digest(self.files["dist/"+name]) for name in sorted(a.DIST)}
        self.files["dist-sha256.txt"]="".join(f"{sha}  dist/{name}\n" for name,sha in dist.items()).encode()
        pins = self.trusted | {"binarySha256":dist["addon.node"],
                              "packageSha256":a.manifest({"dist/"+n:sha for n,sha in dist.items()})}
        self.files["candidate-pins.json"] = json.dumps(pins).encode()
        arm = {"pins":pins,"distFiles":dist}
        e={"revision":pins["revision"],"go":"go1.27.5","node":"v24.24.0","zig":"0.14.1",
           "npm":"11.21.3","libc":"glibc 2.39","target":"linux-x64-gnu","independentBuilds":2,
           "identicalDistContents":True,"qualification":"not-run","primary":arm,"independent":arm}
        self.files["build-evidence.json"]=json.dumps(e).encode()

    def write(self, extra=None):
        with zipfile.ZipFile(self.path,"w",compression=zipfile.ZIP_DEFLATED) as z:
            z.writestr("dist/",b"")
            for name,data in self.files.items():
                z.writestr(name,data)
            if extra:
                with warnings.catch_warnings():
                    warnings.simplefilter("ignore", UserWarning)
                    z.writestr(*extra)
        return a.digest(self.path.read_bytes())

    def checked(self):
        sha=self.write()
        raw=a.load_archive(self.path,sha)
        return a.check_contents(raw,self.trusted)

    def reject(self, message):
        with self.assertRaisesRegex(a.Rejected,message):
            self.checked()

    def test_good_archive(self):
        report=self.checked()
        self.assertEqual(report["verifiedDistFiles"],11)
        self.assertEqual(report["verifiedZipFiles"],14)
        self.assertEqual(report["qualification"],"not-run")
        self.assertEqual(report["candidatePins"]["sourceSha256"],self.trusted["sourceSha256"])

    def test_wrong_uploaded_zip_digest(self):
        self.write()
        with self.assertRaisesRegex(a.Rejected,"archive SHA"):
            a.load_archive(self.path,"1"*64)

    def test_extra_or_missing_file(self):
        self.files["dist/../secret"]=b"no"
        self.reject("unexpected ZIP member")
        del self.files["dist/../secret"]
        del self.files["dist/.gonapi-output"]
        self.reject("inventory")

    def test_duplicate_or_link(self):
        sha=self.write(("dist/index.js",b"second"))
        with self.assertRaisesRegex(a.Rejected,"duplicate"):
            a.load_archive(self.path,sha)
        del self.files["dist/index.js"]
        entry=zipfile.ZipInfo("dist/index.js")
        entry.create_system=3
        entry.external_attr=(stat.S_IFLNK|0o777)<<16
        sha=self.write((entry,b"/wherever"))
        with self.assertRaisesRegex(a.Rejected,"nonregular"):
            a.load_archive(self.path,sha)

    def test_zip_corruption(self):
        self.write()
        # Change compressed payload directly, then use its updated ZIP hash.
        # ZipFile must still reject the bad compressed stream or CRC.
        with zipfile.ZipFile(self.path) as z:
            i=z.getinfo("dist/addon.node")
        data=bytearray(self.path.read_bytes())
        header=i.header_offset
        name_length,extra_length=struct.unpack_from("<HH",data,header+26)
        pos=header+30+name_length+extra_length
        data[pos+i.compress_size//2]^=0x80
        self.path.write_bytes(data)
        with self.assertRaises((a.Rejected,zipfile.BadZipFile,zlib.error)):
            a.load_archive(self.path,a.digest(data))

    def test_dist_mutation(self):
        self.files["dist/stream.cjs"]=b"changed"
        self.reject("dist hash list")

    def test_receipt_and_manifest(self):
        self.files["dist/.gonapi-output"]=b"{}"
        self.reject("dist hash list")
        self.restamp()
        evidence=a.record(self.files["build-evidence.json"])
        evidence["independent"]["pins"]["binarySha256"]="1"*64
        self.files["build-evidence.json"]=json.dumps(evidence).encode()
        self.reject("independent build receipt mismatch")

    def test_no_claim_of_qualification_by_rebuild(self):
        e=a.record(self.files["build-evidence.json"])
        e["qualification"]="passed"
        self.files["build-evidence.json"]=json.dumps(e).encode()
        self.reject("build receipt was not two matching")

    def test_metadata_duplicate_field(self):
        old=self.files["candidate-pins.json"]
        self.files["candidate-pins.json"]=b'{"revision":"old",'+old[1:]
        self.reject("duplicate metadata field")

    def test_source_digest_disagreement(self):
        old=self.trusted
        self.trusted=old|{"sourceSha256":"6"*64}
        self.reject("candidate source or tool identity")
        self.trusted=old

    def test_consistent_but_wrong_target_or_loader(self):
        self.files["dist/addon.node"]=b"ELF wrong"
        self.restamp()
        self.reject("not a Linux x64 shared object")
        native=bytearray(64)
        native[:7]=b"\x7fELF\x02\x01\x01"
        struct.pack_into("<HH",native,16,3,62)
        self.files["dist/addon.node"]=bytes(native)
        self.files["dist/index.js"]=b"other loader"
        self.restamp()
        self.reject("unexpected standalone loader")

    def test_consistent_but_unexpected_package_field_or_build_path(self):
        pack=a.record(self.files["dist/package.json"])
        pack["scripts"]={"install":"synthetic"}
        old=self.files["dist/package.json"]
        self.files["dist/package.json"]=json.dumps(pack).encode()
        self.restamp()
        self.reject("unexpected standalone manifest")
        self.files["dist/package.json"]=old
        self.files["dist/stream.mjs"]=b"/home/runner/work/project"
        self.restamp()
        self.reject("runner build location embedded")


class GitSourceCheck(TestCase):
    def test_source_identity_reads_the_requested_commit(self):
        # Exercise the actual Git reader as well as the synthetic archive tests.
        # Read the committed source, not a caller's modified worktree.
        repo = Path(__file__).resolve().parents[1]
        if not (repo / ".git").exists():
            self.skipTest("source archive without a Git repository")
        revision = a.git(repo, "rev-parse", "HEAD").decode().strip()
        identity = a.source_identity(repo, revision)
        self.assertEqual(identity["revision"], revision)
        for path, key in (("verification/qualify.py", "supervisorSha256"),
                          ("verification/candidate.cjs", "checkerSha256")):
            self.assertEqual(identity[key], a.digest(a.git(repo, "show", revision + ":" + path)))
        self.assertIsNotNone(a.SHA.fullmatch(identity["sourceSha256"]))
        with self.assertRaises(a.Rejected):
            a.source_identity(repo, "HEAD")


if __name__ == "__main__":
    main()
