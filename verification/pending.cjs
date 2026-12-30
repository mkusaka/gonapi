'use strict'

// Compare ordinary Worker teardown with termination while promises are pending.
// Keep a single process alive across phases to expose accumulated allocations.
const assert = require('node:assert/strict')
const { once } = require('node:events')
const { readFileSync } = require('node:fs')
const { setTimeout: delay } = require('node:timers/promises')
const { isMainThread, parentPort, Worker, workerData } = require('node:worker_threads')
const addon = require('../dist')

if (isMainThread) {
  main().catch(error => {
    console.error(error.message)
    process.exit(1)
  })
} else {
  // Keep controls alive even when no native request is in flight.
  parentPort.on('message', () => {})
  for (let i = 0; i < workerData; i++) addon.wait(60000).catch(() => {})
  parentPort.postMessage('ready')
}

async function terminate(count) {
  const worker = new Worker(__filename, { workerData: count })
  try {
    const [ready] = await once(worker, 'message', { signal: AbortSignal.timeout(30000) })
    assert.equal(ready, 'ready')
  } finally {
    await worker.terminate()
  }
}

function heapKiB() {
  // Linux heap mapping only. Excludes other allocator arenas and the Go heap.
  if (process.platform !== 'linux') return null
  try {
    const mappings = readFileSync('/proc/self/smaps', 'utf8')
    const heap = mappings.split('[heap]')[1]?.split('VmFlags')[0]
    const rss = heap?.match(/Rss:\s*(\d+)/)
    return rss ? Number(rss[1]) : null
  } catch {
    return null
  }
}

async function sample(phase, pending, workers) {
  for (let i = 0; i < workers; i++) await terminate(pending)
  await delay(150)
  global.gc()
  const { rss, heapUsed } = process.memoryUsage()
  console.log(JSON.stringify({ phase, pending, workers, rss, heapUsed, heapKiB: heapKiB() }))
}

async function main() {
  assert(global.gc, 'run with node --expose-gc')
  const pending = 2048
  for (let i = 0; i < 3; i++) await sample('warmup', pending, 8)
  for (const n of [0, pending, 0, pending]) {
    for (let i = 0; i < 4; i++) await sample(n ? 'pending' : 'control', n, 24)
  }
  assert.equal(await addon.doubleAsync(21), 42)
}
