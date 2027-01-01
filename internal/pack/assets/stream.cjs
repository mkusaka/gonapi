'use strict'

// Take ownership of a reader for one async iteration. A reader supplies
// next({ signal }) -> Promise<[value, ok]>, stop(), and dispose(). The stop
// operation closes its Go queue; disposal releases only this JS wrapper.
function iterate(reader, { signal } = {}) {
  const controller = new AbortController()
  let pending
  let finishing
  let closed = false
  const done = () => ({ value: undefined, done: true })

  function finish() {
    if (finishing) return finishing
    closed = true
    // Publish the cleanup Promise before aborting: even a custom reader
    // can synchronously reenter return() from its abort listener.
    finishing = Promise.resolve().then(async () => {
      try {
        controller.abort()
        // Async class methods retain and lock the instance. Wait for a
        // canceled pull to release that lock before calling synchronous stop.
        if (pending) await pending.catch(() => {})
      } finally {
        try {
          signal?.removeEventListener('abort', onAbort)
        } finally {
          try {
            reader.stop()
          } finally {
            reader.dispose()
          }
        }
      }
    })
    return finishing
  }

  function onAbort() {
    // The consumer observes any cleanup failure on next()/return().
    void finish().catch(() => {})
  }
  function abortError() {
    return Object.assign(new Error('stream aborted'), { name: 'AbortError', code: 'ABORT_ERR' })
  }
  signal?.addEventListener('abort', onAbort, { once: true })
  if (signal?.aborted) onAbort()

  return {
    [Symbol.asyncIterator]() { return this },
    async next() {
      if (signal?.aborted) {
        await finish()
        throw abortError()
      }
      if (closed) {
        await finish()
        return done()
      }
      if (pending) {
        throw Object.assign(new Error('stream already has a pending pull'), { code: 'ERR_GONAPI_BUSY' })
      }
      const call = Promise.resolve().then(() => reader.next({ signal: controller.signal }))
      pending = call
      try {
        const [value, ok] = await call
        if (closed || !ok) {
          await finish()
          if (signal?.aborted) throw abortError()
          return done()
        }
        return { value, done: false }
      } catch (error) {
        const returned = closed && !signal?.aborted && error?.code === 'ABORT_ERR'
        await finish().catch(() => {}) // preserve the original producer/pull error
        if (returned) return done()
        throw error
      } finally {
        if (pending === call) pending = undefined
      }
    },
    async return() {
      await finish()
      return done()
    },
    async throw(error) {
      await finish()
      throw error
    }
  }
}

module.exports = { iterate }
