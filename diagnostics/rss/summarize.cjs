'use strict'

// Whitelist report fields before artifact upload. The raw subprocess stderr
// and any malformed/unknown lines are deliberately not published.
const { readFileSync, writeFileSync } = require('node:fs')
const { createHash } = require('node:crypto')
const assert = require('node:assert/strict')
const mib = 1048576
const modes = new Set(['async-only', 'bare', 'require-only', 'pending-mixed'])
const workKeys = ['sync', 'async', 'workers', 'lifecycle', 'workerSync', 'workerAsync', 'workerJSAsync', 'workerClassAliases', 'postWorkerAsync']
const stageKeys = ['syncMs', 'asyncMs', 'lifecycleMs', 'workerMs']
const memKeys = ['rss', 'heapTotal', 'heapUsed', 'external', 'arrayBuffers']
const smapsKeys = ['Rss', 'Pss', 'Pss_Anon', 'Pss_File', 'Pss_Shmem', 'Anonymous', 'Private_Clean', 'Private_Dirty', 'Shared_Clean', 'Shared_Dirty', 'LazyFree', 'AnonHugePages', 'Swap']
const statusKeys = ['VmRSS', 'RssAnon', 'RssFile', 'RssShmem', 'VmData', 'VmSize', 'VmSwap', 'Threads']
const v8Keys = ['total_heap_size', 'used_heap_size', 'total_physical_size', 'malloced_memory', 'number_of_native_contexts', 'number_of_detached_contexts', 'used_global_handles_size']
const numericSettings = ['rounds', 'workers', 'group', 'requests', 'asyncCount', 'syncCount', 'batch', 'waitMs', 'startupMs', 'watchdogMs', 'settleMs', 'maxGrowthMiB']
const booleanSettings = ['workerOnly', 'mainAddon', 'cleanupListeners', 'smaps']

