'use strict'
const assert = require('node:assert/strict')
const test = require('node:test')
const { createObserver, readStats } = require('./async-observe.cjs')
const stats = overrides => ({pending: 0, running: 0, waiting: 0, maxPending:4096, maxConcurrency:4096,
  maxInputBytes:0, admitted: 2n**56n, setupRejected: 0n, delivered: 2n**56n, failed:0n, ...overrides})
function harness() {
  let now = 0, callback, value = stats(), cancelled = false
  const records = []
  const addon = { $gonapi: { stats: () => { if (value === null) throw Error('secret') ; return value } } }
  const observation = createObserver(addon, {
    now: () => now, sink: record => records.push(record),
    schedule: tick => { callback = tick; return 7 }, cancel: id => { assert.equal(id, 7); cancelled = true },
  })
  return {
    observation, records, state: v => {value = v}, tick: ms => {now = ms; callback()},
    cancelled: () => cancelled,
  }
}
test('normal batches remain quiet; unresolved batch is captured at the correct offset', () => {
  const h = harness(), o = h.observation
  o.setRound(445); o.begin(100000)
  o.batchStarting(0,64); o.batchSubmitted(64); o.batchResolved(); o.batchValidated(64)
  o.batchStarting(64,64); o.batchSubmitted(64)
  h.state(stats({pending:1,running:1,admitted: 2n**56n+128n,delivered:2n**56n+127n}))
  h.tick(9999); assert.equal(h.records.length,0)
  h.tick(10000); assert.equal(h.records.length,2)
  const r=h.records.at(-1)
  assert.equal(r.round,445); assert.equal(r.batchOffset,64); assert.equal(r.batchSize,64)
  assert.equal(r.batchState,'awaiting'); assert.equal(r.submitted,128); assert.equal(r.validated,64)
  assert.equal(r.completedBatches,1)
  assert.deepEqual(r.phaseDelta,{admitted:'128',setupRejected:'0',delivered:'127',failed:'0'})
  assert.equal(r.snapshot.running,1); assert.equal(r.snapshot.pending,1)
  o.timeout('async','round'); assert.equal(h.records.at(-1).reason,'round-watchdog')
  o.end(); h.tick(30000); assert.equal(h.records.length,4); assert.ok(h.cancelled())
})
test('delivered all and pending zero is not mislabeled as successful JS resolution', () => {
  const h=harness(), o=h.observation
  o.begin(64); o.batchStarting(0,64); o.batchSubmitted(64)
  h.state(stats({admitted:2n**56n+64n,delivered:2n**56n+64n}))
  o.timeout('async','warmup')
  const r=h.records.at(-1)
  assert.equal(r.snapshot.pending,0)
  assert.equal(r.phaseDelta.delivered,'64')
  assert.equal(r.validated,0); assert.equal(r.batchState,'awaiting')
})
test('stats failures are isolated, no error message contents leak', () => {
  const h=harness(), o=h.observation
  h.state(null); o.begin(64); o.batchStarting(0,64); o.batchSubmitted(64)
  o.timeout('async','round')
  const r=h.records.at(-1); assert.equal(r.statsAvailable,false); assert.equal(r.phaseDelta,null)
  assert.ok(!JSON.stringify(h.records).includes('secret'))
  o.failure('lifecycle'); assert.equal(h.records.length,2)
})
test('snapshot rejects unexpected numeric fields but emits no caller-owned data', () => {
  const invalid={ $gonapi:{ stats:()=>stats({pending: NaN, callerData:'secret'}) } }
  assert.equal(readStats(invalid),null)
})
test('error during submission preserves previous validated count, never claims current batch admitted', () => {
  const h=harness(), o=h.observation
  o.begin(100); o.batchStarting(0,64); o.batchSubmitted(64); o.batchResolved(); o.batchValidated(64)
  o.batchStarting(64,36); o.failure('async')
  const r=h.records.at(-1)
  assert.equal(r.submitted,64); assert.equal(r.validated,64); assert.equal(r.batchState,'submitting')
})
