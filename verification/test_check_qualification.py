"""Synthetic records exercise the offline CLI, never a real qualification."""

import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import patch

import check_qualification as c

HERE = Path(__file__).resolve().parent
PINS = HERE / "candidates" / "5ae6b05b-linux-x64.json"


class BundleCLI(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        # The tests can exercise a newer checker as well as the current one.
        cls.pins = c.record(PINS) | {"checkerSha256": c.q.digest(HERE / "candidate.cjs"),
                                     "supervisorSha256": c.q.digest(HERE / "qualify.py")}
        m = {"rss": 4096, "heapTotal": 128, "heapUsed": 64, "external": 32, "arrayBuffers": 0}
        cls.rounds = [json.dumps({"warmup": m})] + [
            json.dumps(dict(m, round=n, elapsedMs=n * 100000, sync=n * 1000000,
                            **{"async": n * 100000}, workers=n * 100, growthMiB=0))
            for n in range(1, 865)]

    def setUp(self):
        tmp = TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name).resolve()
        self.folder = self.root / "records"
        self.folder.mkdir()
        self.pin_file = self.root / "pins.json"
        self.pin_file.write_text(json.dumps(self.pins))
        self.start = {k: v for k, v in self.pins.items() if k != "checkerSha256"}
        self.start.update(mode="export", startedMs=10000)
        self.save("start.json", self.start)
        self.save("process.json", {"pid": 1234})
        self.log = self.folder / "lifecycle.jsonl"
        self.log.write_text("\n".join(self.rounds) + "\n")
        self.result = dict(self.start, passed=True, exitCode=0, supervisedMs=86400040,
                           finishedMs=86410040, pid=1234, logSha256=c.q.digest(self.log))
        self.save("result.json", self.result)

    def save(self, filename, doc):
        (self.folder / filename).write_text(json.dumps(doc))

    def cli(self, *, ok=False, why=""):
        run = subprocess.run([sys.executable, "-B", str(HERE / "check_qualification.py"),
                              str(self.folder), "--pins", str(self.pin_file)],
                             stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, timeout=10)
        if ok:
            self.assertEqual(run.returncode, 0, run.stderr)
            return json.loads(run.stdout)
        self.assertNotEqual(run.returncode, 0)
        self.assertEqual(run.stdout, "")
        self.assertIn(why, run.stderr)
        return None

    def test_completed_and_pending(self):
        data = self.cli(ok=True)
        self.assertEqual(data["evidence"], "internally-consistent")
        self.assertEqual(data["summary"]["profile"], "24h")
        self.assertEqual(data["summary"]["elapsedMs"], 86400000)
        for key in ("revision", "sourceSha256", "binarySha256", "packageSha256", "node"):
            self.assertEqual(data[key], self.pins[key])
        (self.folder / "result.json").unlink()
        self.cli(why="missing or linked result.json")

    def test_valid_log_is_not_a_passing_process(self):
        for patch in ({"passed": False}, {"passed": 1}, {"exitCode": 1}, {"exitCode": False},
                      {"failure": "budget"}, {"pid": 3333}, {"startedMs": 9999},
                      {"supervisedMs": 86399999}, {"finishedMs": 86400001 + 400000}):
            with self.subTest(patch=patch):
                self.save("result.json", self.result | patch)
                self.cli()

    def test_candidate_mismatch_even_if_both_records_agree(self):
        for field, wrong in (("sourceSha256", "8" * 64), ("revision", "1" * 40),
                             ("binarySha256", "0" * 64), ("packageSha256", "0" * 64),
                             ("supervisorSha256", "0" * 64), ("node", "v1.0.0")):
            with self.subTest(field=field):
                self.save("start.json", self.start | {field: wrong})
                self.save("result.json", self.result | {field: wrong})
                self.cli(why=f"{field} does not match candidate")

    def test_same_revision_independent_binary_pins(self):
        # The original and newly reproduced Linux x64 basic addons use the
        # same source revision, but have different native and package hashes.
        # These are synthetic logs tied to real candidate pins, not evidence
        # that either candidate has completed the duration gate.
        alternate = c.record(HERE / "candidates" / "5ae6b05b-linux-x64-cf8685f1.json")
        alternate.update(checkerSha256=self.pins["checkerSha256"],
                         supervisorSha256=self.pins["supervisorSha256"])
        for key in ("revision", "sourceSha256", "node"):
            self.assertEqual(alternate[key], self.pins[key])
        for key in ("binarySha256", "packageSha256"):
            self.assertNotEqual(alternate[key], self.pins[key])
        for evidence, other in ((self.pins, alternate), (alternate, self.pins)):
            with self.subTest(binary=evidence["binarySha256"]):
                start = self.start | {k: v for k, v in evidence.items() if k != "checkerSha256"}
                self.save("start.json", start)
                self.save("result.json", self.result | start)
                self.pin_file.write_text(json.dumps(evidence))
                summary = self.cli(ok=True)
                self.assertEqual(summary["binarySha256"], evidence["binarySha256"])
                self.assertEqual(summary["packageSha256"], evidence["packageSha256"])
                # Neither the other candidate's binary nor its package digest
                # can be accepted even with a matching revision and all clocks.
                for key in ("binarySha256", "packageSha256"):
                    self.pin_file.write_text(json.dumps(evidence | {key: other[key]}))
                    self.cli(why=f"{key} does not match candidate")
                self.pin_file.write_text(json.dumps(other))
                self.cli(why="does not match candidate")

    def test_tampered_log_and_short_profile(self):
        self.log.write_text("\n".join(self.rounds[:11]) + "\n")
        self.cli(why="transcript digest mismatch")
        self.save("result.json", self.result | {"logSha256": c.q.digest(self.log)})
        self.cli(why="verification command failed")

    def test_contradictory_metadata_and_extra_fields(self):
        for dest, doc in (("start.json", self.start), ("process.json", {"pid": 1234}),
                          ("result.json", self.result)):
            with self.subTest(record=dest):
                self.save(dest, doc | {"failed": True})
                self.cli(why="unexpected")
                self.save(dest, doc)

    def test_rejects_late_transcript_even_when_all_clocks_match(self):
        # All sample gaps remain valid and all declared clocks/digests agree.
        # Only the last three-second-over-deadline sample is invalid.
        rows = [json.loads(s) for s in self.rounds]
        for row in rows[1:]:
            row["elapsedMs"] += 351 * row["round"]
        elapsed = rows[-1]["elapsedMs"]
        self.assertGreater(elapsed, (c.q.DAY + 300) * 1000)
        self.assertLess(elapsed, (c.q.DAY + 330) * 1000)
        self.log.write_text("".join(json.dumps(row) + "\n" for row in rows))
        self.save("result.json", self.result | {"supervisedMs": elapsed + 2,
                                                 "finishedMs": self.start["startedMs"] + elapsed + 2,
                                                 "logSha256": c.q.digest(self.log)})
        self.cli(why="transcript exceeds capture deadline")
        self.save("result.json", self.result | {"supervisedMs": (c.q.DAY + 330) * 1000 + 1})
        self.cli(why="supervisor deadline exceeded")

    def test_linked_bundle_or_ancestor(self):
        real = self.root / "real"
        self.folder.rename(real)
        self.folder.symlink_to(real, target_is_directory=True)
        self.cli(why="linked evidence directory")
        self.folder.unlink()
        real.rename(self.folder)
        parent_link = self.root / "parent"
        parent_link.symlink_to(self.root, target_is_directory=True)
        self.folder = parent_link / self.folder.name
        self.cli(why="linked evidence directory")

    def test_checker_timeout_fails_closed(self):
        with patch.object(c.q, "command", side_effect=subprocess.TimeoutExpired("node", 60)), \
                self.assertRaisesRegex(c.q.Rejected, "transcript checker timed out"):
            c.check_bundle(self.folder, self.pins)

    def test_link_duplicate_untrusted_checker(self):
        same = self.root / "receipt"
        (self.folder / "result.json").rename(same)
        (self.folder / "result.json").symlink_to(same)
        self.cli(why="linked result.json")
        (self.folder / "result.json").unlink()
        same.rename(self.folder / "result.json")
        (self.folder / "process.json").write_text('{"pid": 9, "pid": 1234}')
        self.cli(why="duplicate")
        self.save("process.json", {"pid": 1234})
        self.pin_file.write_text(json.dumps(self.pins | {"checkerSha256": "a" * 64}))
        self.cli(why="local checker or supervisor")


if __name__ == "__main__":
    unittest.main()
