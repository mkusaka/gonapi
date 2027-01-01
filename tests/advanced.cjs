'use strict'

const assert = require('node:assert/strict')
const test = require('node:test')
const addon = require(process.argv[2] || '../dist-advanced')
const packageDir = require('node:path').dirname(require.resolve(process.argv[2] || '../dist-advanced'))
const meta = require(require('node:path').join(packageDir, 'package.json'))
const { iterate } = require('node:module').createRequire(require('node:path').join(packageDir, 'index.js'))(`${meta.name}/stream`)

test('optional fields, nested maps, aligned storage and UTF-8 overflow', () => {
  const attributes = { ['__proto__']: Buffer.from([1]), z: Buffer.alloc(0) }
  for (let n = 0; n < 1050; n++) {
    const labels = ['a'.repeat(n) + '😀', '雪\0', 'x'.repeat(3000)]
    const user = { labels, maybe: n % 2 ? n : null, attributes }
    assert.deepEqual(addon.list([user]), [{ ...user, yes: false }])
  }
  assert.throws(() => addon.list([{ labels: [], attributes, yes: 'true' }]), TypeError)
})

test('fixed arrays, variadics and exact bigint bounds', () => {
  assert.equal(addon.big(2n ** 61n), 2n ** 61n)
  assert.throws(() => addon.big(2n ** 63n), TypeError)
  assert.equal(addon.sum(), 0)
  assert.equal(addon.sum(2, 3, 4), 9)
  assert.throws(() => addon.sum(1, 1.5), TypeError)
  const pair = [Float32Array.of(1, 2), Float32Array.of(4)]
  assert.deepEqual(addon.echoArray(pair), pair)
  assert.throws(() => addon.echoArray([pair[0]]), TypeError)
  assert.throws(() => addon.echoArray([pair[0], Uint8Array.of(4)]), TypeError)
})

test('only synchronous direct views borrow memory', async () => {
  const b = Uint8Array.of(1, 2, 3)
  const copy = addon.view(b.subarray(1))
  assert.deepEqual(b, Uint8Array.of(1, 42, 3))
  const pending = addon.snapshot(b)
  b[1] = 12
  assert.equal((await pending)[1], 42)
  assert.equal(copy[0], 42)
})

test('classes validate receivers and retain an instance across async work', async () => {
  const label = new addon.Label('hello')
  assert.equal(label.text(), 'hello')
  assert.throws(() => addon.Accumulator(0), TypeError)
  assert.throws(() => addon.Label.prototype.text.call({}), TypeError)
  const unexpected = () => { throw Error('constructor inspected unrelated token') }
  const proxy = new Proxy({}, { get: unexpected, getPrototypeOf: unexpected })
  for (const argument of [{}, Object.create(null), proxy, Symbol('token'), label]) {
    assert.throws(() => new addon.Accumulator(argument), TypeError)
  }
  await assert.rejects(addon.Accumulator.prototype.increment.call(label, 1), TypeError)
  const pending = new addon.Accumulator(12).increment(10)
  global.gc?.()
  assert.equal(await pending, 22)
})

test('panic details stay private on both call paths', async () => {
  assert.throws(() => addon.panic(), { message: 'panic in Go callback' })
  await assert.rejects(addon.panicAsync(), { message: 'panic in Go callback' })
})

test('large synchronous results retain string semantics and copy buffer views', () => {
  const basic = require(process.argv[3] || '../dist')
  for (const n of [0, 1, 991, 992, 993, 1023, 1024, 1025, 65536, 262144]) {
    for (const suffix of ['', '\uD800', '\0', '😀']) {
      const text = 'a'.repeat(n) + suffix
      assert.equal(basic.echo(text), Buffer.from(text).toString())
    }
    const input = Buffer.alloc(n, 42)
    const owned = basic.copyBytes(input)
    const borrowed = basic.copyView(input)
    input.fill(0)
    assert.deepEqual(owned, Buffer.alloc(n, 42))
    assert.deepEqual(borrowed, owned)
  }
})

