'use strict'

const assert = require('node:assert/strict')
const { test } = require('node:test')
const { spawnSync } = require('node:child_process')
const { writeFileSync, readFileSync, mkdtempSync, mkdirSync, rmSync } = require('node:fs')
const { join } = require('node:path')
const { tmpdir } = require('node:os')
const { createSet, readSet, loaderFiles } = require('./archives.cjs')

test('multi-host archive assembly preserves original tarballs and rejects incompatible lanes', () => {
  const root = mkdtempSync(join(tmpdir(), 'gonapi-assemble-test-'))
  const names = ['linux-x64-gnu', 'darwin-arm64']
  const files = loaderFiles.filter(name => name !== 'package.json')
  try {
    function fixture(path, targets, declaration = 'declare const x: number') {
      const dir = join(root, path)
      mkdirSync(join(dir, 'main'), { recursive: true })
      const meta = { name: '@gonapi-test/fixture', version: '0.1.0', main: 'index.js', files, optionalDependencies: {} }
      for (const target of targets) {
        const native = { name: meta.name + '-' + target, version: meta.version, main: 'addon.node',
          files: ['addon.node', 'THIRD-PARTY-NOTICES.txt'], os: [target.split('-')[0]], cpu: [target.split('-')[1]] }
        meta.optionalDependencies[native.name] = native.version
        const platform = join(dir, target)
        mkdirSync(platform)
        writeFileSync(join(platform, 'package.json'), JSON.stringify(native))
        writeFileSync(join(platform, 'THIRD-PARTY-NOTICES.txt'), 'notice')
        writeFileSync(join(platform, 'addon.node'), 'synthetic binary ' + target)
      }
      writeFileSync(join(dir, 'main', 'package.json'), JSON.stringify(meta))
      for (const file of files) {
        writeFileSync(join(dir, 'main', file), file === 'index.d.ts' ? declaration :
          file === 'index.js' ? targets.join(',') : file === 'THIRD-PARTY-NOTICES.txt' ? 'notice' : 'fixture')
      }
      return dir
    }
    const loaderDir = join(root, 'loader')
    const command = (script, args) => spawnSync(process.execPath, [join(__dirname, script), ...args], { encoding: 'utf8', timeout: 90_000 })
    assert.equal(command('archives.cjs', ['--loader', fixture('full', names), loaderDir]).status, 0)
    const parts = names.map((target, index) => {
      const output = join(root, 'part-' + index)
      createSet(fixture('fixture-' + index, [target]), output)
      return output
    })
    const output = join(root, 'assembled')
    assert.equal(command('assemble.cjs', [loaderDir, output, ...parts]).status, 0)
    const records = readSet(output)
    assert.equal(records.length, 3)
    for (const part of parts) {
      const original = readSet(part).find(record => record.folder !== 'main')
      assert.deepEqual(readFileSync(join(output, original.filename)), readFileSync(original.tarball))
    }
    // A different declaration is valid npm input but invalid for the graph.
    const different = join(root, 'different')
    createSet(fixture('different-source', [names[1]], 'declare const x: string'), different)
    assert.notEqual(command('assemble.cjs', [loaderDir, join(root, 'rejected'), parts[0], different]).status, 0)
    assert.notEqual(command('assemble.cjs', [loaderDir, join(root, 'duplicate'), parts[0], parts[0]]).status, 0)
  } finally {
    rmSync(root, { recursive: true, force: true })
  }
})
