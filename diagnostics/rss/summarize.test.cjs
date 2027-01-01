'use strict'
const assert = require('node:assert/strict')
const test = require('node:test')
const { summarize } = require('./summarize.cjs')

function transcript(rounds = 400) {
  // Intentional linear RSS trend and a mandatory worker count. Go stats are
  // unavailable, and one optional field drops out partway through the run.
  const header = { event: 'header', schemaVersion: 1, settings: {
    mode: 'bare', workerMode: 'bare', workerOnly: true, mainAddon: false, rounds, workers: 100
  } }
  const warmup = { event: 'warmup', rss: 20_000 }
  const samples = Array.from({ length: rounds }, (_, i) => {
    const round = i + 1, workers = 100 * round
    const rss = 20_000 + workers * 20
    return { event: 'round', round, work: { workers }, elapsedMs: round * 100,
      rss, growthMiB: (rss - warmup.rss) / 1048576,
      smapsKiB: { Anonymous: round + 10 }, go: null,
      glibc: { arena: null, uordblks: round === 250 ? null : 1000 + round },
      status: { Threads: 7 } }
  })
  const final = samples.at(-1)
  const post = [{ ...final, event: 'post-round', phase: 'immediate' },
    { ...final, event: 'post-round', phase: 'idle', rss: final.rss - 2000, elapsedMs: final.elapsedMs + 12001 },
    { ...final, event: 'post-round', phase: 'trim', rss: final.rss - 7000, elapsedMs: final.elapsedMs + 12002 }]
  return [header, warmup, ...samples, ...post, { event: 'complete', rounds, work: final.work }]
}

const analyze = (rows, options) => summarize(rows.map(row => JSON.stringify(row)).join('\n') + '\n', options)

function strictTranscript(goProbe = false) {
  const records = transcript(2)
  records[0].settings.goProbe = goProbe
  records[0].settings.glibcProbe = true
  records.at(-2).trimReleased = false
  if (goProbe) {
    records[0].settings.mode = records[0].settings.workerMode = 'pending-mixed'
    records[0].settings.mainAddon = true
  }
  for (const sample of records) {
    if (!['warmup', 'round', 'post-round'].includes(sample.event)) continue
    sample.go = goProbe ? { HeapAlloc: 10000, HeapInuse: 12000, HeapIdle: 3000,
      HeapReleased: 1000, StackInuse: 400, HeapObjects: 200, NumGoroutine: 2 } : null
    sample.glibc = { arena: 9000, uordblks: 8000, fordblks: 1000, hblkhd: 0 }
  }
  return records
}

test('fixed complete windows preserve unit scale, medians and missing fields', () => {
  const result = analyze(transcript())
  assert.equal(result.unit, 'worker')
  assert.equal(result.measuredWorkers, 40_000)
  const [full, first, second, last] = result.intervalStatistics
  for (const window of [full, first, second, last]) {
    assert.equal(window.metrics.rss.olsPerWorker, 20)
    assert.equal(window.metrics['smaps.Anonymous'].olsPerWorker, 10.24)
    assert.equal(window.metrics['status.Threads'].olsPerWorker, 0)
    assert.equal(window.metrics['status.Threads'].median, 7)
    assert.deepEqual(window.metrics['go.HeapAlloc'], { measured: 0, median: null, olsPerWorker: null })
    assert.deepEqual(window.metrics['glibc.arena'], { measured: 0, median: null, olsPerWorker: null })
  }
  assert.equal(first.metrics.rss.median, 321_000)
  assert.equal(full.metrics['glibc.uordblks'].measured, 299)
  assert.equal(full.metrics['glibc.uordblks'].median, null)
  assert.equal(second.metrics['glibc.uordblks'].olsPerWorker, null)
  assert.equal(last.metrics['glibc.uordblks'].median, 1350.5)
  assert.equal(result.metricUnits['smaps.Anonymous'], 'bytes')
  assert.equal(result.metricUnits['status.Threads'], 'threads')
  assert.equal(result.postRoundDeltas.idleMinusImmediate.rss, -2000)
  assert.equal(result.postRoundDeltas.trimMinusIdle.rss, -5000)
  assert.equal(result.postRoundDeltas.trimMinusImmediate.rss, -7000)
  assert.equal(result.postRoundDeltas.idleMinusImmediate['go.HeapAlloc'], null)
})

test('short smoke and historical transcripts are not given fabricated statistics', () => {
  const records = transcript(3)
  records.splice(-4, 3)
  const result = analyze(records)
  for (const window of result.intervalStatistics) {
    assert.equal(window.samples, 0)
    assert.deepEqual(window.metrics.rss, { measured: 0, median: null, olsPerWorker: null })
  }
  assert.equal(result.postRound.immediate, null)
  assert.equal(result.postRoundDeltas.trimMinusIdle.rss, null)
})

