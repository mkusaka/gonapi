'use strict'

// Run against the separately instrumented binary, never the qualification
// package. Counters are process-wide for this loaded copy of the addon.
const assert = require('node:assert/strict')
const { once } = require('node:events')
const { setTimeout: sleep } = require('node:timers/promises')
const { performance } = require('node:perf_hooks')
const { Worker, isMainThread, parentPort, workerData } = require('node:worker_threads')
const keys = ['probeCBlocks', 'probeReferences', 'probeHandles', 'probeJobs', 'probeInstances']
const snap = addon => {
  const stats = addon.$gonapi.stats()
  return Object.fromEntries(keys.map(key => {
    assert.equal(typeof stats[key], 'bigint', 'expected instrumented ' + key)
    assert(stats[key] >= 0n && stats[key] <= BigInt(Number.MAX_SAFE_INTEGER),
      'counter out of range: ' + key)
    return [key, Number(stats[key])]
  }))
}

// Read one snapshot per poll. Return the exact matching snapshot rather than
// taking a second, potentially inconsistent measurement just for output.
async function waitForBaseline(read, baseline, message, timeoutMs = 30000) {
  const deadline = performance.now() + timeoutMs
  let after = read()
  while (keys.some(k => after[k] !== baseline[k]) && performance.now() < deadline) {
    await sleep(10)
    after = read()
  }
  assert.deepEqual(after, baseline, message)
  return after
}

function startWorker(addon) {
  const mark = () => Atomics.add(workerData.settled, 0, 1)
  for (let n = 0; n < 8; n++) addon.wait(300000).then(mark, mark)
  const counter = new addon.Counter()
  const alias = addon.counterAlias(counter)
  alias.delay(300000).then(mark, mark)
  if (workerData.dispose) { alias.dispose(); counter.dispose() }
  // In the other mode leave both wrappers strongly reachable up to teardown,
  // so their finalizers run during isolate shutdown, not incidental V8 GC.
  globalThis.pinnedForTeardown = [alias, counter]
  parentPort.postMessage('ready')
}

async function main(addon) {
  const total = Number(process.argv[3])
  assert(Number.isSafeInteger(total) && total > 0)
  const baseline = snap(addon)
  assert.equal(baseline.probeJobs, 0)
  assert.equal(baseline.probeInstances, 0)
  let live
  for (let n = 0; n < total; n++) {
    const settled = new Int32Array(new SharedArrayBuffer(4))
    const worker = new Worker(__filename, { workerData: {
      path: process.argv[2], settled, dispose: n % 2 === 0
    } })
    let exit
    try {
      const [ready] = await once(worker, 'message', { signal: AbortSignal.timeout(30000) })
      assert.equal(ready, 'ready')
      live = snap(addon)
      for (const key of keys) assert(live[key] > baseline[key], key + ' positive control')
      assert.equal(live.probeJobs - baseline.probeJobs, 9)
      assert.equal(live.probeInstances - baseline.probeInstances, 1)
    } finally {
      exit = await worker.terminate()
    }
    assert.equal(exit, 1)
    assert.equal(Atomics.load(settled, 0), 0)
    await waitForBaseline(() => snap(addon), baseline,
      'outstanding resources after Worker ' + (n + 1))
  }
  // A stuck final Promise might leave the native dispatcher referenced, so
  // make the timeout a hard failure instead of leaving the process running.
  const timer = setTimeout(() => {
    console.error('native lifecycle final async call timed out')
    process.exit(1)
  }, 30000)
  try {
    assert.equal(await addon.doubleAsync(21), 42)
  } finally {
    clearTimeout(timer)
  }
  const final = await waitForBaseline(() => snap(addon), baseline,
    'outstanding resources after final async call')
  console.log(JSON.stringify({ diagnostic: 'native-lifecycle', workers: total, baseline,
    lastOccupied: live, final, pendingPromisesPerWorker: 9 }))
}

if (require.main === module) {
  const addon = require(isMainThread ? process.argv[2] : workerData.path)
  if (isMainThread) main(addon).catch(e => { console.error(e); process.exit(1) })
  else startWorker(addon)
}
module.exports = { waitForBaseline }
