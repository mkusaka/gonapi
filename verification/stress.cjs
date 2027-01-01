'use strict'

const assert = require('node:assert/strict')
const { performance } = require('node:perf_hooks')
const { isMainThread, Worker, parentPort, workerData } = require('node:worker_threads')
const addon = require('../dist')
let phase = 'startup'

if (!isMainThread) {
  // Longer than the round watchdog. A busy parent cannot accidentally
  // turn pending-work teardown into an ordinary Worker exit.
  const mark = () => Atomics.add(workerData, 0, 1)
  for (let i = 0; i < 8; i++) addon.wait(300_000).then(mark, mark)
  const counter = new addon.Counter()
  const alias = addon.counterAlias(counter)
  alias.delay(300_000).then(mark, mark)
  counter.dispose()
  alias.dispose()
  parentPort.postMessage('pending')
} else {
  run().catch(error => {
    console.error(error.message)
    process.exit(1)
  })
}

async function terminatePending() {
  const settled = new Int32Array(new SharedArrayBuffer(4))
  const worker = new Worker(__filename, { workerData: settled })
  let timer, failure, status
  try {
    const ready = await new Promise((resolve, reject) => {
      timer = setTimeout(() => reject(Error('Worker startup timed out')), 30_000)
      worker.once('message', resolve)
      worker.once('error', error => {
        failure = error
        reject(error)
      })
      worker.once('exit', code => {
        status = code
        reject(Error('Worker exited before readiness with status ' + code))
      })
    })
    assert.equal(ready, 'pending')
  } catch (error) {
    // Preserve the original failure if the Worker was already gone.
    await worker.terminate().catch(() => {})
    throw error
  } finally {
    clearTimeout(timer)
  }
  const code = await worker.terminate()
  if (failure) throw failure
  assert.equal(code, 1, 'Worker exited before termination with status ' + status)
  assert.equal(Atomics.load(settled, 0), 0, 'Work settled before termination')
}

async function exercise(syncCount, promiseCount, workerCount) {
  const stages = {}
  const start = performance.now()
  phase = 'sync'
  for (let i = 0; i < syncCount; i++) {
    if (addon.add(i, 1) !== i + 1) throw Error('sync result mismatch')
  }
  stages.syncMs = Math.round(performance.now() - start)
  phase = 'async'
  const asyncStart = performance.now()
  const limit = 64
  for (let start = 0; start < promiseCount; start += limit) {
    const batch = Array.from({ length: Math.min(limit, promiseCount - start) },
      (_, i) => addon.doubleAsync(start + i))
    const results = await Promise.all(batch)
    for (const [i, value] of results.entries()) {
      if (value !== 2 * (start + i)) throw Error('async result mismatch')
    }
  }

  stages.asyncMs = Math.round(performance.now() - asyncStart)
  phase = 'lifecycle'
  const lifecycleStart = performance.now()
  const counter = new addon.Counter()
  assert.equal(counter.increment(), 1)
  const alias = addon.counterAlias(counter)
  counter.dispose()
  assert.equal(alias.increment(), 2)
  alias.dispose()
  assert.equal(addon.counterAlias(null), null)
  assert.equal(addon.readMany(addon.makeMany(100)), 9600)
  const buf = Buffer.alloc(65536, 42)
  assert.deepEqual(addon.copyBytes(buf), buf)
  const controller = new AbortController()
  const rejected = assert.rejects(addon.wait(1000, { signal: controller.signal }))
  controller.abort()
  await rejected
  stages.lifecycleMs = Math.round(performance.now() - lifecycleStart)
  phase = 'workers'
  const workerStart = performance.now()
  for (let i = 0; i < workerCount; i += 4) {
    await Promise.all(Array.from({ length: Math.min(4, workerCount - i) }, terminatePending))
  }
  assert.equal(await addon.doubleAsync(21), 42)
  stages.workerMs = Math.round(performance.now() - workerStart)
  return stages
}

async function run() {
  assert(global.gc, 'run with node --expose-gc')
  const full = process.argv.includes('--full')
  const seconds = Number(process.env.SOAK_SECONDS ?? 0)
  const maxGrowth = Number(process.env.MAX_RSS_GROWTH_MIB ?? 256)
  assert(Number.isSafeInteger(seconds) && seconds >= 0)
  assert(Number.isSafeInteger(maxGrowth) && maxGrowth > 0)
  const sizes = full ? [1000000, 100000, 100] : [10000, 1000, 1]
  const started = performance.now()
  const warmupTimer = setTimeout(() => {
    console.error('warmup timeout: ' + phase)
    process.exit(1)
  }, 120000)
  await exercise(10000, 1000, 2)
  clearTimeout(warmupTimer)
  global.gc()
  const initial = process.memoryUsage()
  console.log(JSON.stringify({ warmup: initial }))
  let round = 0
  let elapsedMs
  do {
    // A referenced timer also detects unresolved promises after all other handles close.
    const watchdog = setTimeout(() => {
      console.error('round timeout: ' + phase)
      process.exit(1)
    }, 120000)
    const stages = await exercise(...sizes)
    clearTimeout(watchdog)
    global.gc()
    const memory = process.memoryUsage()
    const growthMiB = (memory.rss - initial.rss) / 1048576
    // Gate completion on the reported sample. Time spent writing the log
    // must not satisfy a duration that the final sample has yet to reach.
    elapsedMs = Math.floor(performance.now() - started)
    console.log(JSON.stringify({
      round: ++round, elapsedMs,
      sync: round * sizes[0], async: round * sizes[1], workers: round * sizes[2],
      growthMiB, ...memory, stages
    }))
    assert(growthMiB <= maxGrowth, 'RSS growth exceeded configured budget')
  } while (round < (full ? 10 : 2) || elapsedMs < seconds * 1000)
}
