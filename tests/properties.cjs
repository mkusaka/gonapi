'use strict'

const assert = require('node:assert/strict')
const test = require('node:test')
const addon = require('../dist')

// Same cases on every platform. Override the unsigned seed to explore more.
const seed = Number(process.env.GONAPI_TEST_SEED ?? 0x1d1f4a35)
assert(Number.isInteger(seed) && seed > 0 && seed <= 0xffffffff)

function property(name, check) {
  test(`${name} (seed ${seed})`, () => {
    let state = seed
    function random(n) {
      state ^= state << 13
      state ^= state >>> 17
      state ^= state << 5
      return (state >>> 0) % n
    }
    for (let i = 0; i < 512; i++) {
      try {
        check(random, i)
      } catch (cause) {
        throw new Error(`Case ${i} failed. Repeat with GONAPI_TEST_SEED=${seed}`, { cause })
      }
    }
  })
}

// Exercise the space left after record/argument slots, the direct transfer
// threshold and heap-backed frames. Include both sides of each boundary.
const sizes = [0, 1, 7, 8, 9, 832, 992, 1024, 4096, 65536]
function size(random, i) {
  const base = sizes[i % sizes.length]
  return i < sizes.length ? base : Math.max(0, base + random(17) - 8)
}

function text(random, i) {
  const tail = ['a', '\0', 'ä', '雪', '😀', '\ufffd', '\ud800', '\udfff'][i % 8]
  const mixed = Array.from({ length: random(10) }, () =>
    String.fromCodePoint(random(0x110000))).join('') + tail
  const padding = 'x'.repeat(Math.max(0, size(random, i) - Buffer.byteLength(mixed)))
  return i % 2 ? padding + mixed : mixed + padding
}

property('strings match a UTF-8 round trip', (random, i) => {
  const input = text(random, i)
  assert.equal(addon.echo(input), Buffer.from(input, 'utf8').toString('utf8'))
})

property('record codecs preserve field types and UTF-8 byte lengths', (random, i) => {
  const id = i === 0 ? -2147483648 : i === 1 ? 2147483647 : random(2 ** 32) | 0
  const age = random(2 ** 32) | 0
  const score = (random(2 ** 32) | 0) / 128
  const active = Boolean(random(2))
  const name = text(random, i)
  const record = { id, age, score, active, name }
  assert.equal(addon.read(record), id + age + score + Buffer.byteLength(name) + Number(active))
  assert.deepEqual(addon.makeUser(id), { id, age: 31, score: 9.5, active: true, name: 'Alice' })
  const invalid = [id + 0.5, 2 ** 31, -2147483649, NaN, Infinity, String(id)]
  assert.throws(() => addon.read({ ...record, id: invalid[random(invalid.length)] }), TypeError)
})

property('offset views and owned slices return independent Buffers', (random, i) => {
  const offset = random(64)
  const n = size(random, i)
  const backing = new Uint8Array(offset + n + 1 + random(64))
  for (let j = 0; j < backing.length; j++) backing[j] = random(256)
  const before = backing.slice()
  const view = random(2) ? backing.subarray(offset, offset + n) : Buffer.from(backing.buffer, offset, n)
  const expected = Buffer.from(view)
  const owned = addon.copyBytes(view)
  const borrowed = addon.copyView(view)
  assert(Buffer.isBuffer(owned) && Buffer.isBuffer(borrowed))
  assert.deepEqual(owned, expected)
  assert.deepEqual(borrowed, expected)
  if (n) owned[0] ^= 0xff
  assert.deepEqual(backing, before)
  assert.deepEqual(borrowed, expected)
  backing.fill(0)
  assert.deepEqual(borrowed, expected)
  if (n) owned[0] ^= 0xff
  assert.deepEqual(owned, expected)
})
