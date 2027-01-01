'use strict'

// Diagnostic comparisons only; do not substitute these workloads for the
// original uninterrupted qualification fixture.
const assert = require('node:assert/strict')
const { performance } = require('node:perf_hooks')
const { readFileSync } = require('node:fs')
const { resolve } = require('node:path')
const { availableParallelism } = require('node:os')
const { getHeapStatistics } = require('node:v8')
const { parseArgs } = require('node:util')
const { setTimeout: sleep } = require('node:timers/promises')
const { isMainThread, Worker, parentPort, workerData } = require('node:worker_threads')

const modes = new Set([
  'async-only', 'main-only', 'bare', 'pure-js', 'require-only',
  'sync-cgo', 'class-only', 'class-alias', 'settled', 'pending-waits', 'pending-class',
  'pending-mixed', 'full'
])
const nativeWorkerModes = new Set([
  'require-only', 'sync-cgo', 'class-only', 'class-alias', 'settled', 'pending-waits',
  'pending-class', 'pending-mixed'
])
let phase = 'startup'

function emit(value) {
  console.log(JSON.stringify(value))
}

function safeCode(error) {
  const value = String(error?.code || error?.name || 'Error')
  return /^[A-Za-z0-9_-]{1,64}$/.test(value) ? value : 'Error'
}

function fail(error) {
  console.error(JSON.stringify({ event: 'failure', phase, code: safeCode(error) }))
  process.exitCode = 1
}

function options() {
  const { values } = parseArgs({ options: {
    mode: { type: 'string', default: 'pending-mixed' },
    profile: { type: 'string', default: 'short' },
    addon: { type: 'string' },
    rounds: { type: 'string' },
    'worker-count': { type: 'string', default: '100' },
    group: { type: 'string', default: '4' },
    requests: { type: 'string', default: '9' },
    'async-count': { type: 'string', default: '100000' },
    'sync-count': { type: 'string', default: '1000000' },
    batch: { type: 'string', default: '64' },
    'wait-ms': { type: 'string', default: '300000' },
    'startup-ms': { type: 'string', default: '30000' },
    'watchdog-ms': { type: 'string', default: '120000' },
    'settle-ms': { type: 'string', default: '0' },
    'max-growth-mib': { type: 'string', default: '256' },
    'parent-addon': { type: 'boolean', default: false },
    'cleanup-listeners': { type: 'boolean', default: false },
    smaps: { type: 'boolean', default: false },
    help: { type: 'boolean', default: false }
  } })
  if (values.help) {
    console.log('node --expose-gc retention.cjs --mode MODE [--addon DIST] [--profile short|long]')
    console.log([...modes].join(' | '))
    console.log('short: 20 rounds; long: 100 rounds; override --rounds N; default 100 Workers/round in groups of 4')
    console.log('Options: --requests N --async-count N --sync-count N --batch N --worker-count N --group N')
    console.log('         --wait-ms N --startup-ms N --watchdog-ms N --settle-ms N --max-growth-mib N')
    console.log('         --parent-addon --cleanup-listeners --smaps')
    return null
  }
  assert(modes.has(values.mode), 'invalid mode')
  assert(values.profile === 'short' || values.profile === 'long', 'invalid profile')
  const integer = (name, lo, hi, fallback) => {
    const value = values[name] ?? fallback
    assert(typeof value === 'string' && /^\d+$/.test(value), 'invalid numeric option')
    const n = Number(value)
    assert(Number.isSafeInteger(n) && n >= lo && n <= hi, 'numeric option out of range')
    return n
  }
  const mode = values.mode
  const workerMode = mode === 'full' ? 'pending-mixed' : mode
  const workerOnly = mode !== 'async-only' && mode !== 'main-only'
  const nativeWorker = nativeWorkerModes.has(workerMode)
  const mainAddon = nativeWorker || mode === 'async-only' || mode === 'main-only' ||
    mode === 'full' || values['parent-addon']
  assert(!mainAddon || values.addon, 'native modes require --addon')
  return {
    mode, workerMode, workerOnly, mainAddon,
    profile: values.profile,
    addonPath: values.addon ? resolve(values.addon) : undefined,
    rounds: integer('rounds', 1, 100000, values.profile === 'short' ? '20' : '100'),
    workers: integer('worker-count', 1, 100000),
    group: integer('group', 1, 64),
    requests: integer('requests', 1, 4096),
    asyncCount: integer('async-count', 1, 100000000),
    syncCount: integer('sync-count', 1, 100000000),
    batch: integer('batch', 1, 4096),
    waitMs: integer('wait-ms', 1, 2147483647),
    startupMs: integer('startup-ms', 1, 2147483647),
    watchdogMs: integer('watchdog-ms', 1, 2147483647),
    settleMs: integer('settle-ms', 0, 60000),
    maxGrowthMiB: integer('max-growth-mib', 1, 1048576),
    cleanupListeners: values['cleanup-listeners'],
    smaps: values.smaps
  }
}

