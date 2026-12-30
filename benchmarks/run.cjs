// Interleave equivalent APIs. The optional second addon must expose the same operations.
const assert = require('node:assert/strict')
const path = require('node:path')
const os = require('node:os')
const impls = [require('../dist')]
if (process.argv[2]) impls.push(require(path.resolve(process.argv[2])))
const user = {id: 7, age: 31, score: 9.5, active: true, name: 'Alice'}
const data = Buffer.alloc(65536, 90)
for (const m of impls) {
  assert.deepEqual(m.makeUser(7), user)
  assert.equal(m.read(user), 53.5)
  for (const key of ['copyBytes', 'copyView']) {
    const output = m[key](data)
    assert.deepEqual(output, data)
    output[0] = 1
    assert.equal(data[0], 90)
  }
  const str = '界'.repeat(8192)
  assert.equal(m.echo(str), str)
}
const cases = [
  ['noop', 30000, m => () => { m.noop(); return 1 }],
  ['add', 15000, m => () => m.add(17, 25)],
  ...[16,1024,65536].map(n => ['echo'+n, Math.max(64,Math.floor(500000/n)), m => {
    const text='x'.repeat(n)
    return () => m.echo(text).length
  }]),
  ...['copyBytes', 'copyView'].map(key => [key, 128, m => () => m[key](data)[5]]),
  ['read', 2500, m => () => m.read(user)],
  ['makeUser', 2500, m => () => m.makeUser(7).score],
]
let sink=0
console.log(JSON.stringify({node:process.version,platform:process.platform,arch:process.arch,cpu:os.cpus()[0].model}))
for (const [name, count, init] of cases) {
  const funcs = impls.map(init)
  for (const f of funcs) assert.equal(f(),funcs[0]())
  const samples = funcs.map(()=>[])
  for(let r=0;r<12;r++) for(let j=0;j<funcs.length;j++){
    const i=(r+j)%funcs.length
    const f=funcs[i]
    const start=process.hrtime.bigint()
    for(let k=0;k<count;k++) sink+=f()
    const elapsed=Number(process.hrtime.bigint()-start)/count
    if(r>=3) samples[i].push(elapsed)
  }
  const medianNs=samples.map(a=>Math.round([...a].sort((a,b)=>a-b)[4]))
  console.log(JSON.stringify({name,count,medianNs,samples}))
}
assert(Number.isFinite(sink))