const isNumber = value => Number.isSafeInteger(value) && value >= 0
const isRecord = value => value !== null && typeof value === 'object' && !Array.isArray(value)
function fields(input, keys, type, required = false) {
  assert(isRecord(input))
  const result = {}
  for (const key of Object.keys(input)) assert(keys.includes(key))
  for (const key of keys) {
    if (!required && !(key in input)) continue
    assert(type(input[key]))
    result[key] = input[key]
  }
  return result
}
function numericSubset(input, keys, required) { return fields(input, keys, isNumber, required) }
function memory(record) {
  const out = numericSubset(Object.fromEntries(memKeys.map(key => [key, record[key]])), memKeys, true)
  assert(out.rss > 0 && out.heapUsed <= out.heapTotal)
  for (const [key, keys] of [['smapsKiB', smapsKeys], ['status', statusKeys], ['v8', v8Keys]]) {
    if (key in record) out[key] = record[key] === null ? null : numericSubset(record[key], keys)
  }
  return out
}
function header(record, expectedMode, expectedRounds) {
  assert(record.schemaVersion === 1)
  const { settings, runtime } = record
  assert(settings.mode === expectedMode && settings.workerMode === expectedMode && settings.profile === 'short')
  const clean = {
    mode: expectedMode, workerMode: expectedMode, profile: 'short',
    ...numericSubset(Object.fromEntries(numericSettings.map(key => [key, settings[key]])), numericSettings, true),
    ...fields(Object.fromEntries(booleanSettings.map(key => [key, settings[key]])), booleanSettings, v => typeof v === 'boolean', true)
  }
  assert(clean.rounds === expectedRounds && clean.workers === 100 && clean.group === 4 && clean.requests === 9 &&
    clean.asyncCount === 100000 && clean.syncCount === 1000000 && clean.batch === 64 &&
    clean.waitMs === 300000 && clean.startupMs === 30000 && clean.watchdogMs === 120000 &&
    clean.settleMs === 0 && clean.maxGrowthMiB === 256 && !clean.cleanupListeners && clean.smaps &&
    clean.workerOnly === (expectedMode !== 'async-only') && clean.mainAddon === (expectedMode !== 'bare'))
  const version = value => typeof value === 'string' && /^v?\d+(?:\.\d+){0,3}(?:-[A-Za-z0-9.]+)?$/.test(value)
  const runtimeVersions = fields(Object.fromEntries(['node', 'napi', 'v8', 'uv'].map(key => [key, runtime[key]])),
    ['node', 'napi', 'v8', 'uv'], version, true)
  assert(runtime.node === 'v24.24.0' && runtime.platform === 'linux' && runtime.arch === 'x64' && runtime.gomaxprocs === 2)
  assert(isNumber(runtime.availableParallelism) && runtime.availableParallelism > 0)
  assert(runtime.mallocArenaMax === null)
  return { event: 'header', schemaVersion: 1, settings: clean, runtime: {
    ...runtimeVersions, platform: 'linux', arch: 'x64', gomaxprocs: 2,
    mallocArenaMax: null, availableParallelism: runtime.availableParallelism
  } }
}
function expectedWork(mode, count, warmup = false) {
  const work = Object.fromEntries(workKeys.map(key => [key, 0]))
  if (mode === 'async-only') work.async = warmup ? 1000 : 100000 * count
  else {
    work.workers = warmup ? 2 : 100 * count
    if (mode === 'pending-mixed') { work.workerAsync = work.workers * 9; work.workerClassAliases = work.workers }
  }
  return work
}
function checkedWork(record, mode, count, warmup) {
  const work = numericSubset(record.work, workKeys, true)
  assert.deepEqual(work, expectedWork(mode, count, warmup))
  return work
}
function sanitized(input, mode, rounds) {
  const accepted = []
  let invalidLines = 0, n = 0, initial, last, complete = false
  for (const line of input.trimEnd().split('\n')) {
    if (!line) continue
    try {
      const record = JSON.parse(line)
      assert(isRecord(record) && !complete)
      let clean
      if (record.event === 'header') {
        assert(accepted.length === 0)
        clean = header(record, mode, rounds)
      } else if (record.event === 'warmup') {
        assert(accepted.length === 1 && accepted[0].event === 'header')
        clean = { event: 'warmup', work: checkedWork(record, mode, 0, true), ...memory(record),
          stages: numericSubset(record.stages, stageKeys) }
        initial = clean
      } else if (record.event === 'round') {
        assert(initial && record.round === n + 1 && record.round <= rounds)
        assert(isNumber(record.elapsedMs) && record.elapsedMs > (last?.elapsedMs ?? 0))
        clean = { event: 'round', round: record.round, elapsedMs: record.elapsedMs,
          ...memory(record), work: checkedWork(record, mode, record.round), stages: numericSubset(record.stages, stageKeys) }
        assert(record.growthMiB === (clean.rss - initial.rss) / mib)
        clean.growthMiB = record.growthMiB
        n++
        last = clean
      } else if (record.event === 'complete') {
        assert(n === rounds && record.rounds === rounds)
        clean = { event: 'complete', rounds, work: checkedWork(record, mode, rounds) }
        complete = true
      } else throw Error('unexpected event')
      accepted.push(clean)
    } catch { invalidLines++ }
  }
  return { accepted, invalidLines, initial, complete, n }
}
function median(values) {
  const sorted = values.filter(v => typeof v === 'number').sort((a, b) => a - b)
  if (!sorted.length) return null
  const m = Math.floor(sorted.length / 2)
  return sorted.length % 2 ? sorted[m] : (sorted[m - 1] + sorted[m]) / 2
}
function slope(samples, read) {
  const points = samples.map(s => [s.round, read(s)]).filter(p => typeof p[1] === 'number')
  if (points.length < 10) return null
  const meanX = points.reduce((sum, p) => sum + p[0], 0) / points.length
  const meanY = points.reduce((sum, p) => sum + p[1], 0) / points.length
  const denom = points.reduce((sum, p) => sum + (p[0] - meanX) ** 2, 0)
  return denom ? points.reduce((sum, p) => sum + (p[0] - meanX) * (p[1] - meanY), 0) / denom : null
}
function summarize(report, mode, rounds, exitCode) {
  const samples = report.accepted.filter(s => s.event === 'round')
  const blocks = []
  for (let offset = 0; offset < samples.length; offset += 100) {
    const group = samples.slice(offset, offset + 100)
    blocks.push({ firstRound: group[0].round, lastRound: group.at(-1).round,
      medianGrowthMiB: median(group.map(s => s.growthMiB)),
      medianHeapUsedMiB: median(group.map(s => s.heapUsed / mib)),
      medianAnonMiB: median(group.map(s => s.smapsKiB?.Anonymous == null ? null : s.smapsKiB.Anonymous / 1024)),
      medianPrivateDirtyMiB: median(group.map(s => s.smapsKiB?.Private_Dirty == null ? null : s.smapsKiB.Private_Dirty / 1024)),
      medianThreads: median(group.map(s => s.status?.Threads)),
      medianWorkerMs: median(group.map(s => s.stages.workerMs)), medianAsyncMs: median(group.map(s => s.stages.asyncMs)) })
  }
  const steady = samples.filter(s => s.round > 100)
  const rssBytesPerRound = slope(steady, s => s.rss)
  const unitCount = mode === 'async-only' ? 100000 : 100
  return {
    diagnosticOnly: true, mode, roundsExpected: rounds, roundsObserved: samples.length, exitCode,
    complete: report.complete && report.invalidLines === 0 && exitCode === 0,
    invalidLines: report.invalidLines, initialRssMiB: report.initial ? report.initial.rss / mib : null,
    peakGrowthMiB: samples.length ? Math.max(0, ...samples.map(s => s.growthMiB)) : null,
    finalGrowthMiB: samples.at(-1)?.growthMiB ?? null, elapsedMs: samples.at(-1)?.elapsedMs ?? null,
    finalWork: samples.at(-1)?.work ?? null, blocks,
    post100: {
      rssBytesPerRound, rssBytesPerUnit: rssBytesPerRound === null ? null : rssBytesPerRound / unitCount,
      unit: mode === 'async-only' ? 'async job' : 'Worker',
      anonBytesPerRound: slope(steady, s => s.smapsKiB?.Anonymous == null ? null : s.smapsKiB.Anonymous * 1024),
      privateDirtyBytesPerRound: slope(steady, s => s.smapsKiB?.Private_Dirty == null ? null : s.smapsKiB.Private_Dirty * 1024),
      heapUsedBytesPerRound: slope(steady, s => s.heapUsed)
    }
  }
}

try {
  const [inputPath, outputPath, summaryPath, mode, roundsText, exitCodeText] = process.argv.slice(2)
  const rounds = Number(roundsText), exitCode = Number(exitCodeText)
  assert(modes.has(mode) && Number.isSafeInteger(rounds) && rounds > 0 && rounds <= 500 && isNumber(exitCode))
  const report = sanitized(readFileSync(inputPath, 'utf8'), mode, rounds)
  const samples = report.accepted.map(s => JSON.stringify(s)).join('\n') + '\n'
  writeFileSync(outputPath, samples)
  const result = { ...summarize(report, mode, rounds, exitCode), samplesSha256: createHash('sha256').update(samples).digest('hex') }
  writeFileSync(summaryPath, JSON.stringify(result, null, 2) + '\n')
  console.log(JSON.stringify(result, null, 2))
  process.exitCode = result.complete ? 0 : 1
} catch {
  // Never print a parser exception that could quote a raw input line or path.
  console.error('diagnostic report failed sanitization')
  process.exitCode = 1
}