function envNumber(key) {
  const value = (process.env[key] || '').trim()
  return /^\d{1,9}$/.test(value) ? Number(value) : null
}

function memory(smaps) {
  const value = process.memoryUsage()
  if (!smaps || process.platform !== 'linux') return value
  try {
    const text = readFileSync('/proc/self/smaps_rollup', 'utf8')
    const fields = ['Rss', 'Pss', 'Pss_Anon', 'Pss_File', 'Pss_Shmem', 'Anonymous', 'Private_Clean', 'Private_Dirty', 'Shared_Clean', 'Shared_Dirty', 'LazyFree', 'AnonHugePages', 'Swap']
    const smapsKiB = {}
    for (const field of fields) {
      const match = text.match(new RegExp('^' + field + ':\\s*(\\d+)\\s+kB$', 'm'))
      if (match) smapsKiB[field] = Number(match[1])
    }
    value.smapsKiB = smapsKiB
  } catch {
    value.smapsKiB = null
  }
  try {
    const text = readFileSync('/proc/self/status', 'utf8')
    const status = {}
    for (const field of ['VmRSS', 'RssAnon', 'RssFile', 'RssShmem', 'VmData', 'VmSize', 'VmSwap', 'Threads']) {
      const match = text.match(new RegExp('^' + field + ':\\s*(\\d+)(?:\\s+kB)?$', 'm'))
      if (match) status[field] = Number(match[1])
    }
    value.status = status
  } catch {
    value.status = null
  }
  const v8 = getHeapStatistics()
  value.v8 = Object.fromEntries([
    'total_heap_size', 'used_heap_size', 'total_physical_size', 'malloced_memory',
    'number_of_native_contexts', 'number_of_detached_contexts', 'used_global_handles_size'
  ].map(key => [key, v8[key]]))
  return value
}

async function workerMain(data) {
  const { mode, requests, waitMs, addonPath, marker } = data
  const settled = new Int32Array(marker)
  const mark = () => Atomics.add(settled, 0, 1)
  const addon = nativeWorkerModes.has(mode) ? require(addonPath) : null
  // Controls without pending native work must stay alive so the parent
  // terminates them, rather than measuring ordinary process completion.
  const keepAlive = () => parentPort.on('message', () => {})
  const waits = count => {
    for (let i = 0; i < count; i++) addon.wait(waitMs).then(mark, mark)
  }
  const classWaits = count => {
    for (let i = 0; i < count; i++) {
      // Use distinct native instances to avoid intentional busy errors.
      const counter = new addon.Counter()
      const alias = addon.counterAlias(counter)
      alias.delay(waitMs).then(mark, mark)
      counter.dispose()
      alias.dispose()
    }
  }
  switch (mode) {
    case 'bare':
    case 'require-only':
      keepAlive()
      break
    case 'pure-js':
      for (let i = 0; i < requests; i++) new Promise(resolve => setTimeout(resolve, waitMs)).then(mark, mark)
      break
    case 'sync-cgo':
      for (let i = 0; i < requests; i++) assert.equal(addon.add(i, 1), i + 1)
      keepAlive()
      break
    case 'class-only':
    case 'class-alias':
      for (let i = 0; i < requests; i++) {
        const counter = new addon.Counter()
        if (mode === 'class-alias') addon.counterAlias(counter).dispose()
        counter.dispose()
      }
      keepAlive()
      break
    case 'settled':
      await Promise.all(Array.from({ length: requests }, (_, i) => addon.doubleAsync(i).then(value => {
        assert.equal(value, 2 * i)
        mark()
      })))
      keepAlive()
      break
    case 'pending-waits':
      waits(requests)
      break
    case 'pending-class':
      classWaits(requests)
      break
    case 'pending-mixed':
      waits(requests - 1)
      classWaits(1)
      break
    default:
      throw Error('invalid worker mode')
  }
  // Use the same readiness, parent-side SharedArrayBuffer assertion and
  // Worker termination contract as the qualification fixture.
  parentPort.postMessage('pending')
}

