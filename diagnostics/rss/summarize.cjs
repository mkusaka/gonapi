'use strict'

// Descriptive statistics for the separate allocator/RSS diagnostics. This
// is not a leak detector, a cross-process comparison, or qualification.
const assert = require('node:assert/strict')
const { readFileSync } = require('node:fs')
const { parseArgs } = require('node:util')
const { slope } = require('./compare.cjs')

const modes = new Set(['bare', 'pure-js', 'require-only', 'sync-cgo', 'class-only', 'class-alias',
  'settled', 'pending-waits', 'pending-class', 'pending-mixed'])
const phases = ['immediate', 'idle', 'trim']
const windows = [[101, 400], [101, 200], [201, 300], [301, 400]]
const fields = [
  ...['rss', 'heapUsed', 'heapTotal', 'external', 'arrayBuffers'].map(key => [key, key, 1, 'bytes']),
  ...['Rss', 'Pss', 'Pss_Anon', 'Pss_File', 'Pss_Shmem', 'Anonymous', 'Private_Clean',
    'Private_Dirty', 'Shared_Clean', 'Shared_Dirty', 'LazyFree', 'AnonHugePages', 'Swap']
    .map(key => ['smaps.' + key, 'smapsKiB.' + key, 1024, 'bytes']),
  ...['VmRSS', 'RssAnon', 'RssFile', 'RssShmem', 'VmData', 'VmSize', 'VmSwap']
    .map(key => ['status.' + key, 'status.' + key, 1024, 'bytes']),
  ['status.Threads', 'status.Threads', 1, 'threads'],
  ...['used_heap_size', 'total_heap_size', 'total_physical_size', 'malloced_memory', 'used_global_handles_size']
    .map(key => ['v8.' + key, 'v8.' + key, 1, 'bytes']),
  ...['number_of_native_contexts', 'number_of_detached_contexts']
    .map(key => ['v8.' + key, 'v8.' + key, 1, 'contexts']),
  ...['arena', 'uordblks', 'fordblks', 'hblkhd'].map(key => ['glibc.' + key, 'glibc.' + key, 1, 'bytes']),
  ...['HeapAlloc', 'HeapInuse', 'HeapIdle', 'HeapReleased', 'StackInuse']
    .map(key => ['go.' + key, 'go.' + key, 1, 'bytes']),
  ['go.HeapObjects', 'go.HeapObjects', 1, 'objects'],
  ['go.NumGoroutine', 'go.NumGoroutine', 1, 'goroutines']
]

function metricValues(sample) {
  return Object.fromEntries(fields.map(([name, key, scale]) => {
    const value = key.split('.').reduce((parent, child) => parent?.[child], sample)
    if (value == null) return [name, null]
    assert(Number.isSafeInteger(value) && value >= 0 && Number.isSafeInteger(value * scale),
      'invalid measurement: ' + key)
    return [name, value * scale]
  }))
}

function requireAllocatorMeasurements(sample, metrics, goProbe) {
  for (const [name] of fields) {
    if (name.startsWith('glibc.') || (goProbe && name.startsWith('go.'))) {
      assert(metrics[name] !== null, 'missing required measurement: ' + name)
    }
  }
  if (!goProbe) assert.equal(sample.go, null, 'expected explicitly unmeasured Go runtime')
}

function median(values) {
  const sorted = [...values].sort((a, b) => a - b)
  const half = Math.floor(sorted.length / 2)
  return sorted.length % 2 ? sorted[half] : sorted[half - 1] + (sorted[half] - sorted[half - 1]) / 2
}

function windowSummary(samples, firstRound, lastRound) {
  const rows = samples.slice(firstRound - 1, lastRound)
  const expected = lastRound - firstRound + 1
  const x = rows.map(r => r.workers)
  return {
    firstRound, lastRound, samples: rows.length,
    metrics: Object.fromEntries(fields.map(([name]) => {
      const values = rows.map(r => r.metrics[name])
      const measured = values.filter(v => v !== null).length
      // Do not silently fit a different interval when some samples are absent.
      const complete = rows.length === expected && measured === expected
      return [name, { measured, median: complete ? median(values) : null,
        olsPerWorker: complete ? slope(x, values) : null }]
    }))
  }
}

