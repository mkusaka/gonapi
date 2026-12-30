'use strict'

const { after, before, test } = require('node:test')
const assert = require('node:assert/strict')
const { createHash } = require('node:crypto')
const { mkdtempSync, rmSync } = require('node:fs')
const { tmpdir } = require('node:os')
const { join } = require('node:path')
const { gunzipSync } = require('node:zlib')
const run = require('./run.cjs')(process.cwd(), 240_000)

const scratch = mkdtempSync(join(tmpdir(), 'gonapi-examples-'))
const cli = join(scratch, process.platform === 'win32' ? 'gonapi.exe' : 'gonapi')

before(() => run('go', ['build', '-trimpath', '-buildvcs=false', '-o', cli, './cmd/gonapi']))
after(() => rmSync(scratch, { recursive: true, force: true, maxRetries: 3 }))

function build(name, args = ['-source', './examples/' + name]) {
  const out = join(scratch, name)
  run(cli, ['build', '-out', out, ...args])
  return require(out)
}

test('binds an unmodified standard package by import path', () => {
  const strings = build('strings', ['-import', 'strings', '-include', 'TrimSpace,HasPrefix'])
  assert.deepEqual(Object.keys(strings).sort(), ['hasPrefix', 'trimSpace'])
  assert.equal(strings.trimSpace('\u3000日本語\t'), '日本語')
  assert.equal(strings.hasPrefix('日本語', '日本'), true)
})

test('named generic record round trips through concrete wrappers', () => {
  const { measure, contains } = build('generic')
  const bounds = measure([42, -6, 0])
  assert.deepEqual(bounds, { min: -6, max: 42 })
  assert.equal(contains(bounds, -6), true)
  assert.equal(contains(bounds, 43), false)
  assert.throws(() => measure([]), /empty input/)
})

test('CSV preserves quoted fields and nested arrays', () => {
  const { parse } = build('csv')
  assert.deepEqual(parse('name,city\r\n"Doe, Jane",東京\r\n'), [['name', 'city'], ['Doe, Jane', '東京']])
  assert.deepEqual(parse(''), [])
  assert.throws(() => parse('a,b\nc\n'), /wrong number of fields/)
})

test('asynchronous gzip round trips after the caller reuses its buffer', async () => {
  const { compress } = build('compression')
  const bytes = Buffer.alloc(64 * 1024, 0xab)
  const original = Buffer.from(bytes)
  const pending = compress(bytes)
  bytes.fill(0)
  const result = await pending
  assert(Buffer.isBuffer(result))
  assert.deepEqual(gunzipSync(result), original)
})

test('binary digest agrees with Node for empty and offset views', () => {
  const { digest } = build('digest')
  const data = Buffer.from([42, 0, 255, 127, 128])
  for (const input of [data, data.subarray(1), data.subarray(3, 3)]) {
    assert.equal(digest(input), createHash('sha256').update(input).digest('hex'))
  }
})
