'use strict'

// Fast diagnostic logic checks; the native lifecycle fixture is built and
// tested separately by lifecycle_probe.py.
const assert = require('node:assert/strict')
const test = require('node:test')
const { waitForBaseline } = require('./lifecycle_probe.cjs')

const baseline = { probeCBlocks: 2, probeReferences: 3, probeHandles: 1, probeJobs: 0, probeInstances: 0 }

test('a successful poll returns the exact matching snapshot', async () => {
  const matching = { ...baseline }
  const snapshots = [{ ...baseline, probeCBlocks: 3 }, matching]
  const result = await waitForBaseline(() => snapshots.shift(), baseline, 'failed to drain', 1000)
  assert.strictEqual(result, matching)
  assert.equal(snapshots.length, 0)
})

test('a nonmatching final snapshot fails instead of reporting success', async () => {
  for (const key of Object.keys(baseline)) {
    const snapshot = { ...baseline, [key]: baseline[key] + 1 }
    await assert.rejects(waitForBaseline(() => snapshot, baseline, 'failed to drain', 0), /failed to drain/)
  }
})
