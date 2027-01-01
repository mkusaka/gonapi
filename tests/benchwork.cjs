'use strict'
const assert = require('node:assert/strict')
const test = require('node:test')
const addon = require('../dist')

test('large record vectors retain ordering and independent fields', () => {
  for (const count of [0,1,8,31,32,64,1024,4096]) {
    const users = addon.makeMany(count)
    assert.equal(users.length, count)
    let total = 0
    for (let i = 0; i < count; i++) {
      assert.deepEqual(users[i], {id:i, age:31, score:9.5, active:true, name:'Alice'})
      total += i + 31 + 9.5 + 1 + 5
    }
    assert.equal(addon.readMany(users), total)
    if (count > 1) {
      users[0].name = 'changed'
      assert.equal(users[1].name,'Alice')
    }
  }
})

test('record vector strings cross inline and overflow arena boundaries losslessly', () => {
  const lengths = [0,1,7,8,31,32,63,64,1023,1024,2047,4095,4096]
  const endings = ['x', '\0', '雪', '😀', '\ufffd', '\ud800', '\udfff']
  const users = Array.from({ length: 257 }, (_, i) => ({
    id: i, age: -i, score: i / 8, active: i % 2 === 0,
    name: 'a'.repeat(lengths[i % lengths.length]) + endings[i % endings.length]
  }))
  assert.equal(addon.readMany(users), users.reduce((sum, user) =>
    sum + user.score + Number(user.active) + Buffer.byteLength(user.name), 0))
})

test('multi-megabyte transforms preserve ownership', () => {
  for (const size of [0,1,1023,1024,4095,4096,65536,1048576]) {
    const data = Buffer.alloc(size, 90)
    const out = addon.xorBytes(data)
    assert.deepEqual(out, Buffer.alloc(size, 0))
    assert.deepEqual(data, Buffer.alloc(size, 90))
    if (size) {
      out[0] = 1
      assert.equal(data[0],90)
    }
    addon.xorInPlace(data)
    assert.deepEqual(data, Buffer.alloc(size))
    addon.xorInPlace(data)
    assert.deepEqual(data, Buffer.alloc(size,90))
  }
})

test('throwing getter inside a vector leaves later calls intact', () => {
  const users = addon.makeMany(2048)
  const sentinel = new Error('synthetic getter failure')
  Object.defineProperty(users[1536], 'age', { get() { throw sentinel } })
  assert.throws(() => addon.readMany(users), error => error === sentinel)
  assert.equal(addon.readMany(addon.makeMany(100)), 9600)
})
