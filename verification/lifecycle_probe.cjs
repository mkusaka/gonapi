'use strict'

// Run against the separately instrumented binary, never the qualification
// package. Counters are process-wide for this loaded copy of the addon.
const assert = require('node:assert/strict')
const { once } = require('node:events')
const { setTimeout: sleep } = require('node:timers/promises')
const { performance } = require('node:perf_hooks')
const { Worker, isMainThread, parentPort, workerData } = require('node:worker_threads')
const addon = require(isMainThread ? process.argv[2] : workerData.path)
const keys = ['probeCBlocks', 'probeReferences', 'probeHandles', 'probeJobs', 'probeInstances']
const snap = () => {
  const stats = addon.$gonapi.stats()
  return Object.fromEntries(keys.map(key => {
    assert.equal(typeof stats[key], 'bigint', 'expected instrumented ' + key)
    return [key, Number(stats[key])]
  }))
}

if (isMainThread) {
  main().catch(e => { console.error(e); process.exitCode = 1 })
} else {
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

async function main() {
  const total = Number(process.argv[3])
  assert(Number.isSafeInteger(total) && total > 0)
  const baseline = snap()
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
      live = snap()
      for (const key of keys) assert(live[key] > baseline[key], key + ' positive control')
      assert.equal(live.probeJobs - baseline.probeJobs, 9)
      assert.equal(live.probeInstances - baseline.probeInstances, 1)
    } finally {
      exit = await worker.terminate()
    }
    assert.equal(exit, 1)
    assert.equal(Atomics.load(settled, 0), 0)
    const deadline = performance.now() + 30000
    let after = snap()
    while (keys.some(k => after[k] !== baseline[k]) && performance.now() < deadline) {
      await sleep(10)
      after = snap()
    }
    assert.deepEqual(after, baseline, 'outstanding resources after Worker ' + (n + 1))
  }
  assert.equal(await addon.doubleAsync(21), 42)
  console.log(JSON.stringify({ diagnostic: 'native-lifecycle', workers: total, baseline,
    lastOccupied: live, final: snap(), pendingPromisesPerWorker: 9 }))
}
