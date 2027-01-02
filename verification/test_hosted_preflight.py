"""Synthetic hosted preflight gate and capture orchestration tests; no Node/workers."""
import copy
from contextlib import redirect_stdout
import hashlib
import io
import json
import os
from pathlib import Path
from tempfile import TemporaryDirectory
from types import SimpleNamespace
from unittest import TestCase,main,mock

import hosted_preflight as d


class DiagnosticGate(TestCase):
    def summary(self,raw_sha="a"*64):
        n=2000
        initial=70*1048576
        return {"profile":"counts-and-memory","sha256":raw_sha,"rounds":n,
                "elapsedMs":d.DURATION_MS,"sync":n*1000000,"async":n*100000,"workers":n*100,
                "budgetMiB":256,"initialRss":initial,"peakRss":initial+100*1048576,
                "finalRss":initial+90*1048576,"peakGrowthMiB":100.0,"finalGrowthMiB":90.0}

    def gate(self,summary=None,capture=None,elapsed=None,digest="a"*64):
        return d.verify_diagnostic(summary or self.summary(),
                                   capture or {"exitCode":0,"supervisedMs":d.DURATION_MS+10,"logSha256":"a"*64},
                                   1798841000000,1798841000000+(elapsed or d.DURATION_MS+20),digest)

    def test_exact_diagnostic_duration(self):
        self.assertTrue(self.gate())

    def test_counts_only_shorter_than_requested_does_not_pass(self):
        s=self.summary();s["elapsedMs"]=100000
        with self.assertRaisesRegex(d.Invalid,"duration"):
            self.gate(s)

    def test_wrong_profile_exit_clock_digest_and_counts(self):
        for change,message in (({"profile":"24h"},"counts-only"),({"workers":1},"counts"),
                               ({"peakRss":1000},"RSS"),({"sha256":"b"*64},"digest")):
            with self.subTest(change=change):
                s=self.summary()|change
                with self.assertRaisesRegex(d.Invalid,message):
                    self.gate(s)
        with self.assertRaisesRegex(d.Invalid,"did not exit zero"):
            self.gate(capture={"exitCode":1,"supervisedMs":d.DURATION_MS+10,"logSha256":"a"*64})
        with self.assertRaisesRegex(d.Invalid,"wall and monotonic"):
            self.gate(elapsed=d.DURATION_MS+180000)

    def test_rss_limit_not_weakened(self):
        s=self.summary()
        s["peakRss"]=s["initialRss"]+257*1048576
        s["peakGrowthMiB"]=257
        with self.assertRaisesRegex(d.Invalid,"RSS budget"):
            self.gate(s)

    def test_default_full_day_checker_must_reject(self):
        with mock.patch.object(d.subprocess,"run",return_value=SimpleNamespace(
            returncode=1,stdout=b"",stderr=b"less than 24 hours recorded\n")):
            d.verify_24h_denied(None,Path("diagnostic.jsonl"),{})
        with mock.patch.object(d.subprocess,"run",return_value=SimpleNamespace(
            returncode=0,stdout=b"{}",stderr=b"")):
            with self.assertRaisesRegex(d.Invalid,"did not reject"):
                d.verify_24h_denied(None,Path("diagnostic.jsonl"),{})

    def orchestration(self,failure=False):
        with TemporaryDirectory() as tmp:
            root=Path(tmp)/"source";root.mkdir()
            ver=root/"verification";ver.mkdir()
            (ver/"candidate.cjs").write_text("// fixture")
            pins={"revision":"1"*64,"sourceSha256":"2"*64,"binarySha256":"3"*64,
                  "packageSha256":"4"*64,"supervisorSha256":"5"*64,
                  "checkerSha256":d.sha(ver/"candidate.cjs"),"node":"v24.24.0"}
            pinpath=Path(tmp)/"pins.json";pinpath.write_text(json.dumps(pins))
            out=Path(tmp)/"run"; prior=Path.cwd()
            fake=SimpleNamespace(DAY=86400,Rejected=type("Rejected",(Exception,),{}))
            fake.identity=lambda _: {k:v for k,v in pins.items() if k not in ("checkerSha256","node")}|{"mode":"export"}
            raw=b"synthetic raw retained\n"; raw_hash=hashlib.sha256(raw).hexdigest()
            def cmd(*args,env):
                if args==("node","--version"):
                    return b"v24.24.0"
                self.assertFalse(failure,"failed capture must not run success checker")
                self.assertEqual(args[2],"--counts-only")
                self.assertEqual(fake.DAY,86400)
                return json.dumps(self.summary(raw_hash)).encode()
            fake.command=cmd
            def save(path,obj):
                with path.open("x") as f:
                    json.dump(obj,f)
            fake.save=save
            def capture(log,env,receipt):
                self.assertEqual(fake.DAY,d.SECONDS)
                self.assertEqual(env["SOAK_SECONDS"],str(d.SECONDS))
                self.assertEqual(env["MAX_RSS_GROWTH_MIB"],"256")
                self.assertEqual(env["GOMAXPROCS"],"2")
                save(log.parent/"process.json",{"pid":14})
                log.write_bytes(raw)
                receipt.update(pid=14,exitCode=-9 if failure else 0,
                               supervisedMs=d.DURATION_MS+10,logSha256=raw_hash)
                if failure:
                    raise fake.Rejected("RSS growth exceeded configured budget")
            fake.capture=capture
            fake.run=mock.Mock(side_effect=AssertionError("formal run must never be called"))
            fake.verify=mock.Mock(side_effect=AssertionError("formal verify must never be called"))
            wall=1798841000000*1000000
            times=[wall,wall+(d.DURATION_MS+20)*1000000,wall+(d.DURATION_MS+30)*1000000,
                   wall+(d.DURATION_MS+40)*1000000]
            try:
                with mock.patch.object(d,"load_supervisor",return_value=fake), \
                     mock.patch.object(d,"verify_24h_denied") as deny, \
                     mock.patch.object(d.time,"time_ns",side_effect=times), \
                     redirect_stdout(io.StringIO()):
                    code=d.run(root,out,pinpath)
                    self.assertEqual(code,1 if failure else 0)
                    self.assertEqual(deny.call_count,0 if failure else 1)
                self.assertEqual(fake.DAY,86400)
                fake.run.assert_not_called()
                fake.verify.assert_not_called()
                self.assertFalse((out/"start.json").exists())
                self.assertFalse((out/"result.json").exists())
                self.assertEqual((out/"lifecycle.jsonl").read_bytes(),raw)
                result=json.loads((out/"diagnostic-result.json").read_bytes())
                self.assertEqual(result["qualification"],"not-run")
                self.assertTrue(result["inputsMatchAtEnd"])
                self.assertEqual(result["lifecycle.jsonlSha256"],raw_hash)
                if failure:
                    self.assertEqual(result["verdict"],"diagnostic-failed")
                    self.assertEqual(result["failure"],"RSS growth exceeded configured budget")
                    self.assertEqual(result["capture"]["exitCode"],-9)
                    self.assertNotIn("countsOnlySummary",result)
                else:
                    self.assertEqual(result["verdict"],"target-duration-met-diagnostic-only")
                    self.assertEqual(result["fullDayChecker"],"rejected-shorter-than-24h")
            finally:
                os.chdir(prior)

    def test_success_capture_reuses_watchdog_not_formal_run(self):
        self.orchestration()

    def test_rss_failure_preserves_raw_receipt(self):
        self.orchestration(failure=True)


if __name__=="__main__":
    main()
