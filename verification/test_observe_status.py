"""Synthetic snapshot tests; no process is started or restarted."""

import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory
import unittest

import observe_status as o

S = 10**9
HERE = Path(__file__).resolve().parent


class StatusSnapshot(unittest.TestCase):
    def setUp(self):
        tmp = TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)/"observation"
        self.root.mkdir()
        self.run = self.root/"run"
        self.run.mkdir()
        self.host = {"bootSha256":"a"*64,"hostSha256":"b"*64}
        self.now = 10000*S
        self.observer_start = {"host":self.host,"candidate":{"revision":"c"*64,"binarySha256":"d"*64}}
        self.start = {"revision":"c"*64,"binarySha256":"d"*64,"startedMs":self.now//10**6-2500100}
        self.save(self.root/"observer-start.json",self.observer_start)
        self.save(self.run/"start.json",self.start)
        self.save(self.run/"process.json",{"pid":7})
        self.sup = {"pid":5,"parentPid":1,"startTicks":200,"state":"S"}
        self.n = {"pid":7,"parentPid":5,"startTicks":201,"state":"S"}
        self.samples = [
            dict(host=self.host,monotonicNs=0,wallNs=self.now-100*S,supervisor=self.sup,node=None,
                 recordedNodePid=None,supervisorExit=None),
            dict(host=self.host,monotonicNs=1*S,wallNs=self.now-99*S,supervisor=self.sup,node=self.n,
                 recordedNodePid=7,supervisorExit=None),
            dict(host=self.host,monotonicNs=61*S,wallNs=self.now-39*S,supervisor=self.sup,node=self.n,
                 recordedNodePid=7,supervisorExit=None)]
        self.write_obs()
        self.baseline = 80*o.MIB
        self.lifecycle = [{"warmup":{"rss":self.baseline}}]
        for i in range(1,251):
            # Constant slope 1 MiB per 100 rounds, 10s per round.
            growth = i*o.MIB//100
            self.lifecycle.append(dict(round=i,elapsedMs=i*10000,sync=i*1000000,
                                       **{"async":i*100000},workers=i*100,rss=self.baseline+growth,
                                       heapUsed=7*o.MIB,external=4*o.MIB,growthMiB=growth/o.MIB))
        self.write_lifecycle()

    def save(self,path,obj):
        path.write_text(json.dumps(obj)+"\n")

    def write(self,path,rows):
        path.write_text("".join(json.dumps(row)+"\n" for row in rows))

    def write_obs(self):
        self.write(self.root/"host-observations.jsonl",self.samples)

    def write_lifecycle(self):
        self.write(self.run/"lifecycle.jsonl",self.lifecycle)

    def status(self,now=None,blocks=5):
        return o.status(self.root,blocks,now=self.now if now is None else now)

    def test_fresh_progress_and_trend(self):
        s=self.status()
        self.assertEqual(s["qualification"],"not-checked")
        self.assertEqual(s["state"],"recent-live-observation")
        self.assertEqual(s["observations"]["lastLiveObservationAgeSeconds"],39)
        p=s["progress"]
        self.assertEqual(p["rounds"],250)
        self.assertEqual(p["elapsedMs"],2500000)
        self.assertEqual(p["sync"],250000000)
        self.assertEqual(p["peakGrowthMiB"],2.5)
        self.assertEqual(p["peakRssMiB"],82.5)
        blocks=p["recentHundredRoundBlocks"]
        self.assertEqual([b["samples"] for b in blocks],[100,100,50])
        self.assertEqual([b["completeHundred"] for b in blocks],[True,True,False])
        self.assertAlmostEqual(blocks[0]["medianRssGrowthMiB"],0.505,places=5)
        self.assertAlmostEqual(blocks[1]["medianChangeFromPreviousBlockMiB"],1,places=5)
        self.assertAlmostEqual(blocks[2]["slopeRssMiBPer100Rounds"],1,places=5)
        self.assertAlmostEqual(blocks[2]["slopeRssMiBPerHour"],3.6,places=5)
        self.assertEqual(self.status(blocks=1)["progress"]["recentHundredRoundBlocks"],blocks[-1:])

    def test_stale_or_future_live_observation_is_inconclusive(self):
        self.assertEqual(self.status(now=self.now+82*S)["state"],"inconclusive")
        self.assertEqual(self.status(now=self.now-40*S)["state"],"inconclusive")

    def test_missing_start_and_old_round_warn(self):
        self.start["startedMs"] -= 300000
        self.save(self.run/"start.json",self.start)
        s=self.status()
        self.assertTrue(any("sample is old" in w for w in s["warnings"]))
        (self.run/"start.json").unlink()
        self.assertEqual(self.status()["state"],"inconclusive")

    def test_transient_partial_line_does_not_create_round(self):
        p=self.run/"lifecycle.jsonl"
        with p.open("ab") as f:
            f.write(b'{"round":251,"rss":')
        s=self.status()
        self.assertEqual(s["progress"]["rounds"],250)
        self.assertTrue(any("incomplete line" in w for w in s["warnings"]))

    def test_corrupt_complete_history_is_not_fresh_live_evidence(self):
        with (self.root/"host-observations.jsonl").open("ab") as f:
            f.write(b'invalid json\n')
        s=self.status()
        self.assertEqual(s["state"],"inconclusive")
        self.assertTrue(any("invalid complete line" in w for w in s["warnings"]))

    def test_pid_reuse_and_missing_observation(self):
        self.samples[-1]["node"]=self.n|{"startTicks":999}
        self.write_obs()
        self.assertEqual(self.status()["state"],"inconclusive")
        (self.root/"host-observations.jsonl").unlink()
        self.assertEqual(self.status()["state"],"inconclusive")

    def test_node_departure_then_terminal_exit(self):
        self.samples[-1]["node"]=None
        self.write_obs()
        self.assertEqual(self.status()["state"],"inconclusive")
        self.samples[-1]["supervisor"]=None
        self.samples[-1]["supervisorExit"]=1
        self.write_obs()
        s=self.status()
        self.assertEqual(s["state"],"terminal-recorded")
        self.assertEqual(s["observations"]["observedExitCode"],1)
        self.assertEqual(s["qualification"],"not-checked")

    def test_result_is_not_qualification(self):
        self.save(self.run/"result.json",{"passed":True,"exitCode":0,"finishedMs":self.now//10**6})
        s=self.status()
        self.assertEqual(s["state"],"terminal-recorded")
        self.assertEqual(s["qualification"],"not-checked")
        self.assertTrue(s["reportedSupervisorResult"]["passed"])
        self.assertIsNone(s["reportedObserverResult"])

    def test_inconsistent_counter_and_peak_budget(self):
        self.lifecycle[200]["sync"]=0
        self.write_lifecycle()
        s=self.status()
        self.assertEqual(s["progress"]["rounds"],199)
        self.assertTrue(any("counter" in w for w in s["warnings"]))
        self.lifecycle[200]["sync"]=200*1000000
        self.lifecycle[10].update(rss=self.baseline+257*o.MIB,growthMiB=257)
        self.write_lifecycle()
        s=self.status()
        self.assertEqual(s["progress"]["peakGrowthMiB"],257)
        self.assertTrue(any("256 MiB" in w for w in s["warnings"]))

    def test_cli_is_read_only_and_missing_results_not_accepted(self):
        before={p.relative_to(self.root):p.read_bytes() for p in self.root.rglob("*") if p.is_file()}
        r=subprocess.run([sys.executable,"-B",str(HERE/"observe_status.py"),str(self.root),"--recent-blocks","2"],
                         capture_output=True,text=True,timeout=5)
        self.assertEqual(r.returncode,0,r.stderr)
        s=json.loads(r.stdout)
        self.assertEqual(len(s["progress"]["recentHundredRoundBlocks"]),2)
        self.assertEqual(s["qualification"],"not-checked")
        self.assertEqual(before,{p.relative_to(self.root):p.read_bytes() for p in self.root.rglob("*") if p.is_file()})


if __name__=="__main__":
    unittest.main()
