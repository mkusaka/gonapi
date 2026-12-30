'use strict'

const { createHash } = require('node:crypto')
const { readFileSync } = require('node:fs')

const dayMs = 24 * 60 * 60 * 1000
const budgetMiB = 256
const mib = 1024 * 1024

// Check the recorded measurements only. JSONL cannot attest to how it was produced.
function inspect(report, countsOnly = false) {
  const lines = report.toString('utf8').split(/\r?\n/)
  if (lines.at(-1) === '') lines.pop()

  function record(index) {
    try {
      const data = JSON.parse(lines[index])
      if (data && typeof data === 'object' && !Array.isArray(data)) return data
    } catch {}
    throw Error(`line ${index + 1}: expected one JSON object`)
  }

  function memory(data, index) {
    for (const field of ['rss', 'heapTotal', 'heapUsed', 'external', 'arrayBuffers']) {
      if (!Number.isSafeInteger(data?.[field]) || data[field] < 0) {
        throw Error(`line ${index + 1}: invalid ${field}`)
      }
    }
    if (data.rss === 0 || data.heapTotal < data.heapUsed) {
      throw Error(`line ${index + 1}: inconsistent memory sample`)
    }
  }

  const first = record(0)
  if (!first.warmup || Object.keys(first).length !== 1) throw Error('expected initial warmup')
  memory(first.warmup, 0)
  let peakRss = first.warmup.rss
  let last
  for (let i = 1; i < lines.length; i++) {
    const sample = record(i)
    const fail = reason => { throw Error(`line ${i + 1}: ${reason}`) }
    if (sample.round !== i || 'warmup' in sample) fail('expected consecutive rounds')
    if (sample.sync !== 1000000 * i || sample.async !== 100000 * i || sample.workers !== 100 * i) {
      fail('unexpected cumulative sync, async or worker count')
    }
    const gap = sample.elapsedMs - (last?.elapsedMs ?? 0)
    // The first elapsed time also includes a separately guarded warmup.
    if (!Number.isSafeInteger(sample.elapsedMs) || gap <= 0 || gap > (i === 1 ? 240000 : 120000)) {
      fail('invalid time or excessive gap between samples')
    }
    memory(sample, i)
    const growth = (sample.rss - first.warmup.rss) / mib
    if (growth !== sample.growthMiB) fail('inconsistent RSS delta')
    if (growth > budgetMiB) fail('RSS budget exceeded')
    peakRss = Math.max(peakRss, sample.rss)
    last = sample
  }

  if (!last || last.round < 10) throw Error('at least ten full rounds required')
  if (!countsOnly && last.elapsedMs < dayMs) throw Error('less than 24 hours recorded')
  return {
    profile: countsOnly ? 'counts-and-memory' : '24h',
    sha256: createHash('sha256').update(report).digest('hex'),
    rounds: last.round, elapsedMs: last.elapsedMs,
    sync: last.sync, async: last.async, workers: last.workers,
    budgetMiB, initialRss: first.warmup.rss, peakRss, finalRss: last.rss,
    peakGrowthMiB: (peakRss - first.warmup.rss) / mib, finalGrowthMiB: last.growthMiB
  }
}

if (require.main === module) {
  try {
    const args = process.argv.slice(2)
    const countsOnly = args[0] === '--counts-only'
    if (countsOnly) args.shift()
    if (args.length !== 1 || args[0].startsWith('-')) {
      throw Error('usage: node verification/candidate.cjs [--counts-only] lifecycle.jsonl')
    }
    let report
    try { report = readFileSync(args[0]) } catch { throw Error('could not read report') }
    console.log(JSON.stringify(inspect(report, countsOnly)))
  } catch (error) {
    console.error(error.message)
    process.exitCode = 1
  }
}

module.exports = { inspect }
