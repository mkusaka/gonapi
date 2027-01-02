'use strict'
const assert = require('node:assert/strict')
const inspector = require('node:inspector')
const path = require('node:path')
const [label, file, mode, workload] = process.argv.slice(2)
assert(['gonapi','napi-go','napi-rs','gonapi-probe','napi-go-probe'].includes(label))
assert(['measure','go-profile','node-profile','native-profile'].includes(mode))
const addon = require(path.resolve(file))
const probe = label.endsWith('-probe')
assert(mode !== 'go-profile' || probe)
let sink = 0
const initial = 90

function expected(size, byte) { return Buffer.alloc(size, byte) }
function alignedBuffer(size, offset) {
  assert(probe && [0,16,32,48].includes(offset))
  const parent = expected(size+64, initial)
  const base = addon.probeAlignment(parent)
  assert(Number.isInteger(base) && base >= 0 && base < 64)
  const start = (offset - base + 64) % 64
  const result = parent.subarray(start,start+size)
  assert.equal(addon.probeAlignment(result),offset)
  return result
}
function checkXor(f, input, returnsTime = false) {
  const before = Buffer.from(input)
  const result = f(input)
  if (returnsTime) assert(Number.isFinite(result) && result >= 0)
  assert.deepEqual(input, Buffer.from(before.map(x => x ^ 0x5a)))
  f(input)
  assert.deepEqual(input,before)
}
function check() {
  assert.equal(addon.add(17,25),42)
  assert.equal(addon.noop(),undefined)
  const b = expected(1<<20, initial)
  checkXor(input => addon.xorInPlace(input),b)
  if (probe) {
    assert.equal(addon.probeBorrowNoop(b),undefined)
    assert.deepEqual(b, expected(1<<20,initial))
    checkXor(input => addon.probeXorTimed(input),b,true)
    checkXor(input => addon.probeXorRepeat(input),b)
    assert.equal(addon.probeAlignment(Buffer.alloc(0)),-1)
    const off = addon.probeAlignment(b)
    assert(Number.isInteger(off) && off >= 0 && off < 64)
  }
}
function runNoop(count) {
  for (let i=0;i<count;i++) addon.noop()
  return 0
}
function runXor(count,input) {
  for (let i=0;i<count;i++) {
    addon.xorInPlace(input)
    sink += input[0]
  }
  return 0
}
function runBorrow(count,input) {
  for (let i=0;i<count;i++) addon.probeBorrowNoop(input)
  return 0
}
function runTimed(count,input) {
  let t=0
  for (let i=0;i<count;i++) {
    t += addon.probeXorTimed(input)
    sink += input[0]
  }
  return t
}
function runRepeat(count,input) {
  for (let i=0;i<count;i++) {
    addon.probeXorRepeat(input)
    sink += input[0]
  }
  return 0
}

function oneMeasure(name, count, multiplier, run, input, checks=true) {
  const samplesNs=[], innerNs=[]
  for (let i=0;i<12;i++) {
    const start = process.hrtime.bigint()
    const inner = run(count, input)
    const time = Number(process.hrtime.bigint()-start)
    assert(Number.isFinite(inner) && inner >= 0)
    if(i>=3) {
      samplesNs.push(time/(count*multiplier))
      if (name.startsWith('timed')) innerNs.push(inner/count)
    }
    if(checks && input) {
      // All measured batches have even mutation parity by construction.
      assert.equal(input[0],initial)
      assert.equal(input.at(-1),initial)
    }
  }
  if(input) assert.deepEqual(input,expected(input.length,initial))
  return {name,count,multiplier,samplesNs,
    innerNs: innerNs.length ? innerNs : null,
    alignment:probe && input?.length ? addon.probeAlignment(input) : null}
}
function measure() {
  const rows=[
    oneMeasure('noop',500000,1,runNoop,null),
    oneMeasure('xor-default',256,1,runXor,expected(1<<20,initial)),
  ]
  if(probe) {
    rows.push(oneMeasure('borrow-empty',500000,1,runBorrow,expected(0,initial),false))
    rows.push(oneMeasure('borrow-1MiB',500000,1,runBorrow,expected(1<<20,initial)))
    rows.push(oneMeasure('timed-default',256,1,runTimed,expected(1<<20,initial)))
    for(const offset of [0,16,32,48]) {
      const input=alignedBuffer(1<<20,offset)
      rows.push(oneMeasure('xor-aligned-'+offset,256,1,runXor,input))
      rows.push(oneMeasure('timed-aligned-'+offset,256,1,runTimed,input))
      rows.push(oneMeasure('repeat33-aligned-'+offset,8,33,runRepeat,input))
    }
  }
  return rows
}
function nodeSummary(profile) {
  // No URL, script ID, path, address, full stack, or user data is returned.
  const names = new Set(['runNoop','runXor','noop','xorInPlace','(program)',
      '(garbage collector)','(idle)','(root)'])
  const nodes = new Map(profile.nodes.map(n=>[n.id,n.callFrame]))
  assert(profile.samples?.length > 0 && profile.samples.length===profile.timeDeltas.length)
  const counts={}
  for(const id of profile.samples) {
    const f=nodes.get(id)
    assert(f)
    const key=names.has(f.functionName)?f.functionName:f.url.startsWith('node:')?'node-internal':'other-js-or-unresolved'
    counts[key]=(counts[key]||0)+1
  }
  return {samples:profile.samples.length, elapsedMicroseconds:profile.endTime-profile.startTime,
    leafSampleCounts:counts}
}
function post(session, method, params={}) {
  return new Promise((resolve,reject)=>session.post(method,params,(err,data)=>err?reject(err):resolve(data)))
}
async function profileWork() {
  assert(['noop','xor'].includes(workload))
  const input = expected(1<<20,initial)
  const count = workload==='noop'?20_000_000:80_000
  const run = workload==='noop'?runNoop:runXor
  // Warm up outside the profiled interval.
  run(workload==='noop'?100000:64,input)
  assert.equal(input[0],initial)
  let session
  if(mode==='go-profile') addon.profileStart()
  if(mode==='node-profile') {
    session=new inspector.Session()
    session.connect()
    await post(session,'Profiler.enable')
    await post(session,'Profiler.setSamplingInterval',{interval:1000})
    await post(session,'Profiler.start')
  }
  const cpuStart=process.cpuUsage()
  const start=process.hrtime.bigint()
  run(count,input)
  const elapsedNs=Number(process.hrtime.bigint()-start)
  const cpu=process.cpuUsage(cpuStart)
  let v8=null
  if(mode==='go-profile') addon.profileStop()
  if(session) {
    const data=await post(session,'Profiler.stop')
    v8=nodeSummary(data.profile)
    await post(session,'Profiler.disable')
    session.disconnect()
  }
  assert.deepEqual(input,expected(input.length,initial))
  return {workload,count,elapsedNs,processUserCpuUs:cpu.user,processSystemCpuUs:cpu.system,
    alignment:probe?addon.probeAlignment(input):null,v8}
}
(async()=>{
  check()
  if(global.gc) global.gc()
  const data=mode==='measure'?measure():await profileWork()
  assert(Number.isFinite(sink))
  console.log(JSON.stringify({label,mode,data}))
})().catch(e=>{
  console.error('diagnostic workload failed')
  process.exitCode=1
})
