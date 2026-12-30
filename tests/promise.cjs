'use strict'

// Isolate changes to built-ins. The two native modules capture their own
// factories when they load, before the first asynchronous invocation.
const assert = require('node:assert/strict')
const { getEventListeners } = require('node:events')
const { spawnSync } = require('node:child_process')

async function exercise(scenario) {
  const original = Promise.withResolvers
  const marker = new Error('factory failure')
  let calls = 0
  let broken = true
  function factory() {
    assert.equal(this, Promise)
    calls++
    const pair = original.call(this)
    if (!broken) return pair
    switch (scenario) {
      case 'throws': throw marker
      case 'bad-result': return null
      case 'bad-promise': return { ...pair, promise: {} }
      case 'bad-resolve': return { ...pair, resolve: 42 }
      case 'bad-reject': return { ...pair, reject: null }
      default: return pair
    }
  }

  if (scenario === 'absent') delete Promise.withResolvers
  else Promise.withResolvers = scenario === 'nonfunction' ? 1 : factory
  const basic = require('../dist')
  const advanced = require('../dist-advanced')
  const counter = new advanced.Accumulator(2)
  const fallback = scenario === 'absent' || scenario === 'nonfunction'

  // A replacement after loading must never take over an existing module.
  Promise.withResolvers = () => { throw new Error('late factory replacement') }
  const signal = new AbortController().signal
  if (!fallback && scenario !== 'captured') {
    const expected = scenario === 'throws' ? error => error === marker : TypeError
    assert.throws(() => basic.doubleAsync(1, { signal }), expected)
    assert.throws(() => counter.increment(100, { signal }), expected)
    assert.equal(getEventListeners(signal, 'abort').length, 0)
    assert.equal(basic.add(1, 2), 3)
    broken = false
  }
  const pending = counter.increment(40)
  assert(pending instanceof Promise)
  Promise.withResolvers = original
  global.gc()
  assert.equal(await pending, 42)
  assert.equal(await basic.doubleAsync(21, { signal }), 42)
  assert.equal(getEventListeners(signal, 'abort').length, 0)
  await assert.rejects(advanced.panicAsync(), { message: 'panic in Go callback' })

  const controller = new AbortController()
  const wait = basic.wait(3000, { signal: controller.signal })
  controller.abort()
  const aborted = { name: 'AbortError', code: 'ABORT_ERR' }
  await assert.rejects(wait, aborted)
  await assert.rejects(counter.increment(100, { signal: controller.signal }), aborted)
  assert.equal(getEventListeners(controller.signal, 'abort').length, 0)
  assert.equal(await counter.increment(1), 43)
  if (fallback) assert.equal(calls, 0)
  else assert(calls >= 6)
}

if (process.argv[2] === '--scenario') {
  exercise(process.argv[3]).then(() => {
    console.log('settled')
  }, error => {
    // Keep filesystem paths from native error stacks out of test output.
    console.error(error.code || error.name)
    process.exitCode = 1
  })
} else {
  const test = require('node:test')
  for (const scenario of ['captured', 'absent', 'nonfunction', 'throws',
    'bad-result', 'bad-promise', 'bad-resolve', 'bad-reject']) {
    test('Promise resolver factory ' + scenario, () => {
      const child = spawnSync(process.execPath, ['--expose-gc', __filename, '--scenario', scenario],
        { timeout: 30_000, encoding: 'utf8' })
      const detail = child.error?.code || child.signal || child.stderr.match(/^[A-Za-z_]+$/m)?.[0]
      assert.equal(child.status, 0, 'resolver scenario failed: ' + (detail || child.status))
      assert.equal(child.stdout.trim(), 'settled')
    })
  }
}
