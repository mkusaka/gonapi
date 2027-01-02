import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch
import sys
import io
import hashlib

import paired_runtime_diagnostic as d

M = {"rss": 80 * d.MIB, "heapTotal": 8 * d.MIB, "heapUsed": 4 * d.MIB,
     "external": 1024 * 1024, "arrayBuffers": 1024}


def row(i, rss=None, heap=None):
    v = dict(M)
    v["rss"] = M["rss"] + (100 * i * 448 if rss is None else rss)
    v["heapTotal"] = M["heapTotal"] if heap is None else M["heapTotal"] + heap
    return dict(v, round=i, elapsedMs=1800*i, sync=1000000*i, workers=100*i, **{"async":100000*i},
                growthMiB=(v["rss"]-M["rss"])/d.MIB, stages={key:10 for key in d.STAGES})


def data(n, over=False, heap=False):
    records=[{"warmup":M}]+[row(i, d.MIB*257 if over and i==n else None,
                              d.MIB*32 if heap and i>=120 else None) for i in range(1,n+1)]
    return b"".join(json.dumps(x).encode()+b"\n" for x in records)


class Tests(unittest.TestCase):
    def test_valid_and_partial(self):
        t=d.Transcript()
        b=data(12)
        for i in range(0,len(b),23):
            t.feed(b[i:i+23])
        t.feed(b'{"partial":')
        self.assertEqual(12,len(t.rows))
        self.assertEqual(11,t.describe()["partialTrailingBytes"])
        self.assertTrue(t.describe()["rssWithinBudget"])

    def test_wrong_counts(self):
        t=d.Transcript()
        invalid=row(1)
        invalid["workers"]=99
        with self.assertRaises(d.Invalid):
            t.feed(json.dumps({"warmup":M}).encode()+b"\n"+json.dumps(invalid).encode()+b"\n")

    def test_rss_failure_not_lost(self):
        t=d.Transcript();t.feed(data(12,over=True))
        self.assertEqual("rss-budget-exceeded",d.verdict({"stopReason":"target-observed","exitCode":-15},t))
        self.assertFalse(t.describe()["rssWithinBudget"])

    def test_slopes_and_jumps(self):
        t=d.Transcript();t.feed(data(255,heap=True))
        self.assertAlmostEqual(d.slopes(t.rows[120:])["rss"],448.0)
        self.assertEqual([{"round":120,"heapTotalDeltaMiB":32.0,"rssDeltaMiB":44800/d.MIB}],
                         d.jumps(t.rows))

    def test_actual_capture_stops_only_own_child(self):
        with tempfile.TemporaryDirectory() as temp:
            p=Path(temp); exe=p/"fake"
            # No real Node or addon. A diagnostic stand-in emits complete records, then waits.
            exe.write_text("#!"+sys.executable+"\nimport sys,time\nsys.stdout.buffer.write("+repr(data(10))+");sys.stdout.flush();time.sleep(30)\n")
            exe.chmod(0o700); result={}
            with patch.object(d,"TARGET",10),patch.object(d,"process_sample",return_value=None):
                t=d.capture(str(exe),dict(__import__("os").environ),p,result)
                self.assertEqual("target-samples-observed",d.verdict(result,t))
                self.assertEqual(-15,result["exitCode"])
                self.assertEqual("target-observed",result["stopReason"])
                self.assertEqual(d.sha(p/"lifecycle.jsonl"),result["logSha256"])

    def test_actual_capture_records_rss_exit(self):
        with tempfile.TemporaryDirectory() as temp:
            p=Path(temp);exe=p/"fake"
            exe.write_text("#!"+sys.executable+"\nimport sys\nsys.stdout.buffer.write("+repr(data(10,over=True))+");sys.stdout.flush();sys.stderr.write("+repr(d.RSS_LABEL.decode())+");sys.stderr.flush();sys.exit(1)\n")
            exe.chmod(0o700);result={}
            with patch.object(d,"TARGET",10),patch.object(d,"process_sample",return_value=None):
                t=d.capture(str(exe),dict(__import__("os").environ),p,result)
                self.assertEqual("rss-budget-exceeded",d.verdict(result,t))
                self.assertTrue(result["rssAssertionMarkerSeen"])
                self.assertEqual(1,result["exitCode"])

    def test_early_exit_not_passed(self):
        t=d.Transcript();t.feed(data(10))
        self.assertEqual("unexpected-or-interrupted",
                         d.verdict({"stopReason":"natural-exit","exitCode":0,"supervisedMs":999},t))

    def test_compare_rejects_mismatched_boot(self):
        # Use the actual compare entry point with synthetic receipts, no process.
        pin={k:"a"*64 for k in d.PINS};pin["node"]=d.VERSIONS[0]
        def make(version,boot,start,end):
            candidate={k:pin[k] for k in d.PINS-{"checkerSha256","node"}}
            return {"start":{"startedMs":start,"identity":{"bootSha256":boot,"libc":"glibc 2.39",
                    "platform":"linux-x64","GOMAXPROCS":"2","logicalCpus":4,"candidate":candidate,
                    "checkerSha256":pin["checkerSha256"],"runtime":{"node":version}}},
                    "finishedMs":end,"verdict":"target-samples-observed"}
        x=d.Transcript();x.feed(data(255));y=d.Transcript();y.feed(data(230))
        a=make(d.VERSIONS[0],"X",10,20);b=make(d.VERSIONS[1],"Y",21,30)
        with tempfile.TemporaryDirectory() as temp,patch.object(d,"read_arm",side_effect=[(a,x),(b,y)]):
            with self.assertRaises(d.Invalid):
                d.compare(Path("a"),Path("b"),pin,Path(temp)/"result.json")
        b["start"]["identity"]["bootSha256"]="X"
        with tempfile.TemporaryDirectory() as temp,patch.object(d,"read_arm",side_effect=[(a,x),(b,y)]),patch("sys.stdout",new=io.StringIO()):
            output=Path(temp)/"result.json";self.assertEqual(0,d.compare(Path("a"),Path("b"),pin,output))
            result=json.loads(output.read_bytes())
            self.assertEqual(230,result["commonRounds"])
            self.assertEqual("not-run",result["qualification"])


if __name__=="__main__":
    unittest.main()
