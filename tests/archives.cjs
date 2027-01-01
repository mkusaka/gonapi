'use strict'

// Create exact npm archives on the build host, then validate their identity
// again before testing them on a destination host.
const assert = require('node:assert/strict')
const { createHash } = require('node:crypto')
const { mkdirSync, readdirSync, readFileSync, writeFileSync } = require('node:fs')
const { basename, join, resolve } = require('node:path')

const digest = (algorithm, bytes, encoding = 'hex') => createHash(algorithm).update(bytes).digest(encoding)
const json = file => JSON.parse(readFileSync(file, 'utf8'))
const metadata = ['package.json', 'THIRD-PARTY-NOTICES.txt']
const loaderFiles = [...metadata, 'index.js', 'index.mjs', 'index.d.ts',
  'stream.cjs', 'stream.mjs', 'stream.d.cts', 'stream.d.mts'].sort()
const binaryFiles = [...metadata, 'addon.node'].sort()

function createSet(root, destination) {
  root = resolve(root)
  destination = resolve(destination)
  mkdirSync(destination, { recursive: true })
  assert.equal(readdirSync(destination).length, 0, 'archive directory must be empty')
  const run = require('./run.cjs')(destination)
  const main = json(join(root, 'main', 'package.json'))
  const targets = readdirSync(root, { withFileTypes: true })
    .filter(entry => entry.isDirectory() && entry.name !== 'main').map(entry => entry.name).sort()
  assert.equal(Object.keys(main.optionalDependencies).length, targets.length)
  assert(targets.length > 0)
  const records = []
  for (const folder of ['main', ...targets]) {
    const path = join(root, folder)
    const meta = json(join(path, 'package.json'))
    const loader = folder === 'main'
    assert.equal(meta.version, main.version)
    if (!loader) {
      assert.equal(meta.name, main.name + '-' + folder)
      assert.equal(main.optionalDependencies[meta.name], meta.version)
    }
    const [pkg] = JSON.parse(run('npm', ['pack', path, '--json', '--ignore-scripts', '--offline']))
    assert.equal(pkg.name, meta.name)
    assert.equal(pkg.version, meta.version)
    const expected = [...(loader ? loaderFiles : binaryFiles)]
    if (meta.files.includes('LICENSE')) expected.push('LICENSE')
    assert.deepEqual(pkg.files.map(file => file.path).sort(), expected.sort())
    assert.equal(basename(pkg.filename), pkg.filename)
    const bytes = readFileSync(join(destination, pkg.filename))
    const sha256 = digest('sha256', bytes)
    const integrity = 'sha512-' + digest('sha512', bytes, 'base64')
    assert.equal(pkg.integrity, integrity)
    const nativeSha256 = loader ? undefined : digest('sha256', readFileSync(join(path, 'addon.node')))
    records.push({ folder, meta, filename: pkg.filename, sha256, integrity, shasum: digest('sha1', bytes), nativeSha256 })
  }
  writeFileSync(join(destination, 'archives.json'), JSON.stringify(records, null, 2) + '\n')
  return records
}

function readSet(destination) {
  destination = resolve(destination)
  const records = json(join(destination, 'archives.json'))
  assert(Array.isArray(records) && records.length > 1)
  const root = records.find(record => record.folder === 'main')
  assert(root && root.meta.optionalDependencies)
  assert.equal(new Set(records.map(record => record.folder)).size, records.length)
  assert.equal(new Set(records.map(record => record.meta.name)).size, records.length)
  assert.equal(Object.keys(root.meta.optionalDependencies).length, records.length - 1)
  for (const record of records) {
    assert.match(record.filename, /^[A-Za-z0-9._-]+\.tgz$/)
    const bytes = readFileSync(join(destination, record.filename))
    assert.equal(digest('sha256', bytes), record.sha256)
    assert.equal('sha512-' + digest('sha512', bytes, 'base64'), record.integrity)
    assert.equal(digest('sha1', bytes), record.shasum)
    if (record !== root) {
      assert.equal(root.meta.optionalDependencies[record.meta.name], root.meta.version)
      assert.match(record.nativeSha256, /^[a-f0-9]{64}$/)
    }
    record.tarball = join(destination, record.filename)
  }
  return records
}

if (require.main === module) {
  try {
    assert.equal(process.argv.length, 4, 'usage: node tests/archives.cjs PACKAGE_DIR ARCHIVE_DIR')
    const records = createSet(process.argv[2], process.argv[3])
    console.log('Packed and checked', records.length, 'npm archives')
  } catch (error) {
    console.error('Archive validation failed:', error.code || error.name)
    process.exitCode = 1
  }
}

module.exports = { createSet, readSet, digest }