test('early goroutine exits and cleanup exceptions reject only their own call', async () => {
  const marker = new Error('cleanup failed')
  const signal = {
    aborted: false,
    addEventListener() {},
    removeEventListener() { throw marker }
  }
  await Promise.all([
    assert.rejects(addon.exitAsync(), { message: 'Go callback exited' }),
    assert.rejects(addon.snapshot(Uint8Array.of(1), { signal }), error => error === marker),
    addon.snapshot(Uint8Array.of(2)).then(value => assert.equal(value[0], 2))
  ])
})

test('later getters cannot invalidate earlier typed-array snapshots', () => {
  const first = Float32Array.of(7)
  const pair = [first, null]
  Object.defineProperty(pair, '1', {
    get() {
      structuredClone(first.buffer, { transfer: [first.buffer] })
      return Float32Array.of(8)
    }
  })
  assert.deepEqual(addon.echoArray(pair), [Float32Array.of(7), Float32Array.of(8)])
  assert.equal(first.byteLength, 0)
})

test('owned bytes before scalar parameters never mutate JS storage', () => {
  const original = new Uint8Array(65538).fill(17)
  const offset = original.subarray(1, -1)
  const changed = addon.setFirst(offset, 39)
  assert(Buffer.isBuffer(changed))
  assert.equal(changed[0], 39)
  assert.equal(original[1], 17)
  original.fill(0)
  assert.equal(changed.at(-1), 17)
  assert.throws(() => addon.setFirst(offset, 256), TypeError)
})

test('typed array outputs own copies on both sides of the direct threshold', () => {
  for (const n of [0, 127, 128, 129, 8192]) {
    const src = new Float64Array(n + 2).subarray(1, n + 1).fill(1.25)
    const result = addon.doubles(src)
    assert.deepEqual(result, src)
    src.fill(0)
    assert.deepEqual(result, new Float64Array(n).fill(1.25))
    const bytes = new Uint8Array(n * 8).fill(9)
    const view = addon.view(bytes)
    assert.deepEqual(view, bytes)
    bytes.fill(0)
    if (n) assert.equal(view[0], 42)
  }
})

test('a later record getter cannot detach an owned input before decoding', () => {
  const data = new Uint8Array(4096).fill(42)
  const saved = Buffer.from(data)
  const result = addon.withUser(data, {
    get labels() {
      structuredClone(data.buffer, { transfer: [data.buffer] })
      return []
    },
    maybe: null,
    attributes: {}
  })
  assert.equal(data.byteLength, 0)
  assert.deepEqual(result, saved)
})

test('named scalar and container types, nested foreign records, and tuple returns', async () => {
  const data = Buffer.from('{"a":1}')
  const result = addon.named('abc', ['a', 'b'], { a: 10 }, data)
  assert.deepEqual(result, ['abc', ['a', 'b'], { a: 10 }, data])
  data.fill(0)
  assert.equal(result[3].toString(), '{"a":1}')
  assert.throws(() => addon.named('abc', ['a'], {}, Buffer.alloc(0)), TypeError)
  const rect = { min: { x: 1, y: 2 }, max: { x: 3, y: 4 } }
  assert.deepEqual(addon.rect(rect), rect)
  assert.deepEqual(await addon.tuple(42), [42, 'ok'])
  await assert.rejects(addon.tuple(-1), /negative value/)
  for (const n of [0, 16, 991, 1024, 65536]) {
    for (const suffix of ['', '\uD800', '\0', '😀']) {
      const value = 'x'.repeat(n) + suffix
      const expected = Buffer.from(value).toString()
      assert.equal(addon.echoID(value), expected)
      assert.equal(addon.echoPlainID(value), expected)
    }
  }
})

test('Date values preserve milliseconds and Duration uses exact nanoseconds', () => {
  const date = new Date('2026-01-01T00:00:00.123Z')
  assert.deepEqual(addon.shiftDate(date, 1_000_000n), new Date(+date + 1))
  assert.deepEqual(addon.shiftDate(new Date(-1), -1_000_000n), new Date(-2))
  assert.deepEqual(addon.shiftDate(new Date(8_640_000_000_000_000), 0n), new Date(8_640_000_000_000_000))
  assert.throws(() => addon.shiftDate(new Date(8_640_000_000_000_000), 1_000_000n))
  assert.throws(() => addon.shiftDate(new Date(NaN), 0n), TypeError)
  assert.throws(() => addon.shiftDate(date, 1), TypeError)
})

