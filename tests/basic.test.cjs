const test = require('node:test')
const assert = require('node:assert/strict')
const { Worker } = require('node:worker_threads')
const addon = require('../dist')
const { execFileSync } = require('node:child_process')
const fs = require('node:fs')
const path = require('node:path')
const os = require('node:os')

test('same exports from ESM and CommonJS', async () => {
  const esm = await import('../dist/index.mjs')
  assert.equal(esm.add(1,2),3)
  assert.equal(esm.Counter,addon.Counter)
  assert.equal(addon.noop(),undefined)
  assert.throws(()=>addon.divide(1,0),/division by zero/)
  assert.throws(()=>addon.add('1',2))
  assert.throws(()=>addon.add())
})
test('UTF-8 byte boundaries and independently owned buffers',()=>{
  for(const n of [0, 1, 252, 508, 511, 512, 65536]){
    const str='x'.repeat(n)+'\0あ😀'
    assert.equal(addon.echo(str),str)
    const b=Buffer.alloc(n+1,17).subarray(1)
    const copy=addon.copyBytes(b)
    assert.deepEqual(copy,b)
    b.fill(99)
    if(n) assert.equal(copy[0],17)
  }
})
test('records and pending JavaScript exceptions',()=>{
  const user={id:7,age:31,score:9.5,active:true,name:'Alice'}
  assert.deepEqual(addon.makeUser(7),user)
  assert.equal(addon.read(user),53.5)
  assert.throws(()=>addon.makeUser(2**31))
  assert.throws(()=>addon.read({...user,get score(){throw Error('getter failed')}}),/getter failed/)
})
test('instances and independent handles',()=>{
  const a=new addon.Counter(), b=new addon.Counter()
  assert.deepEqual([a.increment(),a.increment(),b.increment()],[1,2,1])
  assert.throws(()=>a.increment.call({}))
})
test('async results and AbortSignal',async()=>{
  const r=await Promise.all(Array.from({length:512},(_,i)=>addon.doubleAsync(i)))
  assert(r.every((v,i)=>v===i*2))
  const c=new AbortController()
  const p=addon.wait(3000,{signal:c.signal})
  c.abort()
  await assert.rejects(p)
  await assert.rejects(addon.wait(3000,{signal:c.signal}))
})
test('worker registration and cleanup',async()=>{
  const code="const {workerData,parentPort}=require('node:worker_threads');require(workerData).doubleAsync(21).then(x=>parentPort.postMessage(x))"
  for(let i=0;i<3;i++)await new Promise((resolve,reject)=>{
    const w=new Worker(code,{eval:true,workerData:require.resolve('../dist')})
    let value
    w.once('message',x=>{value=x})
    w.once('error',reject)
    w.once('exit',n=>n===0&&value===42?resolve():reject(Error('worker failed')))
  })
})
test('offline npm installation from a packed archive',()=>{
  const tmp=fs.mkdtempSync(path.join(os.tmpdir(),'gonapi-'))
  try{
    const npm=(...args)=>execFileSync('npm',args,{cwd:tmp,encoding:'utf8',shell:process.platform==='win32',stdio:['ignore','pipe','pipe']})
    fs.cpSync(path.resolve('dist'),path.join(tmp,'pkg'),{recursive:true})
    const [pkg]=JSON.parse(npm('pack','./pkg','--json','--ignore-scripts','--offline'))
    const names=pkg.files.map(f=>f.path).sort()
    assert.deepEqual(names,['addon.node','index.d.ts','index.js','index.mjs','package.json'])
    npm('install','./'+pkg.filename,'--offline','--ignore-scripts','--no-audit','--no-fund')
    execFileSync(process.execPath,['-e',"if(require('basic').add(20,22)!==42)process.exit(1)"],{cwd:tmp})
  } finally {fs.rmSync(tmp,{recursive:true,force:true,maxRetries:3})}
})
