'use strict'

// Assemble one versioned split package graph from independently built target
// archives. Never re-pack the native archives or rewrite their metadata.
const assert = require('node:assert/strict')
const { spawnSync } = require('node:child_process')
const { copyFileSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync, writeFileSync } = require('node:fs')
const { join, resolve } = require('node:path')
const { tmpdir } = require('node:os')
const { readSet, verifyRecord, loaderFiles, digest } = require('./archives.cjs')
const json = file => JSON.parse(readFileSync(file, 'utf8'))

function assemble(loaderDir, destination, partials) {
  loaderDir = resolve(loaderDir)
  destination = resolve(destination)
  const { main, targets } = json(join(loaderDir, 'loader.json'))
  verifyRecord(loaderDir, main)
  const { optionalDependencies: fullDeps, ...mainMeta } = main.meta
  assert.equal(main.folder, 'main')
  assert.equal(Object.keys(fullDeps).length, Object.keys(targets).length)
  const scratch = mkdtempSync(join(tmpdir(), 'gonapi-assemble-'))
  try {
    const member = (archive, path) => {
      const result = spawnSync('tar', ['-xOzf', archive, 'package/' + path], { cwd: scratch, timeout: 90_000, maxBuffer: 128 * 1024 * 1024 })
      assert.equal(result.status, 0, 'archive member unavailable')
      return result.stdout
    }
    const full = join(loaderDir, main.filename)
    assert.deepEqual(JSON.parse(member(full, 'package.json')), main.meta)
    const commonFiles = loaderFiles.filter(file => file !== 'index.js' && file !== 'package.json')
    if (main.meta.files.includes('LICENSE')) commonFiles.push('LICENSE')
    const files = new Map(commonFiles.map(file => [file, member(full, file)]))
    const native = new Map()
    for (const partial of partials) {
      const records = readSet(partial)
      const root = records.find(record => record.folder === 'main')
      const { optionalDependencies, ...partialMeta } = root.meta
      assert.deepEqual(partialMeta, mainMeta)
      assert.deepEqual(JSON.parse(member(root.tarball, 'package.json')), root.meta)
      for (const file of commonFiles) {
        assert.deepEqual(member(root.tarball, file), files.get(file), 'partial loaders have different declarations or shared files')
      }
      for (const record of records.filter(r => r !== root)) {
        assert(!native.has(record.folder), 'duplicated native target')
        assert.deepEqual(record.meta, targets[record.folder], 'platform metadata must match the full loader plan')
        assert.equal(fullDeps[record.meta.name], record.meta.version)
        assert.equal(optionalDependencies[record.meta.name], record.meta.version)
        assert.deepEqual(JSON.parse(member(record.tarball, 'package.json')), record.meta)
        assert.equal(digest('sha256', member(record.tarball, 'addon.node')), record.nativeSha256)
        for (const file of ['THIRD-PARTY-NOTICES.txt', ...(main.meta.files.includes('LICENSE') ? ['LICENSE'] : [])]) {
          assert.deepEqual(member(record.tarball, file), files.get(file), 'platform notice or license differs')
        }
        native.set(record.folder, record)
      }
    }
    assert.deepEqual([...native.keys()].sort(), Object.keys(targets).sort(), 'missing native target')
    mkdirSync(destination, { recursive: true })
    assert.equal(readdirSync(destination).length, 0, 'destination must be empty')
    copyFileSync(full, join(destination, main.filename))
    const records = [main]
    for (const target of [...native.keys()].sort()) {
      const { tarball, ...record } = native.get(target)
      copyFileSync(tarball, join(destination, record.filename))
      records.push(record)
    }
    writeFileSync(join(destination, 'archives.json'), JSON.stringify(records, null, 2) + '\n')
    readSet(destination)
    console.log('Assembled and verified exact archives for', native.size, 'native targets')
  } finally {
    rmSync(scratch, { recursive: true, force: true })
  }
}

try {
  assert(process.argv.length >= 6, 'usage: node tests/assemble.cjs LOADER_DIR OUT_DIR PART_A PART_B')
  assemble(process.argv[2], process.argv[3], process.argv.slice(4))
} catch (error) {
  console.error('Archive assembly failed:', error.code || error.name)
  process.exitCode = 1
}
