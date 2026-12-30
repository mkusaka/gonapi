'use strict'

const assert = require('node:assert/strict')
const { resolve } = require('node:path')
const { cpus } = require('node:os')

const usage = 'Usage: node benchmarks/transfers.cjs BASELINE CANDIDATE [BYTES]'
const args = process.argv.slice(2)
if (args.length === 1 && args[0] === '--help') {
  console.log(usage)
  console.log('Supply two builds of examples/advanced. BYTES defaults to 65536.')
  process.exit(0)
}
const size = Number(args[2] ?? 65536)
if (args.length < 2 || args.length > 3 || !Number.isSafeInteger(size) ||
    size < 16 || size > 16777216 || size % 8 !== 0) {
  console.error(usage)
  console.error('BYTES must be a multiple of 8 from 16 through 16777216.')
  process.exit(2)
}

function load(label, path) {
  try {
    return require(resolve(path))
  } catch {
    throw new Error('Cannot load ' + label + ' as a native advanced fixture')
  }
}

const baseline = load('baseline', args[0])
const candidate = load('candidate', args[1])
assert.notEqual(baseline, candidate, 'Supply independent native modules')
const count = Math.max(4, Math.min(8192, Math.floor(4194304 / size)))
const rounds = 12
const cases = [
  { name: 'setFirst', type: Uint8Array, value: 9, run: (m, input) => m.setFirst(input, 9) },
  { name: 'view', type: Uint8Array, value: 42, run: (m, input) => m.view(input) },
  { name: 'doubles', type: Float64Array, value: 7, run: (m, input) => m.doubles(input) }
]

function prepare(module, operation) {
  const { name, type, value, run } = operation
  assert.equal(typeof module[name], 'function', 'Missing advanced export ' + name)
  const storage = new type(size / type.BYTES_PER_ELEMENT + 2).fill(7)
  const input = storage.subarray(1, -1)
  const result = run(module, input)
  assert.equal(result.constructor, name === 'setFirst' ? Buffer : type)
  const expected = name === 'setFirst' ? Buffer.alloc(size, 7) : new type(input.length).fill(7)
  expected[0] = value
  assert.deepEqual(result, expected)
  const expectedInput = new type(storage.length).fill(7)
  if (name === 'view') expectedInput[1] = 42
  assert.deepEqual(storage, expectedInput)
  input.fill(0)
  assert.deepEqual(result, expected, 'Output aliases the input')
  input.fill(7)
  return () => run(module, input)
}

// Median and medians of the lower and upper halves of the 12 sample means.
function stats(times) {
  const sorted = times.toSorted((a, b) => a - b)
  const middle = n => (sorted[n - 1] + sorted[n]) / 2
  const median = middle(6)
  const display = Math.round(median) + ' [' + Math.round(middle(3)) + ', ' + Math.round(middle(9)) + ']'
  return { median, display }
}

function compare(operation, calls) {
  const samples = [[], []]
  for (let round = 0; round < rounds + 4; round++) {
    for (let turn = 0; turn < 2; turn++) {
      const id = (round + turn) % 2
      const call = calls[id]
      let sum = 0
      const start = process.hrtime.bigint()
      for (let i = 0; i < count; i++) sum += call()[0]
      const ns = Number(process.hrtime.bigint() - start) / count
      assert.equal(sum, count * operation.value)
      if (round >= 4) samples[id].push(ns)
    }
  }
  const [before, after] = samples.map(stats)
  const wins = samples[1].filter((ns, i) => ns < samples[0][i]).length
  return [operation.name, before.display, after.display,
    (before.median / after.median).toFixed(3), wins + '/' + rounds].join(' | ')
}

const prepared = cases.map(op => [prepare(baseline, op), prepare(candidate, op)])
console.log(process.version, process.platform, process.arch, cpus()[0]?.model || '')
console.log(size, 'bytes per call,', count, 'calls per sample, median [Q1, Q3] in ns/call')
console.log('Case | Baseline | Candidate | Baseline / candidate | Candidate wins')
console.log('--- | ---: | ---: | ---: | ---:')
for (const [i, operation] of cases.entries()) console.log(compare(operation, prepared[i]))
