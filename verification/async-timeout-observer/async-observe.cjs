'use strict'

// Diagnostic only. Do not use this observer or its output to qualify an addon.
const { performance } = require('node:perf_hooks')
const { writeSync } = require('node:fs')
const counts = ['admitted', 'setupRejected', 'delivered', 'failed']
const gauges = ['pending', 'running', 'waiting', 'maxPending', 'maxConcurrency', 'maxInputBytes']

function readStats(addon) {
  try {
    const value = addon.$gonapi.stats()
    const result = {}
    for (const key of counts) {
      if (typeof value[key] !== 'bigint' || value[key] < 0n) return null
      result[key] = value[key].toString()
    }
    for (const key of gauges) {
      if (!Number.isSafeInteger(value[key]) || value[key] < 0) return null
      result[key] = value[key]
    }
    return result
  } catch {
    // Never log arbitrary exception messages, paths, args, or environment.
    return null
  }
}

function deltaStats(start, current) {
  if (!start || !current) return null
  return Object.fromEntries(counts.map(key => [key, (BigInt(current[key]) - BigInt(start[key])).toString()]))
}

function createObserver(addon, {
  now = () => performance.now(),
  sink = record => writeSync(2, 'gonapi-async-observation ' + JSON.stringify(record) + '\n'),
  schedule = callback => setInterval(callback, 10_000).unref(),
  cancel = timer => clearInterval(timer),
  stalledMs = 10_000,
} = {}) {
  let round = 0
  let active = null
  let timer = null
  function emit(record) {
    try { sink(record) } catch { /* Never change the official watchdog result. */ }
  }
  function inspect(reason) {
    if (!active) return
    const at = now()
    const record = {
      schema: 1, reason, round,
      phaseElapsedMs: Math.round(at - active.phaseStart),
      expected: active.expected, submitted: active.submitted,
      validated: active.validated, completedBatches: active.completedBatches,
      batchOffset: active.offset, batchSize: active.size,
      batchState: active.state,
      batchElapsedMs: active.batchStart === null ? null : Math.round(at - active.batchStart),
      phaseBaseline: active.baseline,
    }
    // If the native stats call itself stalls, a supervisor can still see this
    // line. Neither the JS observer nor the original watchdog can detect a
    // completely stalled event loop from inside that same event loop.
    emit({ ...record, event: 'stats-read-start' })
    const snapshot = readStats(addon)
    emit({
      ...record, event: 'stats-read-end',
      statsAvailable: snapshot !== null, snapshot,
      phaseDelta: deltaStats(active.baseline, snapshot),
    })
  }
  function end() {
    if (timer !== null) cancel(timer)
    timer = null
    active = null
  }
  function tick() {
    if (active && active.state === 'awaiting' && now() - active.batchStart >= stalledMs)
      inspect('async-batch-stalled')
  }
  return {
    setRound(n) { round = n },
    begin(expected) {
      end()
      active = { phaseStart: now(), expected, submitted: 0, validated: 0, completedBatches: 0,
        batchStart: null, offset: null, size: null, state: 'between-batches', baseline: readStats(addon) }
      timer = schedule(tick)
    },
    batchStarting(offset, size) {
      if (!active) return
      active.batchStart = now()
      active.offset = offset
      active.size = size
      active.state = 'submitting'
    },
    batchSubmitted(size) {
      if (!active) return
      active.submitted += size
      active.state = 'awaiting'
    },
    batchResolved() {
      if (active) active.state = 'validating'
    },
    batchValidated(size) {
      if (!active) return
      active.validated += size
      active.completedBatches++
      active.state = 'between-batches'
    },
    end,
    timeout(phase, source) {
      if (phase === 'async') inspect(source === 'warmup' ? 'warmup-watchdog' : 'round-watchdog')
    },
    failure(phase) {
      if (phase === 'async') inspect('exercise-failure')
    },
  }
}
module.exports = { createObserver, readStats, deltaStats }
