'use strict'

// Linux-only independent bare-Worker diagnostic; never loads gonapi or a
// profiling addon. No paths or raw VMA addresses enter the output.
const assert = require('node:assert/strict')
const { readFileSync } = require('node:fs')
const { performance } = require('node:perf_hooks')
const { getHeapStatistics } = require('node:v8')
const { parseArgs } = require('node:util')
const { setTimeout: sleep } = require('node:timers/promises')
const { Worker, isMainThread, parentPort } = require('node:worker_threads')

const headerPattern = /^([\da-f]+)-([\da-f]+)\s+([r-][w-][x-][ps])\s+[\da-f]+\s+[\da-f]+:[\da-f]+\s+(\d+)(?:\s+(.*))?$/i
const metricNames = Object.freeze(['Size', 'Rss', 'Anonymous', 'Pss', 'Private_Clean',
  'Private_Dirty', 'Shared_Clean', 'Shared_Dirty', 'LazyFree', 'AnonHugePages', 'Swap'])
const idleScheduleMs = Object.freeze([0, 2000, 6000, 8000, 10000, 12000, 20000])

function origin(inode, name) {
  if (name === '[heap]') return 'heap'
  if (name === '[stack]' || /^\[stack:\d+\]$/.test(name)) return 'stack'
  if (/^\[anon_shmem:.*\]$/.test(name)) return 'anonymous-shmem'
  if (!name || /^\[anon:.*\]$/.test(name)) return 'anonymous'
  if (/^\[.*\]$/.test(name)) return 'kernel-special'
  if (!/^0+$/.test(inode)) return 'file'
  return 'other'
}

// Non-overlapping VMA size bins. A 4 MiB or 8 MiB anonymous mapping is a
// useful category to inspect but is not proof of a thread-stack allocation.
function sizeBin(kib) {
  if (kib <= 64) return '0-64KiB'
  if (kib <= 256) return '64-256KiB'
  if (kib <= 1024) return '256KiB-1MiB'
  if (kib <= 4096) return '1-4MiB'
  if (kib <= 8192) return '4-8MiB'
  if (kib <= 16384) return '8-16MiB'
  if (kib <= 65536) return '16-64MiB'
  return '>64MiB'
}

function newTotals() {
  return { mappings: 0, zeroRssMappings: 0, zeroRssSizeBytes: 0,
    ...Object.fromEntries(metricNames.map(name => [name, 0])) }
}

function accumulate(totals, values) {
  ++totals.mappings
  if (values.Rss === 0) {
    ++totals.zeroRssMappings
    totals.zeroRssSizeBytes += values.Size * 1024
    assert(Number.isSafeInteger(totals.zeroRssSizeBytes), 'mapping sum outside integer range')
  }
  for (const metric of metricNames) {
    // A missing optional kernel field is unknown, not zero.
    const value = values[metric]
    totals[metric] = totals[metric] === null || value === undefined ? null : totals[metric] + value * 1024
    assert(totals[metric] === null || Number.isSafeInteger(totals[metric]), 'mapping sum outside integer range')
  }
}

function mergeTotals(left, right) {
  for (const key of ['mappings', 'zeroRssMappings', 'zeroRssSizeBytes', ...metricNames]) {
    left[key] = left[key] === null || right[key] === null ? null : left[key] + right[key]
    assert(left[key] === null || Number.isSafeInteger(left[key]), 'mapping sum outside integer range')
  }
}