test('Go, V8 and allocator fields measured in native mode retain their separate units', () => {
  const records = transcript()
  const settings = records[0].settings
  settings.mode = settings.workerMode = 'require-only'
  settings.mainAddon = true
  for (const sample of records) {
    if (sample.event !== 'round' && sample.event !== 'post-round') continue
    sample.go = { HeapAlloc: 10000 + 100 * sample.round, HeapObjects: 200 + sample.round,
      HeapReleased: sample.phase === 'trim' ? 3000 : 2000, NumGoroutine: 4 }
    sample.v8 = { number_of_native_contexts: 1, used_heap_size: 1000 }
    sample.glibc = { arena: 9000, uordblks: 8000, fordblks: 1000, hblkhd: 0 }
  }
  const result = analyze(records)
  const { metrics } = result.intervalStatistics[0]
  assert.equal(metrics['go.HeapAlloc'].olsPerWorker, 1)
  assert.equal(metrics['go.NumGoroutine'].median, 4)
  assert.equal(metrics['go.HeapObjects'].median, 450.5)
  assert.equal(metrics['glibc.hblkhd'].median, 0)
  assert.equal(metrics['v8.number_of_native_contexts'].median, 1)
  assert.equal(result.metricUnits['go.HeapObjects'], 'objects')
  assert.equal(result.metricUnits['go.HeapAlloc'], 'bytes')
  assert.equal(result.postRoundDeltas.trimMinusIdle['go.HeapReleased'], 1000)
})

test('rejects incomplete, inconsistent or reordered observations', () => {
  for (const mutate of [
    records => records.pop(),
    records => { records[5].round = 100 },
    records => { records[5].work.workers = 1 },
    records => { records.at(-4).rss += 1 },
    records => { records.at(-3).work.workers -= 100 },
    records => { records.at(-3).phase = 'trim' },
    records => { records.splice(-2, 1) },
    records => { records[2].glibc.arena = -1 }
  ]) {
    const records = transcript()
    mutate(records)
    assert.throws(() => analyze(records))
  }
})

test('strict live profiling requires all measurements and all three observations', () => {
  const strict = { requirePostRound: true }
  for (const goProbe of [false, true]) {
    const result = analyze(strictTranscript(goProbe), strict)
    assert.equal(result.goProbe, goProbe)
    assert.equal(result.trimReleased, false)
    assert.equal(result.postRound.idle.elapsedMs - result.postRound.immediate.elapsedMs, 12001)
    assert.equal(result.postRound.immediate.metrics['glibc.hblkhd'], 0)
    assert.equal(result.postRoundDeltas.trimMinusIdle['go.HeapAlloc'], goProbe ? 0 : null)
  }
  for (const mutate of [
    records => { records.splice(-4, 3) },
    records => { delete records[0].settings.goProbe },
    records => { delete records[0].settings.glibcProbe },
    records => { delete records.at(-2).trimReleased },
    records => { records[1].glibc = null },
    records => { delete records[2].glibc.fordblks },
    records => { records.at(-2).glibc.hblkhd = null },
    records => { delete records[2].go },
    records => { records[3].go = {} },
    records => { records.at(-3).elapsedMs = records.at(-4).elapsedMs + 11900 }
  ]) {
    const records = strictTranscript()
    mutate(records)
    assert.throws(() => analyze(records, strict))
  }
  for (const mutate of [
    records => { records[1].go = null },
    records => { delete records[2].go.HeapIdle },
    records => { records.at(-2).go.NumGoroutine = null }
  ]) {
    const records = strictTranscript(true)
    mutate(records)
    assert.throws(() => analyze(records, strict))
  }
})

test('split controls validate operation counts and distinguish class construction from transfer', () => {
  const strict = { requirePostRound: true }
  for (const [mode, requests, fields] of [
    ['class-only', 9, { workerClassConstructors: 9 }],
    ['class-alias', 1, { workerClassConstructors: 1, workerClassAliases: 1 }],
    ['class-alias', 9, { workerClassConstructors: 9, workerClassAliases: 9 }],
    ['pending-class', 9, { workerClassConstructors: 9, workerClassAliases: 9, workerAsync: 9 }],
    ['pending-mixed', 9, { workerClassConstructors: 1, workerClassAliases: 1, workerAsync: 9 }],
    ['pending-waits', 9, { workerAsync: 9 }],
    ['pure-js', 9, { workerJSAsync: 9 }],
    ['sync-cgo', 9, { workerSync: 9 }],
    ['settled', 9, { workerAsync: 9 }]
  ]) {
    const records = strictTranscript()
    const probeKind = mode === 'class-alias' ? 'identity' : 'plain'
    Object.assign(records[0].settings, { mode, workerMode: mode, probeKind, requests, mainAddon: mode !== 'pure-js' })
    for (const { event, work } of records) {
      if (event !== 'round') continue
      Object.assign(work, { workerSync: 0, workerJSAsync: 0, workerAsync: 0, workerClassAliases: 0 })
      for (const [field, count] of Object.entries(fields)) work[field] = count * work.workers
    }
    const result = analyze(records, strict)
    assert.equal(result.probeKind, probeKind)
    assert.equal(result.requests, requests)
    if (fields.workerClassConstructors) {
      records[2].work.workerClassConstructors--
      assert.throws(() => analyze(records, strict))
      records[2].work.workerClassConstructors++
    }
    records[2].work.workerClassAliases++
    assert.throws(() => analyze(records, strict))
  }
})