test('conversion diagnostics identify nested fields and array indices', () => {
  assert.throws(() => addon.list([{ labels: ['ok', 3], maybe: null, attributes: {} }]), {
    code: 'ERR_INVALID_ARG_TYPE',
    message: 'list argument 1 (xs): [0]: field labels: [1]: expected string'
  })
  assert.throws(() => addon.sum(1, 2, 'three'), {
    code: 'ERR_INVALID_ARG_TYPE',
    message: 'sum argument 1 (nums): [2]: expected int32'
  })
})

test('standard async setup failures reject the returned Promise', async () => {
  const bad = addon.snapshot('wrong')
  assert(bad instanceof Promise)
  await assert.rejects(bad, { code: 'ERR_INVALID_ARG_TYPE' })
  await assert.rejects(addon.snapshot(), { code: 'ERR_INVALID_ARG_TYPE' })
  await assert.rejects(addon.snapshot(new Uint8Array(), { signal: {} }), { code: 'ERR_INVALID_ARG_TYPE' })
  await assert.rejects(addon.Accumulator.prototype.increment.call({}, 1), { code: 'ERR_INVALID_ARG_TYPE' })
  const marker = new Error('options getter')
  await assert.rejects(
    addon.snapshot(new Uint8Array(), { get signal() { throw marker } }),
    err => err === marker
  )
  assert.equal((await addon.snapshot(Uint8Array.of(7)))[0], 7)
})

test('Go application codes, panic codes, and NUL messages agree across call paths', async () => {
  const missing = { code: 'ERR_NOT_FOUND', message: 'lookup failed: missing\0record' }
  assert.throws(() => addon.lookup(), missing)
  await assert.rejects(addon.lookupAsync(), missing)
  assert.throws(() => addon.panic(), { code: 'ERR_GONAPI_PANIC', message: 'panic in Go callback' })
  await assert.rejects(addon.panicAsync(), { code: 'ERR_GONAPI_PANIC' })
  await assert.rejects(addon.exitAsync(), { code: 'ERR_GONAPI_EXIT' })
})

test('factories, direct class arguments and explicit disposal preserve shared identity', async () => {
  const a = addon.factory(10)
  assert(a instanceof addon.Accumulator)
  const alias = addon.alias(a)
  assert(alias instanceof addon.Accumulator)
  assert.equal(addon.readBoth(a, alias), 20) // same pointer locks once
  assert.equal(addon.readBoth(a, null), 10)
  assert.equal(addon.alias(null), null)
  assert.throws(() => addon.alias(new addon.Label('wrong')), TypeError)
  const pending = addon.hold(a)
  const deadline = Date.now() + 10_000
  try {
    while (!addon.holding()) {
      assert(Date.now() < deadline, 'Go hold did not start')
      await new Promise(resolve => setTimeout(resolve, 5))
    }
    await assert.rejects(alias.increment(1), { code: 'ERR_GONAPI_BUSY' })
    a.dispose()
    a.dispose() // idempotent
    await assert.rejects(a.increment(1), { code: 'ERR_GONAPI_CLOSED' })
  } finally {
    addon.releaseHold()
  }
  const result = await pending
  assert(result instanceof addon.Accumulator)
  // The in-flight Go call retained the object after the original wrapper
  // was disposed. Both remaining wrappers still share its lock and value.
  assert.equal(addon.readBoth(alias, result), 22)
  const returnedAlias = addon.alias(result)
  assert(returnedAlias instanceof addon.Accumulator)
  assert.notEqual(returnedAlias, result)
  alias.dispose()
  assert.equal(await result.increment(1), 12)
  result.dispose()
  assert.equal(await returnedAlias.increment(1), 13)
  returnedAlias.dispose()
})

test('a later JavaScript getter can dispose an earlier class argument safely', () => {
  const a = addon.factory(7)
  assert.throws(() => addon.withAccumulator(a, {
    get labels() {
      a.dispose()
      return []
    },
    maybe: null,
    attributes: {}
  }), { code: 'ERR_GONAPI_CLOSED' })
})

