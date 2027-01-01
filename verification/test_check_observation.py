"""Synthetic evidence exercises the independent observer verifier, not a soak."""

import json
import subprocess
import sys
from pathlib import Path
from tempfile import TemporaryDirectory
import unittest

import check_observation as v

HERE = Path(__file__).resolve().parent
PINS = HERE / "candidates" / "5ae6b05b-linux-x64-cf8685f1.json"
S = v.SECOND


class ObserverEvidence(unittest.TestCase):
    def setUp(self):
        tmp = TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.bundle = Path(tmp.name) / "evidence"
        self.bundle.mkdir()
        self.run = self.bundle / "run"
        self.run.mkdir()
        self.pins = v.c.record(PINS)
        self.pins.update(supervisorSha256=v.q.digest(HERE/"qualify.py"),
                         checkerSha256=v.q.digest(HERE/"candidate.cjs"))
        self.observer_sha = v.q.digest(HERE/"observe_qualification.py")
        self.host = {"bootSha256":"a"*64,"hostSha256":"b"*64}
        self.candidate = {k:x for k,x in self.pins.items() if k not in ("checkerSha256","node")}
        self.candidate["mode"] = "git"
        self.first = dict(purpose="full continuous qualification observer",candidate=self.candidate,
                          nodeVersion=self.pins["node"], GOMAXPROCS="2", host=self.host,
                          observerSha256=self.observer_sha, wallNs=1000*S, monotonicNs=10*S)
        started = 1_000_100
        s = dict(self.candidate, node=self.pins["node"], startedMs=started)
        self.save(self.run/"start.json",s)
        self.save(self.run/"process.json",{"pid":24})
        warmup = {"rss":4096,"heapTotal":128,"heapUsed":64,"external":32,"arrayBuffers":0}
        log = self.run/"lifecycle.jsonl"
        rows = [dict(warmup=warmup)] + [dict(warmup,round=i,elapsedMs=i*100000,sync=i*1000000,
                                            **{"async":i*100000},workers=i*100,growthMiB=0)
                                       for i in range(1,865)]
        self.write_rows(log, rows)
        self.run_result = dict(s,passed=True,exitCode=0,supervisedMs=86400040,
                               finishedMs=started+86400040,pid=24,logSha256=v.q.digest(log))
        self.save(self.run/"result.json",self.run_result)
        self.save(self.bundle/"supervisor.stdout",self.run_result)
        (self.bundle/"supervisor.stderr").write_bytes(b"")
        self.save(self.bundle/"observer-start.json",self.first)
        self.supervisor = {"pid":20,"parentPid":2,"startTicks":1000,"state":"R"}
        self.node = {"pid":24,"parentPid":20,"startTicks":1010,"state":"S"}

        def at(delta, node, supervisor, exit):
            return {"wallNs":self.first["wallNs"]+delta,"monotonicNs":self.first["monotonicNs"]+delta,
                    "host":self.host.copy(),"supervisor":supervisor,"node":node,
                    "recordedNodePid":None if delta == 0 else 24,"supervisorExit":exit}

        self.samples = [at(0,None,self.supervisor.copy(),None)]
        self.samples += [at(200000000+i*60*S,self.node.copy(),self.supervisor|{"state":"S"},None)
                         for i in range(1440)]
        self.samples.append(at(86400300 * 10**6,None,None,0))
        # Derive expected values directly from assembled fixture, without using
        # the function under test. This detects discrepancies in its summary.
        times = lambda x: {k:x[k] for k in ("wallNs","monotonicNs")}
        log_sum = {"profile":"24h","sha256":self.run_result["logSha256"],"rounds":864,
                   "elapsedMs":86400000,"sync":864000000,"async":86400000,"workers":86400,
                   "budgetMiB":256,"initialRss":4096,"peakRss":4096,"finalRss":4096,
                   "peakGrowthMiB":0,"finalGrowthMiB":0}
        self.final = dict(candidate=self.candidate,nodeVersion=self.pins["node"],host=self.host,
                          initial=self.first,samples=len(self.samples),issues=[],
                          wallNs=self.samples[-1]["wallNs"]+10000000,
                          monotonicNs=self.samples[-1]["monotonicNs"]+10000000,
                          supervisorIdentity=self.supervisor,nodeIdentity=self.node,
                          maxObservationGapNs=max(b["monotonicNs"]-a["monotonicNs"]
                                                  for a,b in zip(self.samples,self.samples[1:])),
                          firstLiveNode=times(self.samples[1]),lastLiveNode=times(self.samples[-2]),
                          exitCode=0,offlineRecheck={
                              "evidence":"internally-consistent","revision":self.pins["revision"],
                              "binarySha256":self.pins["binarySha256"],"summary":log_sum},
                          inputsMatch=True,localObservationComplete=True)
        for name in v.RECORDS:
            self.final[name+"Sha256"] = v.q.digest(self.run/name)
        self.write_observations()

    def save(self,path,data):
        path.write_text(json.dumps(data)+"\n")

    def write_rows(self,path,rows):
        path.write_text("".join(json.dumps(row)+"\n" for row in rows))

    def write_observations(self):
        log = self.bundle/"host-observations.jsonl"
        self.write_rows(log,self.samples)
        self.final["observationSha256"] = v.q.digest(log)
        self.save(self.bundle/"observer-result.json",self.final)

    def check(self):
        return v.check_observer(self.bundle,self.pins,self.observer_sha)

    def reject(self, reason):
        with self.assertRaisesRegex(v.q.Rejected,reason):
            self.check()

    def test_complete_and_missing(self):
        result = self.check()
        self.assertEqual(result["evidence"],"internally-consistent-local-observer")
        self.assertEqual(result["observations"]["samples"],1442)
        (self.bundle/"observer-result.json").unlink()
        self.reject("observer-result.json")

    def test_cli_reads_pins_and_rejects_a_different_observer(self):
        pins = self.bundle.parent / "independent-pins.json"
        self.save(pins, self.pins)
        args = [sys.executable, "-B", str(HERE/"check_observation.py"), str(self.bundle),
                "--pins", str(pins), "--observer-sha256"]
        actual = subprocess.run(args+[self.observer_sha],capture_output=True,text=True,timeout=10)
        self.assertEqual(actual.returncode,0,actual.stderr)
        self.assertEqual(json.loads(actual.stdout)["evidence"],"internally-consistent-local-observer")
        mismatch = subprocess.run(args+["0"*64],capture_output=True,text=True,timeout=10)
        self.assertNotEqual(mismatch.returncode,0)
        self.assertIn("observer code",mismatch.stderr)
        self.assertFalse(mismatch.stdout)

    def test_both_exact_offline_schemas_and_no_partial_subsets(self):
        # The default fixture is historical four-field evidence.
        self.assertEqual(self.check()["evidence"],"internally-consistent-local-observer")
        legacy = self.final["offlineRecheck"]
        extra = {k:self.pins[k] for k in ("sourceSha256","packageSha256","node")}
        self.final["offlineRecheck"] = legacy | extra
        self.write_observations()
        self.assertEqual(self.check()["evidence"],"internally-consistent-local-observer")
        self.final["offlineRecheck"]["sourceSha256"] = "f"*64
        self.write_observations()
        self.reject("offline summary mismatch")
        self.final["offlineRecheck"] = legacy | {"extra":0}
        self.write_observations()
        self.reject("unknown offline summary schema")
        self.final["offlineRecheck"] = {k:x for k,x in legacy.items() if k!="summary"}
        self.write_observations()
        self.reject("unknown offline summary schema")

    def test_candidate_specific_previous_attempt_is_rejected(self):
        previous = v.c.record(HERE/"candidates"/"5ae6b05b-linux-x64.json")
        self.assertEqual(previous["sourceSha256"],self.pins["sourceSha256"])
        self.assertNotEqual(previous["binarySha256"],self.pins["binarySha256"])
        self.pins = previous
        self.reject("does not match candidate")

    def test_missing_only_middle_sample_then_reappearance(self):
        self.samples[500]["node"] = None
        self.write_observations()
        self.reject("Node reappeared")

    def test_one_live_node_then_gone(self):
        for row in self.samples[2:]:
            row["node"] = None
        self.write_observations()
        self.reject("last live Node")

    def test_hash_not_just_claim(self):
        self.samples[5]["node"]["startTicks"] += 1
        self.write_observations()
        self.reject("Node PID/start identity changed")

    def test_mismatched_host_and_parent(self):
        self.samples[300]["host"]["bootSha256"] = "c"*64
        self.write_observations()
        self.reject("host/boot")
        self.samples[300]["host"]["bootSha256"] = "a"*64
        self.samples[301]["node"]["parentPid"] = 25
        self.write_observations()
        self.reject("parent/start")

    def test_clock_and_missing_samples(self):
        original = self.samples[3].copy()
        self.samples[3]["monotonicNs"] = self.samples[2]["monotonicNs"]
        self.samples[3]["wallNs"] = self.samples[2]["wallNs"]
        self.write_observations()
        self.reject("observation gap or nonmonotonic")
        self.samples[3] = original
        del self.samples[3:6]
        self.write_observations()
        self.reject("observation gap")

    def test_receipt_rechecks_hashes_and_success_flags(self):
        self.final["localObservationComplete"] = False
        self.write_observations()
        self.reject("observer did not record success")
        self.final["localObservationComplete"] = True
        self.final["process.jsonSha256"] = "e"*64
        self.write_observations()
        self.reject("supervised file digest mismatch")

    def test_pin_and_terminal_stdout(self):
        self.observer_sha = "0"*64
        self.reject("observer code")
        self.observer_sha = self.first["observerSha256"]
        self.save(self.bundle/"supervisor.stdout",self.run_result|{"pid":25})
        self.reject("terminal record mismatch")

    def test_missing_terminal_observation(self):
        self.samples[-1]["supervisorExit"] = None
        self.samples[-1]["supervisor"] = self.supervisor
        self.write_observations()
        self.reject("missing final exit observation")


if __name__ == "__main__":
    unittest.main()
