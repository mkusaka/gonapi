'use strict'

const { after, before, test } = require('node:test')
const assert = require('node:assert/strict')
const { existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } = require('node:fs')
const { tmpdir } = require('node:os')
const { join } = require('node:path')
const run = require('./run.cjs')(process.cwd(), 240_000)

const scratch = mkdtempSync(join(tmpdir(), 'gonapi-examples-'))
const cli = join(scratch, process.platform === 'win32' ? 'gonapi.exe' : 'gonapi')

before(() => run('go', ['build', '-buildvcs=false', '-o', cli, './cmd/gonapi']))
after(() => rmSync(scratch, { recursive: true, force: true, maxRetries: 3 }))

function consume(name, check, args = ['-source', './examples/' + name]) {
  const out = join(scratch, name)
  run(cli, ['build', '-out', out, ...args])
  // Native Go libraries stay loaded until process exit. Load each example
  // in a separate consumer so Windows can remove the temporary binary
  // after it exits, without changing native library lifetime semantics.
  const script = `
    'use strict'
    const assert = require('node:assert/strict')
    const { createHash } = require('node:crypto')
    const { gunzipSync } = require('node:zlib')
    Promise.resolve().then(() => (${check})(require(process.argv[1])))
      .then(() => console.log('example consumer passed'))
      .catch(error => {
        console.error(error?.code || error?.name || 'example consumer failed')
        process.exitCode = 1
      })
  `
  assert.equal(run(process.execPath, ['-e', script, out]).trim(), 'example consumer passed')
}

test('binds an unmodified standard package by import path', () => consume('strings', strings => {
  assert.deepEqual(Object.keys(strings).sort(), ['hasPrefix', 'trimSpace'])
  assert.equal(strings.trimSpace('\u3000日本語\t'), '日本語')
  assert.equal(strings.hasPrefix('日本語', '日本'), true)
}, ['-import', 'strings', '-include', 'TrimSpace,HasPrefix']))

test('named generic record round trips through concrete wrappers', () => consume('generic', ({ measure, contains }) => {
  const bounds = measure([42, -6, 0])
  assert.deepEqual(bounds, { min: -6, max: 42 })
  assert.equal(contains(bounds, -6), true)
  assert.equal(contains(bounds, 43), false)
  assert.throws(() => measure([]), /empty input/)
}))

test('CSV preserves quoted fields and nested arrays', () => consume('csv', ({ parse }) => {
  assert.deepEqual(parse('name,city\r\n"Doe, Jane",東京\r\n'), [['name', 'city'], ['Doe, Jane', '東京']])
  assert.deepEqual(parse(''), [])
  assert.throws(() => parse('a,b\nc\n'), /wrong number of fields/)
}))

test('asynchronous gzip round trips after the caller reuses its buffer', () => consume('compression', async ({ compress }) => {
  const bytes = Buffer.alloc(64 * 1024, 0xab)
  const original = Buffer.from(bytes)
  const pending = compress(bytes)
  bytes.fill(0)
  const result = await pending
  assert(Buffer.isBuffer(result))
  assert.deepEqual(gunzipSync(result), original)
}))

test('binary digest agrees with Node for empty and offset views', () => consume('digest', ({ digest }) => {
  const data = Buffer.from([42, 0, 255, 127, 128])
  for (const input of [data, data.subarray(1), data.subarray(3, 3)]) {
    assert.equal(digest(input), createHash('sha256').update(input).digest('hex'))
  }
}))

test('ordinary Go reader exposes cancellable pulls and independently owned chunks', () => consume('io', async ({ Reader }) => {
  const input = Buffer.from('abcdef')
  const reader = new Reader(input)
  input.fill(0)
  try {
    await assert.rejects(reader.read(0), { code: 'ERR_READER_LIMIT' })
    const controller = new AbortController()
    controller.abort()
    await assert.rejects(reader.read(2, { signal: controller.signal }), { name: 'AbortError', code: 'ABORT_ERR' })
    const [first, done] = await reader.read(3)
    assert.equal(done, false)
    assert(Buffer.isBuffer(first))
    assert.equal(first.toString(), 'abc')
    first.fill(0)
    const [second, finished] = await reader.read(3)
    assert.equal(finished, false)
    assert.equal(second.toString(), 'def')
    assert.deepEqual(await reader.read(3), [Buffer.alloc(0), true])
    reader.close()
    reader.close()
    await assert.rejects(reader.read(3), { code: 'ERR_READER_CLOSED' })
  } finally {
    reader.close()
    reader.dispose()
  }
}))

test('a new project honors config, replaces generated files and protects edits', () => {
  const project = join(scratch, 'sample project')
  run(cli, ['new', project])
  const invoke = require('./run.cjs')(project, 240_000)
  const read = file => readFileSync(join(project, file), 'utf8')
  const write = (file, text) => writeFileSync(join(project, file), text)
  const has = file => existsSync(join(project, file))
  const command = (...args) => invoke(cli, args)
  assert.match(read('gonapi.toml'), /\[package\]/)
  assert.match(read('addon.go'), /func Add\(/)
  assert.throws(() => command('init'))

  write('extra.go', `//go:build extra

package addon

func Twice(n int32) int32 { return n * 2 }
`)
  write('gonapi.toml', `[package]
name = "@example/math"
version = "0.2.0-rc.1"
source = "."

[build]
tags = ["extra"]
napi_version = 8

[exports]
include = ["Add", "Twice"]
`)
  const api = command('explain', '-offline')
  assert.match(api, /function twice\(n: number\): number/)
  assert.doesNotMatch(command('explain', '-offline', '-include', 'Add'), /twice/)
  command('gen', '-offline')
  assert.equal(read('dist/index.d.ts'), api)
  assert(has('dist/generated/binding.go'))
  assert(has('dist/generated/binding.c'))
  assert(!has('dist/addon.node'))

  command('build', '-offline')
  assert(!has('dist/generated'))
  assert.equal(read('dist/index.d.ts'), api)
  const manifest = JSON.parse(read('dist/package.json'))
  assert.equal(manifest.name, '@example/math')
  assert.equal(manifest.version, '0.2.0-rc.1')
  invoke(process.execPath, ['-e', "const m = require('./dist'); if (m.add(m.twice(20), 2) !== 42) process.exit(1)"])

  write('dist/index.d.ts', '// edited')
  assert.throws(() => command('clean'))
  assert.equal(read('dist/index.d.ts'), '// edited')
  write('dist/index.d.ts', api)
  command('clean')
  assert(!has('dist'))
  assert(has('addon.go'))
})
