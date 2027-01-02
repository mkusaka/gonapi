#!/usr/bin/env python3
"""One small fake-addon entry-point test; no real binary or active soak touched."""
import hashlib, json, pathlib, subprocess, sys, tempfile
from make_observed_stress import transform
here=pathlib.Path(__file__).resolve().parent
source=pathlib.Path(sys.argv[1]).resolve()
original=source.read_bytes()
mock=r'''
'use strict'
// MOCK ONLY: no native code. Long timers hold worker threads pending.
const mode=process.env.OBS_FAKE_MODE || 'pass';
let admitted=0n, delivered=0n, pending=0;
class Counter {
  constructor(state = {n:0}) { this.state=state }
  increment() { return ++this.state.n }
  dispose() {}
  delay() { return new Promise(resolve=>setTimeout(resolve,300000)) }
}
module.exports = {
  add:(a,b)=>a+b,
  doubleAsync(n) {
    admitted++;
    if (mode === 'pending' && n===0) {pending++;return new Promise(()=>{})}
    delivered++;
    if (mode === 'delivered' && n===0) return new Promise(()=>{})
    return Promise.resolve(n*2)
  },
  Counter,
  counterAlias(c) {return c==null?null:new Counter(c.state)},
  wait(ms, options={}) {
    return new Promise((resolve,reject)=>{
      const t=setTimeout(resolve,ms);
      options.signal?.addEventListener('abort',()=>{clearTimeout(t);reject(Error('mock abort'))},{once:true})
    })
  },
  readMany:()=>9600,
  makeMany:()=>[],
  copyBytes:b=>Buffer.from(b),
  $gonapi:{stats:()=>({pending,running:pending,waiting:0,maxPending:4096,
    maxConcurrency:4096,maxInputBytes:0,admitted,delivered,setupRejected:0n,failed:0n})}
}
'''
# In negative mock tests only the official 120-second *warmup* watchdog is
# accelerated via a preload. No qualification binary, process, or source.
shorten=r'''
const t=global.setTimeout;
global.setTimeout=(fn,ms,...rest)=>t(fn,ms===120000?50:ms,...rest);
'''
import os
with tempfile.TemporaryDirectory(prefix="mock-only-", dir=here) as tmp:
    root=pathlib.Path(tmp)
    # Generator negative controls in a mock-only candidate root.
    guardroot=root/"fake-original-candidate"
    guardv=guardroot/"verification";guardv.mkdir(parents=True)
    originalcopy=guardv/"stress.cjs";originalcopy.write_bytes(original)
    wrongdir=guardroot/"unexpected-output"
    refusal=subprocess.run([sys.executable,str(here/"make_observed_stress.py"),str(originalcopy),str(wrongdir)],text=True,capture_output=True,timeout=5)
    assert refusal.returncode!=0 and not wrongdir.exists(),refusal.stderr
    originalcopy.write_bytes(original+b"// changed input\n")
    refusal=subprocess.run([sys.executable,str(here/"make_observed_stress.py"),str(originalcopy),str(root/"other-output")],text=True,capture_output=True,timeout=5)
    assert refusal.returncode!=0 and not (root/"other-output").exists(),refusal.stderr
    print("PASS generator rejects output under source candidate root and rejects mismatched source hash")
    (root/"dist").mkdir();(root/"dist/index.js").write_text(mock)
    (root/"fake-watchdog.cjs").write_text(shorten)
    subprocess.run([sys.executable, str(here/"make_observed_stress.py"),str(source),str(root/"verification")],check=True,timeout=5)
    target=root/"verification/stress-observed.cjs"
    assert target.read_bytes()==transform(original)
    if b"await Promise.all(batch)" not in target.read_bytes(): raise AssertionError("await removed")
    def run(mode):
        cmd=["node","--expose-gc"]
        env={**os.environ,"OBS_FAKE_MODE":mode,"SOAK_SECONDS":"0","MAX_RSS_GROWTH_MIB":"256"}
        if mode!="pass": cmd+=["--require",str(root/"fake-watchdog.cjs")]
        cmd+=[str(target)]
        return subprocess.run(cmd,env=env,text=True,capture_output=True,timeout=10)
    ok=run("pass")
    assert ok.returncode==0, ok.stderr
    rows=[json.loads(x) for x in ok.stdout.splitlines()]
    assert rows[0].get("warmup") and len(rows)==3 and rows[-1]["round"]==2, rows
    assert "gonapi-async-observation" not in ok.stderr, ok.stderr
    print("PASS fake entry point positive: unchanged warmup and two small rounds, no diagnostic lines")
    for mode in ["pending","delivered"]:
        p=run(mode)
        assert p.returncode==1 and "warmup timeout: async" in p.stderr, (p.returncode,p.stderr)
        r=[json.loads(x.split(" ",1)[1]) for x in p.stderr.splitlines() if x.startswith("gonapi-async-observation ")]
        assert len(r)==2 and r[-1]["event"]=="stats-read-end",p.stderr
        s=r[-1];assert s["reason"]=="warmup-watchdog" and s["batchOffset"]==0 and s["submitted"]==64 and s["validated"]==0 and s["batchState"]=="awaiting",s
        assert s["snapshot"]["pending"]==(1 if mode=="pending" else 0),s
        assert s["phaseDelta"]["delivered"]==("63" if mode=="pending" else "64"),s
        print("PASS fake unresolved", mode, "preserves nonzero watchdog exit and captures expected counters")
assert source.read_bytes()==original
print("PASS original source remained byte-identical:",hashlib.sha256(original).hexdigest())