function parseSmaps(text, observeVma) {
  const totals = newTotals(), groups = new Map(), byPermission = new Map(), adjacency = new Map()
  let current = null, prevEnd = null, span = null

  function flushSpan() {
    if (!span) return
    // A contiguous span containing both readable/writable and inaccessible
    // anonymous private mappings may contain part of a reservation. It is
    // only a coarse spatial heuristic, not an allocator/region identity.
    if (span.readWrite.mappings && span.inaccessible.mappings) {
      const bin = sizeBin((span.readWrite.Size + span.inaccessible.Size) / 1024)
      const shape = span.changes === 1 ? (span.first === 'rw-p' ? 'rw-to-reserved' : 'reserved-to-rw') : 'alternating'
      const key = `${shape}/${bin}`
      if (!adjacency.has(key)) adjacency.set(key, { shape, sizeBin: bin, spans: 0,
        readWrite: newTotals(), inaccessible: newTotals() })
      const aggregate = adjacency.get(key)
      ++aggregate.spans
      mergeTotals(aggregate.readWrite, span.readWrite)
      mergeTotals(aggregate.inaccessible, span.inaccessible)
    }
    span = null
  }

  function consume() {
    if (!current) return
    const { kind, permissions, values, name, start, end } = current
    for (const key of ['Size', 'Rss', 'Anonymous']) {
      assert(Number.isSafeInteger(values[key]), 'missing mapping field: ' + key)
    }
    assert(start < end && (prevEnd === null || prevEnd <= start), 'unordered or overlapping VMA range')
    prevEnd = end
    // For a separate in-process reservation tracker only. Raw ranges and
    // names must never be serialized, logged, or returned as aggregates.
    if (observeVma) observeVma(current)
    const bin = sizeBin(values.Size)
    const label = `${kind}/${permissions}/${bin}`
    if (!groups.has(label)) groups.set(label, { kind, permissions, sizeBin: bin, ...newTotals() })
    if (!byPermission.has(permissions)) byPermission.set(permissions, { permissions, ...newTotals() })
    accumulate(groups.get(label), values)
    accumulate(byPermission.get(permissions), values)
    accumulate(totals, values)

    const candidate = kind === 'anonymous' && (permissions === 'rw-p' || permissions === '---p')
    if (!candidate || (span && (span.end !== start || span.name !== name))) flushSpan()
    if (candidate) {
      if (!span) span = { name, first: permissions, last: permissions, changes: 0,
        end, readWrite: newTotals(), inaccessible: newTotals() }
      if (permissions !== span.last) ++span.changes
      span.last = permissions
      span.end = end
      accumulate(permissions === 'rw-p' ? span.readWrite : span.inaccessible, values)
    }
  }
  for (const line of text.split('\n')) {
    const match = headerPattern.exec(line)
    if (match) {
      consume()
      // Address range and exact name are used only transiently for adjacency;
      // neither is placed in the returned object. No cross-sample identifiers.
      const name = match[5] || ''
      current = { start: BigInt('0x' + match[1]), end: BigInt('0x' + match[2]),
        kind: origin(match[4], name), permissions: match[3], name, values: {} }
      continue
    }
    if (!line) continue
    // Recognize a malformed second mapping header instead of accidentally
    // attributing its counters to the previous mapping.
    assert(!/^[\da-f]+-[\da-f]+\s/i.test(line), 'malformed VMA header')
    const colon = line.indexOf(':')
    if (colon < 0) continue
    const key = line.slice(0, colon)
    if (!metricNames.includes(key)) continue
    assert(current, 'measurement outside VMA')
    assert(!Object.hasOwn(current.values, key), 'duplicate mapping field: ' + key)
    const bytes = /^\s*(\d+)\s+kB\s*$/.exec(line.slice(colon + 1))
    const kib = bytes ? Number(bytes[1]) : NaN
    assert(Number.isSafeInteger(kib) && kib >= 0 && Number.isSafeInteger(kib * 1024), 'invalid mapping field: ' + key)
    current.values[key] = kib
  }
  consume()
  flushSpan()
  assert(totals.mappings > 0, 'empty smaps')
  const sorted = map => [...map.entries()].sort(([a], [b]) => a.localeCompare(b)).map(([, group]) => group)
  return { unit: 'bytes', totals, byPermission: sorted(byPermission), groups: sorted(groups),
    adjacentAnonymousPrivateSpans: sorted(adjacency) }
}

function snapshot() {
  // Read process RSS/V8 before allocating parser objects. Reading smaps
  // itself perturbs the process, and kernel VMA observations are not atomic.
  const start = performance.now()
  const processMemory = process.memoryUsage()
  const stats = getHeapStatistics()
  const v8 = Object.fromEntries(['total_physical_size', 'total_heap_size', 'used_heap_size',
    'malloced_memory', 'number_of_native_contexts', 'number_of_detached_contexts'].map(key => [key, stats[key]]))
  const smaps = parseSmaps(readFileSync('/proc/self/smaps', 'utf8'))
  return { processMemory, v8, smaps, captureMs: performance.now() - start }
}

async function terminateBare() {
  const worker = new Worker(__filename)
  let timer, failure
  let ready
  try {
    ready = await new Promise((resolve, reject) => {
      timer = setTimeout(() => reject(Error('Worker readiness timeout')), 30000)
      worker.once('message', resolve)
      worker.once('error', error => { failure = error; reject(error) })
      worker.once('exit', () => reject(Error('Worker exited before readiness')))
    })
    assert.equal(ready, 'ready', 'Worker did not signal readiness')
  } finally {
    clearTimeout(timer)
    const code = await worker.terminate()
    assert.equal(code, 1, 'Worker did not exit via termination')
  }
  if (failure) throw failure
}

async function terminateMany(workers, group) {
  for (let i = 0; i < workers; i += group) {
    await Promise.all(Array.from({ length: Math.min(group, workers - i) }, terminateBare))
  }
}

