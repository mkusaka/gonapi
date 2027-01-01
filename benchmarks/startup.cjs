'use strict'

// Separate processes capture addon load, first call and runtime memory without
// loading two Go runtimes or Rust's executor into the same process.
const assert = require('node:assert/strict')
const { spawnSync } = require('node:child_process')
const { statSync } = require('node:fs')
const { performance } = require('node:perf_hooks')
const path = require('node:path')

const child = `
const { performance } = require('node:perf_hooks')
const assert = require('node:assert/strict')
global.gc()
const before = process.memoryUsage().rss
const start = performance.now()
const addon = require(process.argv[1])
const loaded = performance.now()
addon.noop()
assert.equal(addon.add(20, 22), 42)
const ready = performance.now()
setTimeout(() => {
  global.gc()
  console.log(JSON.stringify({ loadMs: loaded - start, readyMs: ready - start, rssGrowth:process.memoryUsage().rss-before }))
}, 50)
`

const entries = process.argv.slice(2).map(arg => {
  const separator = arg.indexOf('=')
  assert(separator > 0, 'pass LABEL=ADDON for each implementation')
  const label = arg.slice(0, separator)
  assert(/^[a-z0-9-]+$/.test(label))
  const file = path.resolve(arg.slice(separator+1))
  const native = statSync(file).isDirectory() ? path.join(file,'addon.node') : file
  return { label, file, bytes: statSync(native).size, samples: [] }
})
assert(entries.length && new Set(entries.map(e => e.label)).size === entries.length)
const median = values => values.toSorted((a,b) => a-b)[Math.floor(values.length/2)]
for (let round = 0; round < 9; round++) {
  for (let offset = 0; offset < entries.length; offset++) {
    const entry = entries[(round+offset)%entries.length]
    const started = performance.now()
    const result = spawnSync(process.execPath, ['--expose-gc','-e',child,entry.file], { encoding:'utf8', timeout:30000 })
    assert.equal(result.status, 0, 'addon startup failed')
    assert(!result.stderr, 'addon emitted stderr')
    const sample = JSON.parse(result.stdout)
    entry.samples.push({ ...sample, subprocessMs:performance.now()-started })
  }
}
console.log(JSON.stringify({node:process.version, platform:process.platform, arch:process.arch}))
for (const entry of entries) {
  const medians = Object.fromEntries(Object.keys(entry.samples[0]).map(key => [key, median(entry.samples.map(s => s[key]))]))
  console.log(JSON.stringify({implementation:entry.label, binaryBytes:entry.bytes, medians, samples:entry.samples}))
}