function summarize(text, { requirePostRound = false } = {}) {
  const records = text.trimEnd().split(/\r?\n/).map(line => JSON.parse(line))
  const [header, warmup, ...body] = records
  const done = body.pop()
  assert.equal(header?.event, 'header')
  assert.equal(header.schemaVersion, 1)
  assert.equal(warmup?.event, 'warmup')
  assert.equal(done?.event, 'complete')
  const settings = header.settings
  assert(modes.has(settings.mode), 'unsupported comparison mode')
  assert.equal(settings.workerMode, settings.mode)
  assert.equal(settings.workerOnly, true)
  assert.equal(settings.mainAddon, !['bare', 'pure-js'].includes(settings.mode))
  assert(Number.isSafeInteger(settings.rounds) && settings.rounds > 0)
  assert(Number.isSafeInteger(settings.workers) && settings.workers > 0)
  assert.equal(done.rounds, settings.rounds)
  if (requirePostRound) {
    assert.equal(typeof settings.goProbe, 'boolean', 'missing required goProbe setting')
    assert.equal(settings.glibcProbe, true)
    if (!settings.mainAddon) assert.equal(settings.goProbe, false)
    if (settings.probeKind) {
      assert(['plain', 'identity', 'instrumented'].includes(settings.probeKind))
      assert.equal(settings.probeKind === 'instrumented', settings.goProbe)
      assert(Number.isSafeInteger(settings.requests) && settings.requests > 0)
    }
  }
  const warmupMetrics = metricValues(warmup)
  assert(warmupMetrics.rss > 0, 'missing baseline RSS')
  if (requirePostRound) requireAllocatorMeasurements(warmup, warmupMetrics, settings.goProbe)
  const samples = []
  let elapsed = 0
  const roundRecords = body.slice(0, settings.rounds)
  assert.equal(roundRecords.length, settings.rounds)
  for (const [i, sample] of roundRecords.entries()) {
    assert.equal(sample.event, 'round')
    assert.equal(sample.round, i + 1)
    assert.equal(sample.work.workers, sample.round * settings.workers)
    assert(Number.isSafeInteger(sample.work.workers))
    assert(Number.isSafeInteger(sample.elapsedMs) && sample.elapsedMs >= elapsed)
    elapsed = sample.elapsedMs
    if (requirePostRound && settings.probeKind) {
      const w = sample.work, n = w.workers * settings.requests, mode = settings.mode
      assert(Number.isSafeInteger(n))
      assert.equal(w.workerSync, mode === 'sync-cgo' ? n : 0)
      assert.equal(w.workerJSAsync, mode === 'pure-js' ? n : 0)
      assert.equal(w.workerAsync, (mode === 'settled' || mode.startsWith('pending-')) ? n : 0)
      const constructors = mode.startsWith('class-') || mode === 'pending-class' ? n : 0
      assert.equal(w.workerClassConstructors ?? 0, mode === 'pending-mixed' ? w.workers : constructors)
      const aliases = ['class-alias', 'pending-class'].includes(mode) ? n : 0
      assert.equal(w.workerClassAliases, mode === 'pending-mixed' ? w.workers : aliases)
    }
    const metrics = metricValues(sample)
    assert(metrics.rss > 0, 'missing round RSS')
    if (requirePostRound) requireAllocatorMeasurements(sample, metrics, settings.goProbe)
    if (sample.growthMiB != null) {
      assert.equal(sample.growthMiB, (metrics.rss - warmupMetrics.rss) / 1048576)
    }
    samples.push({ workers: sample.work.workers, metrics })
  }
  assert.deepEqual(done.work, roundRecords.at(-1).work)

  // Historical driver transcripts lack post-round events. A new run must
  // contain either all three ordered observations or none; missing metric
  // values inside a valid observation remain null.
  const postRecords = body.slice(settings.rounds)
  assert(postRecords.length === 0 || postRecords.length === phases.length, 'incomplete post-round observations')
  if (requirePostRound) assert.equal(postRecords.length, phases.length, 'required post-round observations missing')
  const postRound = Object.fromEntries(phases.map(p => [p, null]))
  for (const [i, sample] of postRecords.entries()) {
    assert.equal(sample.event, 'post-round')
    assert.equal(sample.phase, phases[i])
    assert.equal(sample.round, settings.rounds)
    assert.deepEqual(sample.work, done.work, 'different work totals in post-round observation')
    assert(Number.isSafeInteger(sample.elapsedMs) && sample.elapsedMs >= elapsed)
    elapsed = sample.elapsedMs
    const metrics = metricValues(sample)
    assert(metrics.rss > 0, 'missing post-round RSS')
    if (requirePostRound) requireAllocatorMeasurements(sample, metrics, settings.goProbe)
    if (sample.phase === 'immediate') {
      assert.deepEqual(metrics, samples.at(-1).metrics, 'immediate snapshot differs from last measured round')
    }
    postRound[sample.phase] = { elapsedMs: sample.elapsedMs, metrics }
  }
  if (requirePostRound) {
    assert.equal(typeof postRecords[2].trimReleased, 'boolean', 'missing trim result')
    assert(postRound.idle.elapsedMs - postRound.immediate.elapsedMs > 11900, 'post-round idle duration too short')
  }
  const delta = (a, b) => Object.fromEntries(fields.map(([name]) => {
    const from = postRound[a]?.metrics[name], to = postRound[b]?.metrics[name]
    return [name, from == null || to == null ? null : to - from]
  }))

  return {
    diagnosticOnly: true, schemaVersion: 1, mode: settings.mode, unit: 'worker',
    measuredRounds: settings.rounds, measuredWorkers: done.work.workers,
    probeKind: settings.probeKind ?? null, requests: settings.requests ?? null,
    work: done.work,
    metricUnits: Object.fromEntries(fields.map(([name, , , unit]) => [name, unit])),
    intervalStatistics: windows.map(([first, last]) => windowSummary(samples, first, last)),
    goProbe: settings.goProbe ?? null, glibcProbe: settings.glibcProbe ?? null,
    trimReleased: postRecords[2]?.trimReleased ?? null,
    postRound,
    postRoundDeltas: { idleMinusImmediate: delta('immediate', 'idle'), trimMinusIdle: delta('idle', 'trim'),
      trimMinusImmediate: delta('immediate', 'trim') }
  }
}

if (require.main === module) {
  const { values, positionals } = parseArgs({ allowPositionals: true, options: {
    'require-post-round': { type: 'boolean', default: false }
  } })
  assert.equal(positionals.length, 1, 'usage: node summarize.cjs <samples.jsonl> [--require-post-round]')
  console.log(JSON.stringify(summarize(readFileSync(positionals[0], 'utf8'),
    { requirePostRound: values['require-post-round'] }), null, 2))
}
module.exports = { summarize }
