'use strict'

const assert = require('node:assert/strict')
const test = require('node:test')
const addon = require(process.argv[2] || '../dist-advanced')

test('optional fields, nested maps, aligned storage and UTF-8 overflow', () => {
  const attributes = { ['__proto__']: Buffer.from([1]), z: Buffer.alloc(0) }
  for (let n = 0; n < 1050; n++) {
    const labels = ['a'.repeat(n) + '😀', '雪\0', 'x'.repeat(3000)]
    const user = { labels, maybe: n % 2 ? n : null, attributes }
    assert.deepEqual(addon.list([user]), [{ ...user, yes: false }])
  }
  assert.throws(() => addon.list([{ labels: [], attributes, yes: 'true' }]), TypeError)
})

test('fixed arrays, variadics and exact bigint bounds', () => {
  assert.equal(addon.big(2n ** 61n), 2n ** 61n)
  assert.throws(() => addon.big(2n ** 63n), TypeError)
  assert.equal(addon.sum(), 0)
  assert.equal(addon.sum(2, 3, 4), 9)
  assert.throws(() => addon.sum(1, 1.5), TypeError)
  const pair = [Float32Array.of(1, 2), Float32Array.of(4)]
  assert.deepEqual(addon.echoArray(pair), pair)
  assert.throws(() => addon.echoArray([pair[0]]), TypeError)
  assert.throws(() => addon.echoArray([pair[0], Uint8Array.of(4)]), TypeError)
})

test('only synchronous direct views borrow memory', async () => {
  const b = Uint8Array.of(1, 2, 3)
  const copy = addon.view(b.subarray(1))
  assert.deepEqual(b, Uint8Array.of(1, 42, 3))
  const pending = addon.snapshot(b)
  b[1] = 12
  assert.equal((await pending)[1], 42)
  assert.equal(copy[0], 42)
})

test('classes validate receivers and retain an instance across async work', async () => {
  const label = new addon.Label('hello')
  assert.equal(label.text(), 'hello')
  assert.throws(() => addon.Accumulator(0), TypeError)
  assert.throws(() => addon.Label.prototype.text.call({}), TypeError)
  assert.throws(() => addon.Accumulator.prototype.increment.call(label, 1), TypeError)
  const pending = new addon.Accumulator(12).increment(10)
  global.gc?.()
  assert.equal(await pending, 22)
})

test('panic details stay private on both call paths', async () => {
  assert.throws(() => addon.panic(), { message: 'panic in Go callback' })
  await assert.rejects(addon.panicAsync(), { message: 'panic in Go callback' })
})

test('large synchronous results retain string semantics and copy buffer views', () => {
  const basic = require(process.argv[3] || '../dist')
  for (const n of [0, 1, 991, 992, 993, 1023, 1024, 1025, 65536, 262144]) {
    for (const suffix of ['', '\uD800', '\0', '😀']) {
      const text = 'a'.repeat(n) + suffix
      assert.equal(basic.echo(text), Buffer.from(text).toString())
    }
    const input = Buffer.alloc(n, 42)
    const owned = basic.copyBytes(input)
    const borrowed = basic.copyView(input)
    input.fill(0)
    assert.deepEqual(owned, Buffer.alloc(n, 42))
    assert.deepEqual(borrowed, owned)
  }
})

test('early goroutine exits and cleanup exceptions reject only their own call', async () => {
  const marker = new Error('cleanup failed')
  const signal = {
    aborted: false,
    addEventListener() {},
    removeEventListener() { throw marker }
  }
  await Promise.all([
    assert.rejects(addon.exitAsync(), { message: 'Go callback exited' }),
    assert.rejects(addon.snapshot(Uint8Array.of(1), { signal }), error => error === marker),
    addon.snapshot(Uint8Array.of(2)).then(value => assert.equal(value[0], 2))
  ])
})

test('later getters cannot invalidate earlier typed-array snapshots', () => {
  const first = Float32Array.of(7)
  const pair = [first, null]
  Object.defineProperty(pair, '1', {
    get() {
      structuredClone(first.buffer, { transfer: [first.buffer] })
      return Float32Array.of(8)
    }
  })
  assert.deepEqual(addon.echoArray(pair), [Float32Array.of(7), Float32Array.of(8)])
  assert.equal(first.byteLength, 0)
})
