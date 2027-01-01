'use strict'
// Aggregate independent runs. Read JSON Lines from stdin and never echo paths.
const { readFileSync } = require('node:fs')
const assert = require('node:assert/strict')
const rows = readFileSync(0, 'utf8').trim().split(/\r?\n/).map(line => JSON.parse(line))
const cases = new Map()
const median = values => values.toSorted((a,b) => a-b)[Math.floor(values.length / 2)]
let host
let labels
let runs = 0
let seen = new Set()
for (const row of rows) {
  if (row.node) {
    if (host) assert.deepEqual(row, host)
    host = row
    labels = row.implementations ?? ['gonapi', 'napi-go']
    assert(labels.length > 0 && new Set(labels).size === labels.length)
    runs++
    seen = new Set()
    continue
  }
  assert(host && row.name && !seen.has(row.name))
  seen.add(row.name)
  assert.equal(row.medianNs.length, labels.length)
  assert(row.medianNs.every(n => Number.isFinite(n) && n > 0))
  if (!cases.has(row.name)) cases.set(row.name, [])
  cases.get(row.name).push(row.medianNs)
}
assert(cases.size && runs % 2 === 1, 'use an odd number of complete runs')
const heading = ['Case', ...labels.map(label => label + ' ns'), ...labels.slice(1).map(label => label + ' / ' + labels[0])]
console.log(heading.join(' | '))
console.log(['---', ...heading.slice(1).map(() => '---:')].join(' | '))
for (const [name, samples] of cases) {
  assert.equal(samples.length, runs)
  const times = labels.map((_, index) => median(samples.map(pair => pair[index])))
  console.log([name, ...times, ...times.slice(1).map(time => (time / times[0]).toFixed(2))].join(' | '))
}
