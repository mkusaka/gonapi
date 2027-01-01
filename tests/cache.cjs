'use strict'

// The opt-in local native receipt must not return stale output, even when
// an application stays API-compatible or only a link default changes.
const assert = require('node:assert/strict')
const { spawnSync } = require('node:child_process')
const { mkdtempSync, mkdirSync, writeFileSync, existsSync, readFileSync, rmSync } = require('node:fs')
const { tmpdir } = require('node:os')
const { join, resolve } = require('node:path')
const { performance } = require('node:perf_hooks')

const root = mkdtempSync(join(tmpdir(), 'gonapi-cache-test-'))
const cli = resolve(process.argv[2])
const output = join(root, 'dist')
const receipt = join(output, '.gonapi-native-cache.json')

function command(bin, args) {
  const child = spawnSync(bin, args, { cwd: root, timeout: 15 * 60_000, encoding: 'utf8' })
  if (child.status !== 0) {
    throw Error('Cache test command failed: ' + (child.error?.code || child.signal || child.status))
  }
  return child.stdout + child.stderr
}

function build(expect, extra = []) {
  const started = performance.now()
  const log = command(cli, ['build', '-compiler', 'zig', '-cache', ...extra])
  assert(log.includes('gonapi: ' + expect + ' '), 'Unexpected native reuse behavior')
  console.log('Cache', expect, Math.round(performance.now() - started), 'ms')
}

function check(v) {
  // Load a fresh process: Go c-shared addons must not be unloaded/reloaded.
  command(process.execPath, ['-e', 'if(require("./dist").add(3,4)!==' + v + ')process.exit(1)'])
}

function helper(offset) {
  writeFileSync(join(root, 'helper', 'helper.go'), 'package helper\nfunc Add(a,b float64) float64 { return a+b+' + offset + ' }\n')
}

try {
  mkdirSync(join(root, 'helper'))
  const version = command('go', ['env', 'GOVERSION']).trim().replace(/^go/, '')
  assert.match(version, /^\d+\.\d+\.\d+$/)
  writeFileSync(join(root, 'go.mod'), 'module example.test/cachefixture\n\ngo ' + version + '\n')
  writeFileSync(join(root, 'app.go'), 'package app\nimport "example.test/cachefixture/helper"\n//napi:export\nfunc Add(a,b float64) float64 { return helper.Add(a,b) }\n')
  helper(0)
  build('compile')
  check(7)
  const initial = JSON.parse(readFileSync(receipt))
  assert.match(initial.key, /^[a-f0-9]{64}$/)
  assert.match(initial.binarySha256, /^[a-f0-9]{64}$/)
  build('cache-hit')
  check(7)
  helper(1)
  build('compile')
  check(8)
  const dependency = JSON.parse(readFileSync(receipt))
  assert.notEqual(initial.key, dependency.key)
  build('cache-hit')
  command('go', ['mod', 'edit', '-godebug=panicnil=1'])
  build('compile')
  check(8)
  assert.notEqual(JSON.parse(readFileSync(receipt)).key, dependency.key)
  build('cache-hit')
  const [packed] = JSON.parse(require('./run.cjs')(root)('npm', ['pack', output, '--json', '--dry-run', '--offline', '--ignore-scripts']))
  assert(!packed.files.some(file => file.path.includes('cache')))
  build('compile', ['-cache=false'])
  check(8)
  assert(!existsSync(receipt))
  console.log('Native reuse invalidation and npm exclusion passed')
} catch (error) {
  console.error('Cache validation failed:', error.code || error.name)
  process.exitCode = 1
} finally {
  rmSync(root, { recursive: true, force: true })
}
