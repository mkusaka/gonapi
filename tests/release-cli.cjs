'use strict'

// Execute the exact CLI archive transferred from the release build host. No Go
// or C compiler is needed for these commands.
const assert = require('node:assert/strict')
const { readFileSync, mkdtempSync, rmSync, readdirSync } = require('node:fs')
const { join, resolve } = require('node:path')
const { tmpdir } = require('node:os')
const { digest } = require('./archives.cjs')
const root = resolve(process.argv[2])
const manifest = JSON.parse(readFileSync(join(root, 'cli-archives.json'), 'utf8'))
assert.match(manifest.revision, /^(?:[a-f0-9]{40}|[a-f0-9]{64})$/)
if (process.env.GITHUB_SHA) assert.equal(manifest.revision, process.env.GITHUB_SHA)
if (process.env.CANDIDATE_VERSION) assert.equal(manifest.version, 'v' + process.env.CANDIDATE_VERSION)
const cpu = process.arch === 'x64' ? 'amd64' : process.arch
const os = process.platform === 'win32' ? 'windows' : process.platform
const entry = manifest.archives.find(record => record.os === os && record.arch === cpu)
assert(entry, 'no CLI archive for this target')
assert.match(entry.file, /^gonapi-v[0-9A-Za-z.-]+\.tar\.gz$/)
const path = join(root, entry.file)
const archive = readFileSync(path)
assert.equal(archive.length, entry.size)
assert.equal(digest('sha256', archive), entry.sha256)
const cwd = mkdtempSync(join(tmpdir(), 'gonapi-cli-consumer-'))
try {
  const run = require('./run.cjs')(cwd)
  const files = run('tar', ['-tzf', path]).trim().split(/\r?\n/).sort()
  const bin = process.platform === 'win32' ? 'gonapi.exe' : 'gonapi'
  assert.deepEqual(files, ['LICENSE', 'THIRD-PARTY-NOTICES.txt', bin].sort())
  run('tar', ['-xzf', path])
  assert.deepEqual(readdirSync(cwd).sort(), files)
  const cli = join(cwd, bin)
  const version = run(cli, ['version']).trim()
  assert(version.includes(manifest.version), 'release label missing')
  assert(version.includes(manifest.goVersion), 'compiler version missing')
  assert.match(run(cli, ['help']), /gonapi/)
  console.log('Verified release CLI archive for', os, cpu, manifest.version)
} finally {
  rmSync(cwd, { recursive: true, force: true, maxRetries: 3 })
}
