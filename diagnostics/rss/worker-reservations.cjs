'use strict'

// Separate Node-version diagnostic. Record stable reservation identities and
// byte counters, not raw addresses, paths, labels or address-derived hashes.
const assert = require('node:assert/strict')
const { readFileSync } = require('node:fs')
const { performance } = require('node:perf_hooks')
const { parseArgs } = require('node:util')
const { getHeapStatistics } = require('node:v8')
const { parseSmaps, boundedRound } = require('./worker-smaps.cjs')

const KiB = 1024
const MiB = KiB * KiB
const segment = 64 * KiB
const smallSegment = 16 * KiB
const reservation = 256 * MiB
const mixed = vma => vma.kind === 'anonymous' && (vma.permissions === 'rw-p' || vma.permissions === '---p')
const sameAdjacent = (a, b) => a && b && a.end === b.start && a.name === b.name
const aligned = (address, bytes = segment) => address % BigInt(bytes) === 0n

function sum(vmas, key) {
  if (vmas.some(v => v.values[key] === undefined)) return null
  const total = vmas.reduce((n, v) => n + v.values[key] * KiB, 0)
  assert(Number.isSafeInteger(total), 'reservation counter overflow')
  return total
}

function measurePart(vmas) {
  return { vmas: vmas.length, sizeBytes: sum(vmas, 'Size'), rssBytes: sum(vmas, 'Rss'),
    anonymousBytes: sum(vmas, 'Anonymous'), privateDirtyBytes: sum(vmas, 'Private_Dirty'),
    zeroRssVmas: vmas.filter(v => v.values.Rss === 0).length }
}

function precedingReadOnlyPrefix(vmas, first) {
  // V8 releases may express the same 64 KiB read-only prefix as several
  // adjacent 16 KiB segments. Do not choose an arbitrary suffix of a longer
  // contiguous read-only region just because it happens to be 64 KiB.
  const prefix = []
  let bytes = 0
  for (let i = first - 1; i >= 0; --i) {
    const v = vmas[i]
    if (v.kind !== 'anonymous' || v.permissions !== 'r--p' || !sameAdjacent(v, vmas[i + 1])) break
    bytes += v.values.Size * KiB
    if (bytes > segment) return []
    prefix.push(v)
  }
  return bytes === segment ? prefix.reverse() : []
}

function findReservations(vmas) {
  const spans = []
  for (let i = 0; i < vmas.length;) {
    if (!mixed(vmas[i])) { ++i; continue }
    const first = i++
    while (i < vmas.length && mixed(vmas[i]) && sameAdjacent(vmas[i - 1], vmas[i])) ++i
    const range = vmas.slice(first, i)
    const rw = range.filter(v => v.permissions === 'rw-p')
    const noAccess = range.filter(v => v.permissions === '---p')
    if (!rw.length || !noAccess.length) continue
    // A 64 KiB read-only segment immediately before a mixed reservation is a
    // useful structural fingerprint; do not presume that both are one owner.
    const roPrefix = precedingReadOnlyPrefix(vmas, first)
    const fullRange = [...roPrefix, ...range]
    const start = fullRange[0].start, end = fullRange[fullRange.length - 1].end
    const totalSizeBytes = sum(fullRange, 'Size')
    if (totalSizeBytes < 64 * MiB) continue
    assert(BigInt(totalSizeBytes) === end - start, 'inconsistent reservation size')
    const allBoundariesAligned64KiB = fullRange.every(v => aligned(v.start) && aligned(v.end))
    const allBoundariesAligned16KiB = fullRange.every(v => aligned(v.start, smallSegment) && aligned(v.end, smallSegment))
    const rwInfo = measurePart(rw)
    let permissionTransitions = 0
    for (let j = 1; j < range.length; ++j) if (range[j].permissions !== range[j - 1].permissions) ++permissionTransitions
    // The key remains private to this transient process. It is never hashed
    // or serialized. A changed boundary or label denotes a different span.
    const key = `${start}:${end}:${fullRange[0].name}`
    spans.push({ key, measure: { totalSizeBytes, mixedSizeBytes: sum(range, 'Size'),
      totalRssBytes: sum(fullRange, 'Rss'), totalAnonymousBytes: sum(fullRange, 'Anonymous'),
      readOnlyPrefix: measurePart(roPrefix), readWrite: rwInfo, inaccessible: measurePart(noAccess),
      firstMixedPermission: range[0].permissions, permissionTransitions,
      baseAligned64KiB: aligned(start), allBoundariesAligned64KiB,
      baseAligned16KiB: aligned(start, smallSegment), allBoundariesAligned16KiB,
      rwSize64KiBUnits: rwInfo.sizeBytes % segment === 0 ? rwInfo.sizeBytes / segment : null,
      rwSize16KiBUnits: rwInfo.sizeBytes % smallSegment === 0 ? rwInfo.sizeBytes / smallSegment : null,
      matches256MiB64KiBPattern: totalSizeBytes === reservation && roPrefix.length > 0 && allBoundariesAligned64KiB,
      matches256MiB16KiBPattern: totalSizeBytes === reservation && roPrefix.length > 0 && allBoundariesAligned16KiB } })
  }
  return spans
}