async function terminate(config) {
  const marker = new SharedArrayBuffer(4)
  const settled = new Int32Array(marker)
  const worker = new Worker(__filename, { workerData: {
    mode: config.workerMode, requests: config.requests, waitMs: config.waitMs,
    addonPath: nativeWorkerModes.has(config.workerMode) ? config.addonPath : undefined, marker
  } })
  let timer, failure, status
  try {
    const ready = await new Promise((resolve, reject) => {
      timer = setTimeout(() => reject(Error('Worker startup timed out')), config.startupMs)
      worker.once('message', resolve)
      worker.once('error', error => { failure = error; reject(error) })
      worker.once('exit', code => {
        status = code
        reject(Error('Worker exited before readiness'))
      })
    })
    assert.equal(ready, 'pending', 'Worker failed before readiness')
  } catch (error) {
    await worker.terminate().catch(() => {})
    throw error
  } finally {
    clearTimeout(timer)
  }
  const code = await worker.terminate()
  if (failure) throw failure
  assert.equal(code, 1, 'Worker exited before termination with status ' + status)
  assert.equal(Atomics.load(settled, 0), config.workerMode === 'settled' ? config.requests : 0,
    'unexpected number of settled requests before termination')
  if (config.cleanupListeners) worker.removeAllListeners()
}

async function terminateMany(config, count) {
  for (let i = 0; i < count; i += config.group) {
    await Promise.all(Array.from({ length: Math.min(config.group, count - i) }, () => terminate(config)))
  }
}

async function mainAsync(addon, count, batchSize) {
  for (let start = 0; start < count; start += batchSize) {
    const batch = Array.from({ length: Math.min(batchSize, count - start) },
      (_, i) => addon.doubleAsync(start + i))
    const results = await Promise.all(batch)
    for (const [i, value] of results.entries()) {
      if (value !== 2 * (start + i)) throw Error('async result mismatch')
    }
  }
}

function mainSync(addon, count) {
  for (let i = 0; i < count; i++) {
    if (addon.add(i, 1) !== i + 1) throw Error('sync result mismatch')
  }
}

async function lifecycle(addon) {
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
}

