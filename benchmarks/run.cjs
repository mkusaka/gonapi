// Interleave equivalent APIs. Pass each foreign addon as LABEL=FILE.
// A single unlabeled file remains the napi-go baseline for existing CI.
const assert = require('node:assert/strict')
const path = require('node:path')
const os = require('node:os')
const args = process.argv.slice(2)
const only = args[0] === '--only'
if (only) args.shift()
assert(!only || args.length === 1, '--only requires one LABEL=FILE argument')
const implementations = only ? [] : ['gonapi']
const impls = only ? [] : [require(path.resolve(process.env.GONAPI_ADDON || path.join(__dirname, '../dist')))]
for (const arg of args) {
  const separator = arg.indexOf('=')
  const label = separator === -1 ? 'napi-go' : arg.slice(0, separator)
  const file = separator === -1 ? arg : arg.slice(separator + 1)
  assert(/^[a-z0-9-]+$/.test(label) && !implementations.includes(label), 'use unique lowercase implementation labels')
  implementations.push(label)
  impls.push(require(path.resolve(file)))
}
const user = {id: 7, age: 31, score: 9.5, active: true, name: 'Alice'}
const data = Buffer.alloc(65536, 90)
// Include empty values and exact integer/Unicode semantics before timing.
// Ownership requires the JS input and output to be independent in both directions.
for (const m of impls) {
  assert.deepEqual(m.makeUser(7), user)
  assert.equal(m.read(user), 53.5)
  assert.equal(m.add(17, 25), 42)
  assert.equal(m.echo(''), '')
  for (const key of ['copyBytes', 'copyView']) {
    assert.deepEqual(m[key](Buffer.alloc(0)), Buffer.alloc(0))
    const output = m[key](data)
    assert.deepEqual(output, data)
    output[0] = 1
    assert.equal(data[0], 90)
    data[1] = 91
    assert.equal(output[1], 90)
    data[1] = 90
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
// The original nine cases remain usable with older benchmark add-ons.
// If all participants provide the bulk fixtures, measure identical full
// data conversions and an owned-buffer transform as well.
if (impls.every(m => ['readMany','makeMany','xorBytes'].every(key => typeof m[key] === 'function'))) {
  for (const size of [64, 1024]) {
    const users = Array.from({length:size}, (_, id) => ({...user, id}))
    const expected = users.reduce((sum, u) => sum + u.id + u.age + u.score + u.name.length + 1, 0)
    for (const m of impls) {
      assert.equal(m.readMany(users), expected)
      assert.deepEqual(m.makeMany(size), users)
    }
    cases.push(['readMany'+size, Math.max(16, Math.floor(8192/size)), m => () => m.readMany(users)])
    cases.push(['makeMany'+size, Math.max(16, Math.floor(8192/size)), m => () => m.makeMany(size).length])
  }
  for (const size of [65536, 1048576]) {
    const input = Buffer.alloc(size, 90)
    const expected = Buffer.alloc(size, 0)
    for (const m of impls) {
      assert.deepEqual(m.xorBytes(input), expected)
      assert.equal(input[0], 90)
      assert.equal(input.at(-1), 90)
    }
    cases.push(['xor'+size, Math.max(8, Math.floor(1048576/size)), m => () => m.xorBytes(input)[0]])
  }
}
if (impls.every(m => typeof m.xorInPlace === 'function')) {
  for (const size of [65536, 1048576]) {
    for (const m of impls) {
      const input = Buffer.alloc(size, 90)
      m.xorInPlace(input)
      assert.deepEqual(input,Buffer.alloc(size))
      m.xorInPlace(input)
      assert.deepEqual(input,Buffer.alloc(size,90))
    }
    // Each participant owns an otherwise identical mutable input.
    cases.push(['xorInPlace'+size, Math.max(8, Math.floor(1048576/size)), m => {
      const input = Buffer.alloc(size,90)
      return () => { m.xorInPlace(input); return input[0] }
    }])
  }
}
let sink=0
console.log(JSON.stringify({node:process.version,platform:process.platform,arch:process.arch,cpu:os.cpus()[0].model,implementations}))
for (const [name, count, init] of cases) {
  const funcs = impls.map(init)
  const initial = funcs.map(f => f())
  for (const value of initial) assert.equal(value, initial[0])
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