test('runtime controls bound concurrency, cancel queued work, and reject snapshot budgets', async () => {
  const control = addon.$gonapi
  const initial = control.stats()
  control.configure({ maxPending: 2, maxConcurrency: 1 })
  const a = addon.factory(3)
  const pending = addon.hold(a)
  const deadline = Date.now() + 10000
  const signal = new AbortController()
  try {
    while (!addon.holding()) {
      assert(Date.now() < deadline)
      await new Promise(resolve => setTimeout(resolve, 5))
    }
    const queued = addon.snapshot(Uint8Array.of(1), { signal: signal.signal })
    assert.equal(control.stats().pending, 2)
    assert.equal(control.stats().running, 1)
    assert.equal(control.stats().waiting, 1)
    await assert.rejects(addon.snapshot(Uint8Array.of(2)), { code: 'ERR_GONAPI_CAPACITY' })
    assert.throws(() => control.configure({ maxPending: 3 }), { code: 'ERR_GONAPI_BUSY' })
    signal.abort()
    await assert.rejects(queued, { code: 'ABORT_ERR' })
  } finally {
    signal.abort()
    addon.releaseHold()
  }
  const alias = await pending
  alias.dispose()
  a.dispose()
  assert.equal(control.stats().pending, 0)
  assert.equal(control.stats().admitted - initial.admitted, 2n)
  assert.equal(control.stats().setupRejected - initial.setupRejected, 1n)
  assert.equal(control.stats().delivered - initial.delivered, 2n)
  assert.equal(control.stats().failed - initial.failed, 1n)
  // One 32-byte wire slot plus the rounded owned byte snapshot.
  control.configure({ maxInputBytes: 96 })
  assert.equal((await addon.snapshot(new Uint8Array(64))).length, 64)
  await assert.rejects(addon.snapshot(new Uint8Array(65)), { code: 'ERR_GONAPI_INPUT_LIMIT' })
  assert.equal(control.stats().pending, 0)
  control.configure({ maxPending: 4096, maxConcurrency: 4096, maxInputBytes: 0 })
})

test('scoped callbacks exchange owned data, allow reentry, and preserve JavaScript exceptions', () => {
  assert.equal(addon.apply(4, x => addon.apply(x, y => y + 5) * 2), 18)
  const marker = new Error('callback marker')
  assert.throws(() => addon.apply(1, () => { throw marker }), error => error === marker)
  assert.throws(() => addon.apply(1, () => 'bad'), { code: 'ERR_GONAPI_CALLBACK_RESULT' })
  // Ordinary object codecs would otherwise accept a Promise as an empty map.
  assert.throws(() => addon.applyMap({ value: 1 }, async value => value), { code: 'ERR_GONAPI_CALLBACK_RESULT' })
  assert.deepEqual(addon.applyMap({ value: 1 }, value => ({ value: value.value + 1 })), { value: 2 })
  assert.throws(() => addon.apply(1, null), TypeError)
  const answer = addon.applyRecord({ labels: ['one'], maybe: null, attributes: { a: Uint8Array.of(1) } }, user => {
    assert(Buffer.isBuffer(user.attributes.a))
    assert.equal(user.yes, false)
    return { labels: [...user.labels, 'two'], maybe: 2, attributes: { a: Uint8Array.of(3) } }
  })
  assert.deepEqual(answer, { labels: ['one', 'two'], maybe: 2, attributes: { a: Buffer.of(3) }, yes: false })
  // A callback could detach a later direct typed view. It is snapshotted
  // whenever a bound function accepts a callback, preventing stale reads.
  const view = Uint8Array.of(7, 8, 9)
  assert.deepEqual(addon.applyView(() => {
    structuredClone(view.buffer, { transfer: [view.buffer] })
    return 0
  }, view), Buffer.of(7, 8, 9))
  assert.equal(view.byteLength, 0)
})

test('retained and foreign-thread callbacks fail without accessing JavaScript', () => {
  let invoked = false
  const callback = () => { invoked = true; return 0 }
  addon.saveCallback(callback)
  assert.throws(() => addon.callSavedCallback(1), { code: 'ERR_GONAPI_CALLBACK_SCOPE' })
  assert.throws(() => addon.applyOffThread(1, callback), { code: 'ERR_GONAPI_CALLBACK_SCOPE' })
  assert.equal(invoked, false)
  assert.equal(addon.apply(5, x => x * 3), 15)
  // Nested bound calls mask the outer callback token on the same thread.
  // Returning to the outer Go call restores it for a second invocation.
  assert.equal(addon.applySavedTwice(4, x => {
    assert.throws(() => addon.callSavedCallback(x), { code: 'ERR_GONAPI_CALLBACK_SCOPE' })
    return x + 1
  }), 6)
  assert.equal(invoked, false)
})

