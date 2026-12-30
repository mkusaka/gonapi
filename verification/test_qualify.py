"""Supervisor checks use isolated inputs and exercise only local invariants."""

import hashlib
import json
import os
from pathlib import Path
from tempfile import TemporaryDirectory
import unittest
from types import SimpleNamespace
from unittest.mock import patch

import qualify as q


class Qualification(unittest.TestCase):
    def setUp(self):
        previous = Path.cwd()
        tmp = TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.addCleanup(os.chdir, previous)
        os.chdir(tmp.name)
        Path("source").write_text("fixture")
        Path("dist").mkdir()
        Path("dist/index.js").write_text("'use strict'\nmodule.exports = require('./addon.node')\n")
        Path("dist/package.json").write_text('{"main":"index.js"}')
        Path("dist/addon.node").write_bytes(b"not an executable")
        inputs = patch.object(q, "INPUTS", ("source",))
        inputs.start()
        self.addCleanup(inputs.stop)
        self.args = SimpleNamespace(binary_sha256=q.digest(Path("dist/addon.node")),
                                    source_sha256=q.manifest(q.INPUTS),
                                    revision="a" * 40, output="attempt")

    def test_identity(self):
        self.assertEqual(q.identity(self.args)["mode"], "export")
        for name in ("source", "dist/addon.node", "dist/index.js", "dist/package.json"):
            path = Path(name)
            data = path.read_bytes()
            path.write_bytes(b"{}")
            with self.assertRaises(q.Rejected):
                q.identity(self.args)
            path.write_bytes(data)

    def test_no_overwrite(self):
        log = Path("log")
        q.save(log, {"ok": True})
        self.assertEqual(log.stat().st_mode & 0o222, 0)
        with self.assertRaises(FileExistsError):
            q.save(log, {})
        self.assertEqual(json.loads(log.read_text()), {"ok": True})

    def test_clock_and_digest(self):
        result = dict(supervisedMs=86400050, startedMs=0, finishedMs=86400070, logSha256="x")
        report = dict(elapsedMs=86400000, profile="24h", sha256="x")
        q.verify(report, result)
        for wrong in (dict(elapsedMs=86399999), dict(elapsedMs=86400051),
                      dict(profile="counts-and-memory"), dict(sha256="y")):
            with self.assertRaises(q.Rejected):
                q.verify(report | wrong, result)
        with self.assertRaises(q.Rejected):
            q.verify(report, result | dict(finishedMs=0))

    def test_nonzero_exit_is_terminal(self):
        Path("verification").mkdir()
        Path("verification/stress.cjs").write_text("console.log('sample'); process.exitCode = 9")
        with self.assertRaisesRegex(q.Rejected, "stress process failed"):
            q.run(self.args)
        result = json.loads(Path("attempt/result.json").read_text())
        self.assertFalse(result["passed"])
        self.assertEqual(result["exitCode"], 9)
        self.assertEqual(result["logSha256"], hashlib.sha256(b"sample\n").hexdigest())
        with self.assertRaises(FileExistsError):
            q.run(self.args)

    def test_stderr_fails_closed(self):
        Path("verification").mkdir()
        Path("verification/stress.cjs").write_text("console.error('private failure detail')")
        with self.assertRaisesRegex(q.Rejected, "wrote to stderr"):
            q.run(self.args)
        self.assertNotIn("private failure", Path("attempt/result.json").read_text())


if __name__ == "__main__":
    unittest.main()
