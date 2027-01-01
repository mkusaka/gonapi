'use strict'

const { test } = require('node:test')
const assert = require('node:assert/strict')
const { spawnSync } = require('node:child_process')
const { copyFileSync, mkdirSync, mkdtempSync, rmSync, writeFileSync } = require('node:fs')
const { tmpdir } = require('node:os')
const { join } = require('node:path')

// Run the unchanged driver and real Worker threads against a disposable JS
// implementation. Each subprocess owns its timers and exits independently.
function fixture() {
  const { isMainThread, parentPort } = require('node:worker_threads')
  const scenario = process.env.GONAPI_SCENARIO
  if (isMainThread) {
    if (scenario === 'timeout') {
      // Accelerate only the readiness timer, leaving the round watchdog intact.
      const timer = global.setTimeout
      global.setTimeout = (fn, ms, ...args) => timer(fn, ms === 30000 ? 250 : ms, ...args)
    }
    module.exports = {
      add: (a, b) => a + b,
      doubleAsync: async n => 2 * n,
      Counter: class { count = 0; increment() { return ++this.count }; dispose() {} },
      counterAlias: value => value,
      makeMany: count => Array.from({length:count},(_,i)=>i),
      readMany: items => items.reduce((sum,i)=>sum+i+46.5,0),
      copyBytes: data => Buffer.from(data),
      wait: (_, { signal }) => new Promise((_, reject) => {
        signal.addEventListener('abort', () => reject(Error('aborted')), { once: true })
      })
    }
    return
  }

  if (scenario === 'throw') throw Error('fixture startup failure')
  if (scenario === 'exit') process.exit(0)
  // A Promise alone does not keep the worker alive. Schedule readiness after
  // settlement microtasks so the two early-completion cases are deterministic.
  setInterval(() => {}, 60000)
  const send = parentPort.postMessage.bind(parentPort)
  parentPort.postMessage = message => {
    if (scenario !== 'timeout') setImmediate(() => send(message))
  }
  module.exports = {
    Counter: class { delay() { return module.exports.wait() }; dispose() {} },
    counterAlias: value => value,
    wait() {
      if (scenario === 'resolve') return Promise.resolve(1)
      if (scenario === 'reject') return Promise.reject(Error('fixture rejection'))
      return new Promise(() => {})
    }
  }
}

for (const [scenario, diagnostic] of [
  ['pending', null],
  ['throw', 'fixture startup failure'],
  ['exit', 'Worker exited before readiness with status 0'],
  ['timeout', 'Worker startup timed out'],
  ['resolve', 'Work settled before termination'],
  ['reject', 'Work settled before termination']
]) {
  test('worker teardown with ' + scenario, t => {
    const dir = mkdtempSync(join(tmpdir(), 'gonapi-stress-'))
    t.after(() => rmSync(dir, { recursive: true, force: true, maxRetries: 3 }))
    mkdirSync(join(dir, 'verification'))
    copyFileSync(join(__dirname, 'stress.cjs'), join(dir, 'verification', 'stress.cjs'))
    writeFileSync(join(dir, 'dist.js'), "'use strict'\n;(" + fixture.toString() + ')()\n')
    const run = spawnSync(process.execPath, ['--expose-gc', 'verification/stress.cjs'], {
      cwd: dir, encoding: 'utf8', timeout: 20000,
      env: { ...process.env, GONAPI_SCENARIO: scenario, SOAK_SECONDS: '0', MAX_RSS_GROWTH_MIB: '256' }
    })
    assert.equal(run.error?.code, undefined)
    assert.equal(run.signal, null)
    if (diagnostic) {
      assert.equal(run.status, 1)
      assert.ok(run.stderr.includes(diagnostic), 'expected ' + diagnostic)
      assert.equal(run.stdout, '', 'a failed warmup must not produce measurements')
    } else {
      assert.equal(run.status, 0)
      const samples = run.stdout.trim().split('\n').map(line => JSON.parse(line))
      assert.equal(samples.length, 3)
      assert.equal(samples.at(-1).workers, 2)
    }
  })
}
