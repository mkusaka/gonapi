'use strict'

// Run each implementation in a separate process, so runtime thread pools and GC do not interfere.
const assert = require('node:assert/strict')
const { hrtime } = require('node:process')
const path = require('node:path')
const impl = process.argv[2] || ''
const i = impl.indexOf('=')
const label = i === -1 ? 'gonapi' : impl.slice(0,i)
assert(/^[a-z0-9-]+$/.test(label), 'invalid benchmark label')
const addon = require(path.resolve(i === -1 ? process.env.GONAPI_ADDON || path.join(__dirname, '../dist') : impl.slice(i+1)))
const now = hrtime.bigint
const widths = [1, 64]
const count = 1024
const rounds = 7
const probes = 128

function percentile(samples, fraction) {
  const sorted = samples.toSorted((a, b) => a - b)
  return Math.round(sorted[Math.ceil(sorted.length * fraction) - 1])
}

async function check() {
  const result = addon.doubleAsync(-21)
  assert(result instanceof Promise)
  assert.equal(await result, -42)
  const values = Array.from({ length: widths.at(-1) }, (_, i) => i - 32)
  assert.deepEqual(await Promise.all(values.map(x => addon.doubleAsync(x))), values.map(x => 2 * x))
}

async function run(width) {
  let sum = 0
  const start = now()
  if (width === 1) {
    for (let i = 0; i < count; i++) sum += await addon.doubleAsync(i)
  } else {
    for (let i = 0; i < count; i += width) {
      const pending = []
      for (let j = 0; j < width; j++) pending.push(addon.doubleAsync(i + j))
      for (const value of await Promise.all(pending)) sum += value
    }
  }
  const elapsed = Number(now() - start)
  assert.equal(sum, count * (count - 1))
  return elapsed / count
}

// Measure event-loop service separately so polling does not affect throughput.
// A probe may fire before the corresponding batch finishes. Drain both before
// starting another trial to keep concurrency bounded and reproducible.
async function probe(width) {
  const start = now()
  const tick = new Promise(resolve => setImmediate(() => resolve(Number(now() - start))))
  if (width) {
    const pending = []
    for (let i = 0; i < width; i++) pending.push(addon.doubleAsync(i))
    await Promise.all(pending)
  }
  return tick
}

async function main() {
  await check()
  const samples = new Map()
  for (const width of widths) {
    samples.set(width, [])
    await run(width)
  }
  for (let round = 0; round < rounds; round++) {
    for (const width of round % 2 ? widths.toReversed() : widths) {
      samples.get(width).push(await run(width))
    }
  }
  const latency = new Map([0, ...widths].map(width => [width, []]))
  for (let i = 0; i < probes; i++) {
    for (const [width, timings] of latency) timings.push(await probe(width))
  }
  console.log(JSON.stringify({ implementation: label, node: process.version, platform: process.platform, arch: process.arch }))
  for (const [width, timings] of samples) {
    console.log(JSON.stringify({ name: 'doubleAsync', width, count, rounds,
      medianNsPerCall: percentile(timings, 0.5), samplesNsPerCall: timings.map(Math.round) }))
  }
  for (const [width, timings] of latency) {
    console.log(JSON.stringify({ name: 'setImmediate', width, probes,
      p50Ns: percentile(timings, 0.5), p95Ns: percentile(timings, 0.95), p99Ns: percentile(timings, 0.99), maxNs: Math.max(...timings) }))
  }
}

main().catch(error => {
  console.error(error)
  process.exitCode = 1
})
