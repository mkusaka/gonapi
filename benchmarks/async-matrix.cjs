'use strict'
// Run each async engine in its own process, rotating process order. This
// retains the original per-process throughput and event-loop samples.
const assert = require('node:assert/strict')
const { spawnSync } = require('node:child_process')
const path = require('node:path')
const inputs = process.argv.slice(2)
const runs = Number(process.env.BENCHMARK_RUNS || 5)
assert(Number.isSafeInteger(runs) && runs > 0 && runs % 2 === 1)
assert(inputs.length > 1)
const labels = inputs.map(input => {
  const eq = input.indexOf('=')
  assert(eq > 0 && /^[a-z0-9-]+$/.test(input.slice(0, eq)))
  return input.slice(0, eq)
})
assert.equal(new Set(labels).size, labels.length)
const results = inputs.map(() => [])
let host
for (let round = 0; round < runs; round++) {
  for (let offset = 0; offset < inputs.length; offset++) {
    const i = (round + offset) % inputs.length
    const child = spawnSync(process.execPath, [path.join(__dirname, 'async.cjs'), inputs[i]],
      { encoding: 'utf8', timeout: 60_000, maxBuffer: 4 * 1024 * 1024 })
    assert.equal(child.status, 0, 'async benchmark failed: ' + labels[i])
    assert(!child.stderr, 'async benchmark emitted stderr: ' + labels[i])
    const [header, ...rows] = child.stdout.trim().split(/\r?\n/).map(JSON.parse)
    assert.equal(header.implementation, labels[i])
    delete header.implementation
    if (host) assert.deepEqual(header, host)
    else host = header
    const cases = rows.map(row => `${row.name}:${row.width}`)
    assert.deepEqual(cases, ['doubleAsync:1','doubleAsync:64','setImmediate:0','setImmediate:1','setImmediate:64'])
    results[i].push(rows)
  }
}
const median = values => values.toSorted((a,b) => a-b)[Math.floor(values.length/2)]
console.log(JSON.stringify({ ...host, runs, mode:'isolated-process' }))
for (let i = 0; i < labels.length; i++) {
  for (let j = 0; j < results[i][0].length; j++) {
    const rows = results[i].map(run => run[j])
    const {name,width} = rows[0]
    const keys = name === 'doubleAsync' ? ['medianNsPerCall'] : ['p50Ns','p95Ns','p99Ns','maxNs']
    const medians = Object.fromEntries(keys.map(key => [key,median(rows.map(row => row[key]))]))
    console.log(JSON.stringify({implementation:labels[i],name,width,medians,processSamples:rows}))
  }
}
