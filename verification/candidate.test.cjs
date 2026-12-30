'use strict'

const { test } = require('node:test')
const assert = require('node:assert/strict')
const { inspect } = require('./candidate.cjs')

// Synthetic fixtures exercise the reader. They are not evidence of a soak run.
function samples(rounds = 10) {
  const warmup = { rss: 10485760, heapTotal: 128, heapUsed: 64, external: 32, arrayBuffers: 16 }
  return [{ warmup }, ...Array.from({ length: rounds }, (_, i) => {
    const n = i + 1
    return {
      ...warmup, round: n, elapsedMs: 100000 * n, sync: 1000000 * n,
      async: 100000 * n, workers: 100 * n, growthMiB: 0
    }
  })]
}

const encode = rows => Buffer.from(rows.map(row => JSON.stringify(row)).join('\n') + '\n')

test('requires one day by default, identifies the shorter profile explicitly', () => {
  const data = encode(samples())
  assert.throws(() => inspect(data), /less than 24/)
  const summary = inspect(data, true)
  assert.equal(summary.profile, 'counts-and-memory')
  assert.equal(summary.workers, 1000)
  assert.equal(summary.sync, 10000000)
  assert.equal(summary.async, 1000000)
  assert.throws(() => inspect(encode(samples(9)), true), /ten full rounds/)
})

test('accepts exactly 24 hours and tracks transient RSS peaks', () => {
  const rows = samples(864)
  rows[2].growthMiB = 256
  rows[2].rss += 256 * 1048576
  const summary = inspect(encode(rows))
  assert.equal(summary.profile, '24h')
  assert.equal(summary.elapsedMs, 86400000)
  assert.equal(summary.peakGrowthMiB, 256)
  assert.equal(summary.finalGrowthMiB, 0)
  assert.match(summary.sha256, /^[a-f0-9]{64}$/)
  rows[2].rss++
  rows[2].growthMiB += 1 / 1048576
  assert.throws(() => inspect(encode(rows)), /RSS budget/)
})

test('rejects gaps, restarts, edited counters and inconsistent memory', () => {
  for (const patch of [
    { round: 2 }, { elapsedMs: 200000 }, { elapsedMs: 320001 }, { workers: 299 },
    { sync: 1 }, { async: 0 }, { rss: 0 }, { heapUsed: 500 }, { growthMiB: 1 },
    { external: null }, { arrayBuffers: -1 }, { warmup: {} }
  ]) {
    const rows = samples()
    Object.assign(rows[3], patch)
    assert.throws(() => inspect(encode(rows), true), /line 4/)
  }
  assert.throws(() => inspect(encode([...samples(), ...samples()]), true), /consecutive/)
})

test('rejects missing warmup and malformed or blank lines without echoing input', () => {
  assert.throws(() => inspect(encode(samples().slice(1)), true), /expected initial warmup/)
  for (const extra of ['malformed', '\n', 'null', '[]']) {
    assert.throws(() => inspect(encode(samples()) + extra, true), {
      message: 'line 12: expected one JSON object'
    })
  }
})
