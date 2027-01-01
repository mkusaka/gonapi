'use strict'
const assert = require('node:assert/strict')
const { test } = require('node:test')
const { numbers, observer } = require('./allocator.cjs')
const config = { mode: 'require-only', smaps: true, mainAddon: true }
const sidecar = { sample: () => ({ arena: 10n, uordblks: 9n, fordblks: 1n, hblkhd: 22n }) }
const addon = { $gonapi: { goMemory() {
  return { HeapAlloc: 3n, HeapInuse: 4n, HeapIdle: 8n, HeapReleased: 7n, StackInuse: 6n,
    HeapObjects: 2n, NumGoroutine: 5n }
} } }

test('lossless nonnegative BigInt fields only', () => {
  assert.deepEqual(numbers({ sample: 0n }, ['sample']), { sample: 0 })
  for (const sample of [0, null, undefined, -1n, 9007199254740992n]) {
    assert.throws(() => numbers({ sample }, ['sample']))
  }
})

test('plain and instrumented controls cannot be swapped', () => {
  assert.throws(() => observer(sidecar, false)(addon, config))
  assert.throws(() => observer(sidecar, true)({}, config))
  assert.throws(() => observer(sidecar, true)(addon, { ...config, mode: 'full' }))
  assert.throws(() => observer(sidecar, false)(null, { ...config, mode: 'bare' }))
  const bare = observer(sidecar, false)(null, { ...config, mode: 'bare', mainAddon: false })
  assert.deepEqual(bare.sample(), { glibc: { arena: 10, uordblks: 9, fordblks: 1, hblkhd: 22 }, go: null })
  const observed = observer(sidecar, true)(addon, config)
  assert.deepEqual(observed.sample().go, { HeapAlloc: 3, HeapInuse: 4, HeapIdle: 8, HeapReleased: 7,
    StackInuse: 6, HeapObjects: 2, NumGoroutine: 5 })
})
