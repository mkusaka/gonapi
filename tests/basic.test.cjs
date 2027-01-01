const test = require('node:test')
const assert = require('node:assert/strict')
const { Worker } = require('node:worker_threads')
const addon = require('../dist')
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
test('class transfer tokens are private and aliases survive pending work and disposal', async () => {
  const original = new addon.Counter()
  const alias = addon.counterAlias(original)
  assert(alias instanceof addon.Counter)
  assert.notEqual(alias, original)
  assert.equal(original.increment(), 1)
  assert.equal(alias.increment(), 2)
  const unexpected = () => { throw Error('constructor inspected unrelated token') }
  const proxy = new Proxy({}, { get: unexpected, getPrototypeOf: unexpected })
  // Counter accepts extra arguments. None of these caller-supplied values
  // may be mistaken for a private transfer of an existing native instance.
  for (const argument of [{}, Object.create(null), proxy, Symbol('token'), original, alias]) {
    const unrelated = new addon.Counter(argument)
    assert.equal(unrelated.increment(), 1)
    unrelated.dispose()
  }
  assert.equal(original.increment(), 3)
  assert.equal(await alias.delay(1), 3)
  const later = addon.counterAlias(alias)
  const pending = later.delay(10)
  original.dispose()
  alias.dispose()
  later.dispose()
  later.dispose()
  assert.equal(await pending, 3)
  await assert.rejects(later.delay(1), { code: 'ERR_GONAPI_CLOSED' })
  assert.equal(addon.counterAlias(null), null)
  const fresh = new addon.Counter()
  assert.equal(fresh.increment(), 1)
  fresh.dispose()
})
test('async capacity is bounded and available again after delivery', async () => {
  // No yield between calls. Workers may finish immediately, but delivery
  // cannot decrement the pending count until the next event-loop turn.
  const pending = Array.from({ length: 4096 }, (_, i) => addon.doubleAsync(i))
  await assert.rejects(addon.doubleAsync(0), {
    code: 'ERR_GONAPI_CAPACITY',
    message: 'too many pending calls'
  })
  const results = await Promise.all(pending)
  assert(results.every((value, i) => value === i * 2))
  assert.equal(await addon.doubleAsync(21), 42)
})
test('AbortSignal',async()=>{
  const c=new AbortController()
  const p=addon.wait(3000,{signal:c.signal})
  c.abort()
  const aborted = { name: 'AbortError', code: 'ABORT_ERR' }
  await assert.rejects(p, aborted)
  await assert.rejects(addon.wait(3000,{signal:c.signal}), aborted)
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
    const run = require('./run.cjs')(tmp)
    const npm = (...args) => run('npm', args)
    fs.cpSync(path.resolve('dist'),path.join(tmp,'pkg'),{recursive:true})
    const [pkg]=JSON.parse(npm('pack','./pkg','--json','--ignore-scripts','--offline'))
    const names=pkg.files.map(f=>f.path).sort()
    assert.deepEqual(names,['THIRD-PARTY-NOTICES.txt','addon.node','index.d.ts','index.js','index.mjs','package.json','stream.cjs','stream.d.cts','stream.d.mts','stream.mjs'])
    npm('install','./'+pkg.filename,'--offline','--ignore-scripts','--no-audit','--no-fund')
    run(process.execPath,['-e',"if(require('basic').add(20,22)!==42)process.exit(1)"])
  } finally {fs.rmSync(tmp,{recursive:true,force:true,maxRetries:3})}
})