async function exercise(config, addon, warmup) {
  const stages = {}
  const totals = { sync: 0, async: 0, workers: 0, lifecycle: 0,
    workerSync: 0, workerAsync: 0, workerJSAsync: 0, workerClassConstructors: 0, workerClassAliases: 0, postWorkerAsync: 0 }
  const mainFull = config.mode === 'main-only' || config.mode === 'full'
  const hasAsync = mainFull || config.mode === 'async-only'
  if (mainFull) {
    phase = 'sync'
    const start = performance.now()
    totals.sync = warmup ? 10000 : config.syncCount
    mainSync(addon, totals.sync)
    stages.syncMs = Math.round(performance.now() - start)
  }
  if (hasAsync) {
    phase = 'async'
    const start = performance.now()
    totals.async = warmup ? 1000 : config.asyncCount
    await mainAsync(addon, totals.async, config.batch)
    stages.asyncMs = Math.round(performance.now() - start)
  }
  if (mainFull) {
    phase = 'lifecycle'
    const start = performance.now()
    await lifecycle(addon)
    totals.lifecycle = 1
    stages.lifecycleMs = Math.round(performance.now() - start)
  }
  if (config.workerOnly) {
    phase = 'workers'
    const start = performance.now()
    totals.workers = warmup ? Math.min(2, config.workers) : config.workers
    await terminateMany(config, totals.workers)
    const count = totals.workers * config.requests
    switch (config.workerMode) {
      case 'pure-js': totals.workerJSAsync = count; break
      case 'sync-cgo': totals.workerSync = count; break
      case 'class-only':
      case 'class-alias':
        totals.workerClassConstructors = count
        if (config.workerMode === 'class-alias') totals.workerClassAliases = count
        break
      case 'settled':
      case 'pending-waits': totals.workerAsync = count; break
      case 'pending-class':
        totals.workerClassConstructors = count
        totals.workerAsync = count; totals.workerClassAliases = count; break
      case 'pending-mixed':
        totals.workerClassConstructors = totals.workers
        totals.workerAsync = count; totals.workerClassAliases = totals.workers; break
    }
    // Exactly match the original fixture's post-termination sanity check
    // only in full mode. Other worker-only controls avoid main native work.
    if (config.mode === 'full') {
      assert.equal(await addon.doubleAsync(21), 42)
      totals.postWorkerAsync = 1 // one extra main Promise result, not load count
    }
    stages.workerMs = Math.round(performance.now() - start)
  }
  return { totals, stages }
}

async function bounded(config, addon, warmup) {
  const watchdog = setTimeout(() => {
    console.error(JSON.stringify({ event: 'watchdog', phase }))
    process.exit(1)
  }, config.watchdogMs)
  try {
    return await exercise(config, addon, warmup)
  } finally {
    clearTimeout(watchdog)
  }
}

async function main(makeObserver) {
  const config = options()
  if (!config) return
  assert(global.gc, 'run with node --expose-gc')
  const addon = config.mainAddon ? require(config.addonPath) : null
  const observer = makeObserver?.(addon, config)
  const sample = () => {
    const value = memory(config.smaps)
    return observer ? { ...value, ...observer.sample() } : value
  }
  const { addonPath, ...settings } = config
  if (observer) Object.assign(settings, observer.settings)
  emit({
    event: 'header', schemaVersion: 1, settings,
    runtime: { node: process.version, napi: process.versions.napi, v8: process.versions.v8,
      uv: process.versions.uv, platform: process.platform, arch: process.arch,
      availableParallelism: availableParallelism(), gomaxprocs: envNumber('GOMAXPROCS'),
      mallocArenaMax: envNumber('MALLOC_ARENA_MAX') }
  })
  const started = performance.now()
  const warmup = await bounded(config, addon, true)
  if (config.settleMs) await sleep(config.settleMs)
  global.gc()
  const initial = sample()
  emit({ event: 'warmup', work: warmup.totals, ...initial, stages: warmup.stages })
  const cumulative = {}
  let last
  for (let round = 1; round <= config.rounds; round++) {
    const { totals, stages } = await bounded(config, addon, false)
    for (const [key, value] of Object.entries(totals)) cumulative[key] = (cumulative[key] || 0) + value
    if (config.settleMs) await sleep(config.settleMs)
    global.gc()
    const current = sample()
    const growthMiB = (current.rss - initial.rss) / 1048576
    last = { event: 'round', round, elapsedMs: Math.floor(performance.now() - started),
      growthMiB, ...current, work: cumulative, stages }
    emit(last)
    if (growthMiB > config.maxGrowthMiB) throw Object.assign(Error('diagnostic RSS limit exceeded'), { code: 'ERR_DIAGNOSTIC_RSS_LIMIT' })
  }
  if (observer) await observer.finish(last, sample, emit, started)
  emit({ event: 'complete', rounds: config.rounds, work: cumulative })
}

if (isMainThread) {
  if (require.main === module) main().catch(fail)
} else {
  workerMain(workerData).catch(error => {
    console.error(JSON.stringify({ event: 'worker-failure', code: safeCode(error) }))
    parentPort.postMessage('failed')
    process.exitCode = 1
  })
}

module.exports = { main }
