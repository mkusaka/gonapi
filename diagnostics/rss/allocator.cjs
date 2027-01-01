'use strict'

// Additional measurements for a disposable diagnostic process only. The
// paired controls and qualification do not load this module or the sidecar.
const assert = require('node:assert/strict')
const { resolve } = require('node:path')
const { performance } = require('node:perf_hooks')
const { setTimeout: sleep } = require('node:timers/promises')

const libcKeys = ['arena', 'uordblks', 'fordblks', 'hblkhd']
const goKeys = ['HeapAlloc', 'HeapInuse', 'HeapIdle', 'HeapReleased',
  'StackInuse', 'HeapObjects', 'NumGoroutine']

function numbers(record, keys) {
  return Object.fromEntries(keys.map(k => {
    const v = record[k]
    assert(typeof v === 'bigint' && v >= 0n && v <= BigInt(Number.MAX_SAFE_INTEGER),
      'invalid diagnostic field: ' + k)
    return [k, Number(v)]
  }))
}

function observer(sidecar, goProbe, kind = goProbe ? 'instrumented' : 'plain') {
  return (addon, config) => {
    assert(['bare', 'pure-js', 'require-only', 'sync-cgo', 'class-only', 'class-alias',
      'settled', 'pending-waits', 'pending-class', 'pending-mixed'].includes(config.mode))
    assert(config.smaps && !config.settleMs && !config.cleanupListeners)
    assert.equal(config.mainAddon, !['bare', 'pure-js'].includes(config.mode))
    assert.equal(typeof addon?.$gonapi?.goMemory === 'function', goProbe)
    return {
      settings: { goProbe, glibcProbe: true, probeKind: kind },
      sample() {
        // These are sequential observations, not atomic or additive counters.
        return { glibc: numbers(sidecar.sample(), libcKeys),
          go: goProbe ? numbers(addon.$gonapi.goMemory(), goKeys) : null }
      },
      async finish(last, sample, emit, started) {
        emit({ ...last, event: 'post-round', phase: 'immediate' })
        const post = (phase, extra = {}) => emit({
          event: 'post-round', phase, round: last.round, work: last.work,
          elapsedMs: Math.floor(performance.now() - started), ...sample(), ...extra
        })
        await sleep(12000)
        global.gc()
        post('idle')
        const trimReleased = sidecar.trim()
        assert.equal(typeof trimReleased, 'boolean')
        post('trim', { trimReleased })
      }
    }
  }
}

if (require.main === module) {
  const [library, kind] = process.argv.splice(2, 2)
  assert(library?.endsWith('.node') && ['plain', 'instrumented', 'identity'].includes(kind),
    'usage: allocator.cjs SIDECAR.node plain|instrumented|identity --mode MODE --smaps ...')
  assert(process.platform === 'linux' && !process.env.LD_PRELOAD, 'expected default Linux allocator')
  const sidecar = require(resolve(library))
  require('./retention.cjs').main(observer(sidecar, kind === 'instrumented', kind))
    .catch(err => { console.error(err.message); process.exitCode = 1 })
}
module.exports = { numbers, observer }