async function boundedRound(workers, group) {
  const watchdog = setTimeout(() => {
    console.error('worker-smaps round watchdog timeout')
    process.exit(1)
  }, 120000)
  try {
    await terminateMany(workers, group)
  } finally {
    clearTimeout(watchdog)
  }
}

function options() {
  const { values } = parseArgs({ options: {
    rounds: { type: 'string', default: '400' }, workers: { type: 'string', default: '100' },
    group: { type: 'string', default: '4' }, 'sample-every': { type: 'string', default: '10' },
    'no-round-gc': { type: 'boolean', default: false }, help: { type: 'boolean', default: false }
  } })
  if (values.help) {
    console.log('node --expose-gc worker-smaps.cjs [--rounds 400 --workers 100 --group 4 --sample-every 10 --no-round-gc]')
    return null
  }
  const integer = (key, hi) => {
    assert(/^\d+$/.test(values[key]), 'invalid count: ' + key)
    const result = Number(values[key])
    assert(Number.isSafeInteger(result) && 1 <= result && result <= hi, 'count out of range: ' + key)
    return result
  }
  return { rounds: integer('rounds', 100000), workers: integer('workers', 100000), group: integer('group', 64),
    sampleEvery: integer('sample-every', 100000), roundGc: !values['no-round-gc'] }
}

const emit = data => console.log(JSON.stringify(data))

async function main() {
  const config = options()
  if (!config) return
  assert.equal(process.platform, 'linux', 'smaps diagnostic requires Linux')
  assert(!process.env.NODE_OPTIONS, 'clear NODE_OPTIONS before running')
  // Avoid silently running a preloaded JS/native observer in a bare control.
  assert(process.execArgv.every(arg => arg === '--expose-gc'), 'unexpected Node execution option')
  if (config.roundGc) assert(global.gc, 'run with node --expose-gc')
  const started = performance.now()
  emit({ event: 'header', schemaVersion: 1, diagnosticOnly: true, mode: 'bare-worker-smaps', config,
    runtime: { node: process.version, v8: process.versions.v8, platform: process.platform, arch: process.arch,
      // Allowlist the relevant build switches only. Unknown is not disabled.
      flags: Object.fromEntries(['v8_enable_pointer_compression', 'v8_enable_sandbox',
        'v8_enable_pointer_compression_shared_cage', 'v8_enable_external_code_space',
        'v8_enable_leaptiering'].map(k => {
        const v = process.config.variables[k]
        return [k, v === 0 || v === 1 || typeof v === 'boolean' ? Boolean(v) : null]
      })) },
    idleScheduleMs, postIdleExplicitGc: false, loadedGonapi: false })

  await boundedRound(Math.min(2, config.workers), config.group)
  if (config.roundGc) global.gc()
  emit({ event: 'warmup', workers: Math.min(2, config.workers), sample: snapshot() })

  let last, idleStart
  for (let round = 1; round <= config.rounds; ++round) {
    await boundedRound(config.workers, config.group)
    // Maintain the earlier control's every-round explicit GC by default,
    // even for rounds at which the full smaps file is not parsed.
    if (config.roundGc) global.gc()
    if (round === 1 || round % config.sampleEvery === 0 || round === config.rounds) {
      const sampleStart = performance.now()
      if (round === config.rounds) idleStart = sampleStart
      last = { round, workers: round * config.workers, elapsedMs: Math.floor(sampleStart - started), sample: snapshot() }
      emit({ event: 'round', ...last })
    }
  }
  assert(last && last.round === config.rounds && Number.isFinite(idleStart))

  // No further Worker workload, trim, or explicit GC. Keep the actual
  // observation time rather than claiming that an overslept timer was exact.
  emit({ event: 'post-idle', targetIdleMs: 0, idleElapsedMs: 0, ...last })
  for (const targetIdleMs of idleScheduleMs.slice(1)) {
    const remaining = targetIdleMs - (performance.now() - idleStart)
    if (remaining > 0) await sleep(remaining)
    const now = performance.now()
    emit({ event: 'post-idle', targetIdleMs, idleElapsedMs: Math.floor(now - idleStart),
      round: last.round, workers: last.workers, elapsedMs: Math.floor(now - started), sample: snapshot() })
  }
  emit({ event: 'complete', rounds: config.rounds, workers: config.rounds * config.workers, postIdleSamples: idleScheduleMs.length })
}

if (require.main === module) {
  if (isMainThread) {
    // Error text is intentionally generic rather than leaking any pathname
    // from the process's memory maps or a failed filesystem operation.
    main().catch(() => { console.error('worker-smaps diagnostic failed'); process.exit(1) })
  } else {
    parentPort.on('message', () => {})
    parentPort.postMessage('ready')
  }
}
module.exports = { parseSmaps, boundedRound }