function createReservationTracker() {
  let previous = new Map(), nextId = 1, sampleIndex = 0
  return {
    capture(text, phase, round) {
      assert(['startup', 'warmup', 'round'].includes(phase) && Number.isSafeInteger(round) && round >= 0)
      ++sampleIndex
      const vmas = []
      const smaps = parseSmaps(text, vma => vmas.push(vma))
      const current = new Map()
      const spans = findReservations(vmas).map(({ key, measure }) => {
        // Match only continuously observed exact boundaries; after a missing
        // sample or a boundary change, never reuse a historical id.
        const identity = previous.get(key) ?? { id: nextId++, firstSeenPhase: phase,
          firstSeenRound: round, firstSeenSample: sampleIndex }
        assert(!current.has(key), 'duplicate reservation')
        current.set(key, identity)
        return { ...identity, ...measure }
      }).sort((a, b) => a.id - b.id)
      previous = current
      // Only the numeric aggregate and generated identifiers leave this
      // function; neither the original text nor the private map escapes.
      return { sampleIndex, smaps: smaps.totals, spans }
    }
  }
}

function options() {
  const { values } = parseArgs({ options: {
    rounds: { type: 'string', default: '100' }, workers: { type: 'string', default: '100' },
    group: { type: 'string', default: '4' }, help: { type: 'boolean', default: false }
  } })
  if (values.help) {
    console.log('node --expose-gc worker-reservations.cjs [--rounds 100 --workers 100 --group 4]')
    return null
  }
  const integer = (key, maximum) => {
    assert(/^\d+$/.test(values[key]), 'invalid count')
    const n = Number(values[key]); assert(Number.isSafeInteger(n) && n >= 1 && n <= maximum, 'count out of range')
    return n
  }
  return { rounds: integer('rounds', 100000), workers: integer('workers', 100000), group: integer('group', 64) }
}

const emit = data => console.log(JSON.stringify(data))
async function main() {
  const config = options()
  if (!config) return
  assert.equal(process.platform, 'linux'); assert.equal(process.arch, 'x64')
  assert(!process.env.NODE_OPTIONS && !process.env.LD_PRELOAD, 'clear preloads before the bare diagnostic')
  assert(process.execArgv.every(arg => arg === '--expose-gc') && global.gc, 'use node --expose-gc')
  const flags = Object.fromEntries(['v8_enable_pointer_compression', 'v8_enable_sandbox',
    'v8_enable_pointer_compression_shared_cage', 'v8_enable_external_code_space', 'v8_enable_leaptiering',
    'v8_enable_static_roots'].map(k => {
    const v = process.config.variables[k]
    return [k, v === 0 || v === 1 || typeof v === 'boolean' ? Boolean(v) : null]
  }))
  emit({ event: 'header', schemaVersion: 1, diagnosticOnly: true, mode: 'bare-worker-reservations',
    runtime: { node: process.version, v8: process.versions.v8, platform: process.platform, arch: process.arch, flags },
    config, minimumReservationBytes: 64 * MiB, alignmentBytes: segment, alternateAlignmentBytes: smallSegment,
    loadedGonapi: false, roundExplicitGc: true, idleSamples: 0 })
  const tracker = createReservationTracker()
  const start = performance.now()
  function sample(event, round, workers) {
    const sampledAt = performance.now()
    const elapsedMs = Math.floor(sampledAt - start)
    const { rss, heapUsed, heapTotal } = process.memoryUsage()
    const physical = getHeapStatistics().total_physical_size
    const value = tracker.capture(readFileSync('/proc/self/smaps', 'utf8'), event, round)
    emit({ event, round, workers, elapsedMs, processRssBytes: rss,
      parentHeapUsedBytes: heapUsed, parentHeapTotalBytes: heapTotal, parentV8PhysicalBytes: physical,
      captureMs: performance.now() - sampledAt, ...value })
  }
  global.gc()
  sample('startup', 0, 0)
  await boundedRound(Math.min(2, config.workers), config.group)
  global.gc()
  sample('warmup', 0, Math.min(2, config.workers))
  for (let round = 1; round <= config.rounds; ++round) {
    await boundedRound(config.workers, config.group)
    global.gc()
    sample('round', round, round * config.workers)
  }
  emit({ event: 'complete', rounds: config.rounds, workers: config.rounds * config.workers, samples: config.rounds + 2 })
}

if (require.main === module) {
  main().catch(() => { console.error('worker-reservations diagnostic failed'); process.exit(1) })
}
module.exports = { createReservationTracker }
