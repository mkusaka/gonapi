'use strict'
// Run the identical synchronous workload with one native runtime per
// process. Rotate process order, then join the measurements by case name.
const assert = require('node:assert/strict')
const { spawnSync } = require('node:child_process')
const path = require('node:path')
const args = process.argv.slice(2)
const runs = Number(process.env.BENCHMARK_RUNS || 5)
assert(Number.isSafeInteger(runs) && runs > 0 && runs % 2 === 1)
assert(args.length > 1, 'pass at least two LABEL=ADDON arguments')
const labels = args.map(arg => {
  const eq = arg.indexOf('=')
  assert(eq > 0 && /^[a-z0-9-]+$/.test(arg.slice(0, eq)))
  return arg.slice(0, eq)
})
assert.equal(new Set(labels).size, labels.length)
let host
for (let round = 0; round < runs; round++) {
  const results = []
  for (let offset = 0; offset < args.length; offset++) {
    const i = (round + offset) % args.length
    const child = spawnSync(process.execPath,
      [path.join(__dirname, 'run.cjs'), '--only', args[i]],
      { encoding: 'utf8', timeout: 300_000, maxBuffer: 4 * 1024 * 1024 })
    assert.equal(child.status, 0, 'isolated benchmark failed: ' + labels[i])
    assert(!child.stderr, 'isolated benchmark emitted stderr: ' + labels[i])
    const [header, ...rows] = child.stdout.trim().split(/\r?\n/).map(JSON.parse)
    assert.deepEqual(header.implementations, [labels[i]])
    delete header.implementations
    if (host) assert.deepEqual(header, host)
    else host = header
    results[i] = rows
  }
  console.log(JSON.stringify({ ...host, implementations: labels, mode: 'isolated-process' }))
  for (let row = 0; row < results[0].length; row++) {
    const first = results[0][row]
    const others = results.map(result => {
      assert.equal(result.length, results[0].length)
      const entry = result[row]
      assert.equal(entry.name, first.name)
      assert.equal(entry.count, first.count)
      assert.equal(entry.medianNs.length, 1)
      return entry
    })
    console.log(JSON.stringify({ name: first.name, count: first.count,
      medianNs: others.map(entry => entry.medianNs[0]), samples: others.map(entry => entry.samples[0]) }))
  }
}
