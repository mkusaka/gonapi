'use strict'
// Aggregate independent runs. Read JSON Lines from stdin and never echo paths.
const { readFileSync } = require('node:fs')
const assert = require('node:assert/strict')
const rows = readFileSync(0, 'utf8').trim().split(/\r?\n/).map(line => JSON.parse(line))
const cases = new Map()
const median = values => values.toSorted((a,b) => a-b)[Math.floor(values.length / 2)]
let host
let runs = 0
let seen = new Set()
for (const row of rows) {
  if (row.node) {
    if (host) assert.deepEqual(row, host)
    host = row
    runs++
    seen = new Set()
    continue
  }
  assert(host && row.name && !seen.has(row.name))
  seen.add(row.name)
  assert.equal(row.medianNs.length, 2)
  assert(row.medianNs.every(n => Number.isFinite(n) && n > 0))
  if (!cases.has(row.name)) cases.set(row.name, [])
  cases.get(row.name).push(row.medianNs)
}
assert(cases.size && runs % 2 === 1, 'use an odd number of complete runs')
console.log('Case | gonapi ns | napi-go ns | napi-go / gonapi')
console.log('--- | ---: | ---: | ---:')
for (const [name, samples] of cases) {
  assert.equal(samples.length, runs)
  const a = median(samples.map(pair => pair[0]))
  const b = median(samples.map(pair => pair[1]))
  console.log([name, a, b, (b/a).toFixed(2)].join(' | '))
}
