#!/usr/bin/env python3
"""Short fake subprocess controls; no real addon or qualifier is executed."""
import hashlib
import json
import os
from pathlib import Path
import sys
import tempfile
import unittest
from collect_observed import capture, PREFIX

HERE=Path(__file__).resolve().parent
MEM={"rss":10485760,"heapTotal":4096,"heapUsed":2048,"external":0,"arrayBuffers":0}
S={"syncMs":2,"asyncMs":3,"lifecycleMs":0,"workerMs":5}
BASE={"pending":0,"running":0,"waiting":0,"maxPending":4096,"maxConcurrency":4096,"maxInputBytes":0,
      "admitted":"1000","setupRejected":"0","delivered":"1000","failed":"0"}
META={"schema":1,"reason":"round-watchdog","round":2,"phaseElapsedMs":120000,
      "expected":100000,"submitted":64,"validated":0,"completedBatches":0,"batchOffset":0,
      "batchSize":64,"batchState":"awaiting","batchElapsedMs":120000,"phaseBaseline":BASE}
POST=dict(BASE,pending=1,running=1,admitted="1064",delivered="1063")
OBS_START=PREFIX.decode()+json.dumps(dict(META,event="stats-read-start"))
OBS_END=PREFIX.decode()+json.dumps(dict(META,event="stats-read-end",statsAvailable=True,snapshot=POST,
                                      phaseDelta={"admitted":"64","delivered":"63","setupRejected":"0","failed":"0"}))

def row(round_n,growth=0):
    return dict(MEM,round=round_n,elapsedMs=1000*round_n,sync=1000000*round_n,**{"async":100000*round_n},workers=100*round_n,rss=MEM["rss"]+growth*1048576,growthMiB=growth,stages=S)

def out(x):return "print("+repr(json.dumps(x))+",flush=True);"
def err(s):return "print("+repr(s)+",file=sys.stderr,flush=True);"

class Cases(unittest.TestCase):
    def collect(self, body, target=1000, cap=1.0):
        with tempfile.TemporaryDirectory(prefix="collector-mock-only-",dir=HERE) as loc:
            output=Path(loc)/"run"
            res=capture([sys.executable,"-c","import sys,time;"+out({"warmup":MEM})+body],
                        {"PATH":os.environ["PATH"]},output,cap_s=cap,target=target)
            self.assertEqual(res["qualification"],"not-run")
            for stream in ["stdout","stderr"]:
                self.assertEqual(res[stream+"Sha256"],hashlib.sha256((output/(stream+".raw")).read_bytes()).hexdigest())
            return res,(output/"stderr.raw").read_bytes()
    def test_round_stop(self):
        r,_=self.collect(out(row(1))+"time.sleep(10)",target=1)
        self.assertEqual(r["verdict"],"not-reproduced-in-bounded-diagnostic")
        self.assertEqual(r["stopReason"],"target-rounds")
        self.assertEqual(r["completeRounds"],1)
    def test_time_cap(self):
        r,_=self.collect(out(row(1))+"time.sleep(10)",cap=0.35)
        self.assertEqual(r["stopReason"],"time-cap")
        self.assertEqual(r["verdict"],"not-reproduced-in-bounded-diagnostic")
    def test_timeout_drains_observation(self):
        r,raw=self.collect(out(row(1))+err("round timeout: async")+err(OBS_START)+err(OBS_END)+"sys.exit(1)")
        self.assertEqual(r["verdict"],"original-watchdog-observed")
        self.assertEqual(r["exitCode"],1)
        self.assertEqual(r["watchdogMarkers"],[{"source":"round","phase":"async"}])
        self.assertEqual(r["observerRecords"],2)
        self.assertFalse(r["observerReadIncomplete"])
        self.assertEqual(r["lastObserverRead"]["phaseDelta"]["delivered"],"63")
        self.assertIn(OBS_END.encode(),raw)
    def test_unknown_stderr_is_failure(self):
        r,raw=self.collect(out(row(1))+err("unknown failure")+"sys.exit(1)")
        self.assertIn("unexpected-stderr",r["failureReasons"]);self.assertIn(b"unknown failure",raw)
    def test_incomplete_observer_failure(self):
        r,_=self.collect(out(row(1))+err(OBS_START)+"sys.exit(1)")
        self.assertIn("observer-read-incomplete",r["failureReasons"])
    def test_rss_gate_independent(self):
        r,_=self.collect(out(row(1,growth=257))+err("RSS growth exceeded configured budget")+"sys.exit(1)",target=1)
        self.assertIn("rss-over-budget",r["failureReasons"])
        self.assertNotEqual(r["verdict"],"not-reproduced-in-bounded-diagnostic")
    def test_malformed_observer_and_bad_stdout_fail_closed(self):
        r,_=self.collect(err(PREFIX.decode()+"{}")+out({"round":1})+"sys.exit(1)")
        self.assertIn("invalid-observer-line",r["failureReasons"]);self.assertIn("invalid-stdout-line",r["failureReasons"])
    def test_duplicate_elapsed_and_invalid_memory_fail_closed(self):
        second=row(2);second["elapsedMs"]=1000
        r,_=self.collect(out(row(1))+out(second)+"sys.exit(1)")
        self.assertIn("invalid-stdout-line",r["failureReasons"])
        first=row(1);first["heapUsed"]=first["heapTotal"]+1
        r,_=self.collect(out(first)+"sys.exit(1)")
        self.assertIn("invalid-stdout-line",r["failureReasons"])
if __name__=="__main__": unittest.main()