test('bounded event streams support async iteration, backpressure, closure and producer errors', async () => {
  const reader = new addon.Events(1)
  const sender = reader.sender()
  assert(sender)
  assert.equal(sender.send('one'), true)
  assert.equal(sender.send('full'), false)
  const nextSend = sender.sendWait('two')
  const stream = iterate(reader)
  assert.deepEqual(await stream.next(), { value: 'one', done: false })
  await nextSend
  sender.finish()
  const rest = []
  for await (const value of stream) rest.push(value)
  assert.deepEqual(rest, ['two'])
  assert.equal(sender.send('closed'), false)
  await assert.rejects(reader.next(), { code: 'ERR_GONAPI_CLOSED' })
  sender.dispose()

  const failed = new addon.Events(2)
  const source = failed.sender()
  assert(source)
  assert(source.send('before error'))
  source.fail()
  const failing = iterate(failed)
  assert.deepEqual(await failing.next(), { value: 'before error', done: false })
  await assert.rejects(failing.next(), { code: 'ERR_EVENT_PRODUCER' })
  source.dispose()
})

test('iterator return, break and abort stop a queue and cancel pending reads', async () => {
  const reader = new addon.Events(1), sender = reader.sender()
  const iterator = iterate(reader)
  const pulling = iterator.next()
  await assert.rejects(iterator.next(), { code: 'ERR_GONAPI_BUSY' })
  await iterator.return()
  assert.deepEqual(await pulling, { value: undefined, done: true })
  assert.equal(sender.send('discarded'), false)
  sender.dispose()

  const reader2 = new addon.Events(1), sender2 = reader2.sender()
  const cancel = new AbortController()
  const aborting = iterate(reader2, { signal: cancel.signal })
  const read = aborting.next()
  cancel.abort()
  await assert.rejects(read, { name: 'AbortError', code: 'ABORT_ERR' })
  assert.equal(sender2.send('discarded'), false)
  sender2.dispose()

  const reader3 = new addon.Events(2), sender3 = reader3.sender()
  sender3.send('first')
  sender3.send('second')
  for await (const value of iterate(reader3)) {
    assert.equal(value, 'first')
    break
  }
  assert.equal(sender3.send('discarded'), false)
  sender3.dispose()
})

test('Worker termination cancels pending event reads without retaining a JS handle', async () => {
  const { Worker } = require('node:worker_threads')
  const { once } = require('node:events')
  const worker = new Worker(`
    const { parentPort, workerData } = require('node:worker_threads')
    const addon = require(workerData)
    const reader = new addon.Events(1)
    const sender = reader.sender()
    reader.next().catch(() => {})
    parentPort.postMessage('ready')
  `, { eval: true, workerData: require.resolve(process.argv[2] || '../dist-advanced') })
  try {
    assert.deepEqual(await once(worker, 'message'), ['ready'])
  } finally {
    await worker.terminate()
  }
  const reader = new addon.Events(1), sender = reader.sender()
  sender.send('still running')
  assert.deepEqual(await reader.next(), ['still running', true])
  reader.stop()
  reader.dispose()
  sender.dispose()
})

test('stream adapter publishes one cleanup across reentrant cancellation', async () => {
  let nested, stopped = 0, disposed = 0
  const reader = {
    next({ signal }) {
      return new Promise((resolve, reject) => {
        signal.addEventListener('abort', () => {
          nested = iterator.return()
          reject(Object.assign(new Error('aborted'), { code: 'ABORT_ERR' }))
        }, { once: true })
      })
    },
    stop() { stopped++ },
    dispose() { disposed++ }
  }
  const iterator = iterate(reader)
  const pull = iterator.next()
  await Promise.resolve() // let the pull register its abort listener
  await iterator.return()
  await nested
  assert.deepEqual(await pull, { value: undefined, done: true })
  assert.equal(stopped, 1)
  assert.equal(disposed, 1)
})
