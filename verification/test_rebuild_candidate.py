"""Fast synthetic manifest/packaging tests. Do not build or load a native."""

import json
import os
from pathlib import Path
from tempfile import TemporaryDirectory
from unittest import TestCase,main,mock

import rebuild_candidate as r


class RebuildEvidence(TestCase):
    def setUp(self):
        folder=TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.root=Path(folder.name)
        self.primary=self.root/"primary"
        self.independent=self.root/"independent"
        inputs=mock.patch.object(r.q,"INPUTS",("source.txt","verification/qualify.py","verification/candidate.cjs"))
        inputs.start()
        self.addCleanup(inputs.stop)
        for arm in (self.primary,self.independent):
            source=arm/"source"
            (source/"verification").mkdir(parents=True)
            (source/"verification/qualify.py").write_text("# fixture; not executable\n")
            (source/"verification/candidate.cjs").write_text("// fixture\n")
            (source/"source.txt").write_text("source fixture\n")
            dist=source/"dist"
            dist.mkdir()
            for name in r.FILES:
                (dist/name).write_bytes(b"synthetic; not a real binary")
            (dist/"index.js").write_text("'use strict'\nmodule.exports = require('./addon.node')\n")
            (dist/"package.json").write_text(json.dumps({"main":"index.js","name":"basic",
                "files":sorted(r.NPM_FILES-{"package.json"})}))
            self.stamp(dist)
        previous=Path.cwd()
        os.chdir(self.primary/"source")
        try:
            self.inputs={"revision":"a"*64,"sourceSha256":r.q.manifest(r.q.INPUTS),
                "supervisorSha256":r.q.digest(Path("verification/qualify.py")),
                "checkerSha256":r.q.digest(Path("verification/candidate.cjs")),"node":"v24.24.0"}
        finally:
            os.chdir(previous)
        self.receipts()
        self.out=self.root/"candidate"

    def stamp(self,dist):
        (dist/".gonapi-output").write_text(json.dumps({name:r.q.digest(dist/name) for name in sorted(r.NPM_FILES)}))

    def receipts(self):
        for arm in (self.primary,self.independent):
            (arm/"receipt.json").write_text(json.dumps(r.collect(arm/"source",self.inputs)))

    def stage(self):
        r.stage(self.primary,self.independent,self.out,"11.21.3","glibc 2.39")

    def fails(self,reason):
        with self.assertRaisesRegex(r.q.Rejected,reason):
            self.stage()
        self.assertFalse(self.out.exists())

    def test_two_independent_receipts_and_exact_allowlists(self):
        self.stage()
        self.assertEqual({p.name for p in self.out.iterdir()},
                         {"dist","candidate-pins.json","build-evidence.json","dist-sha256.txt"})
        self.assertEqual({p.name for p in (self.out/"dist").iterdir()},r.FILES)
        pins=r.read(self.out/"candidate-pins.json")
        self.assertEqual(pins["sourceSha256"],self.inputs["sourceSha256"])
        evidence=r.read(self.out/"build-evidence.json")
        self.assertEqual(evidence["qualification"],"not-run")
        self.assertEqual(evidence["primary"],evidence["independent"])
        self.assertEqual(evidence["primary"]["pins"],pins)
        self.assertEqual(len((self.out/"dist-sha256.txt").read_text().splitlines()),len(r.FILES))
        with self.assertRaises(FileExistsError):
            self.stage()

    def test_two_nonidentical_builds_fail_even_with_same_source(self):
        (self.independent/"source/dist/addon.node").write_bytes(b"different fixture")
        self.stamp(self.independent/"source/dist")
        self.receipts()
        self.fails("digests differ")

    def test_recheck_prevents_artifact_mutation_after_tests(self):
        (self.primary/"source/dist/index.mjs").write_bytes(b"different fixture")
        self.stamp(self.primary/"source/dist")
        self.fails("changed since its tests")

    def test_mismatched_source(self):
        (self.independent/"source/source.txt").write_text("different source")
        self.fails("source digest mismatch")

    def test_extra_member_and_link_rejected(self):
        unexpected=self.independent/"source/dist/extra"
        unexpected.write_text("untracked output")
        self.fails("unexpected standalone package files")
        unexpected.unlink()
        f=self.primary/"source/dist/addon.node"
        f.unlink()
        f.symlink_to(self.independent/"source/dist/addon.node")
        self.fails("invalid or linked")

    def test_hidden_output_receipt_is_checked_separately_from_npm_files(self):
        (self.primary/"source/dist/.gonapi-output").write_text("{}")
        self.fails("generated output receipt mismatch")

    def test_incorrect_package_loader_or_embedded_path(self):
        p=self.primary/"source/dist/index.js"
        p.write_text("wrong loader")
        self.stamp(p.parent)
        self.fails("unexpected standalone loader")
        p.write_text("'use strict'\nmodule.exports = require('./addon.node')\n")
        (self.primary/"source/dist/index.mjs").write_text(str(self.primary))
        self.stamp(p.parent)
        self.fails("build location embedded")


if __name__=="__main__":
    main()
