'use strict'

// Paired descriptive measurements, not a leak detector or a qualification gate.
const assert = require('node:assert/strict')
const { spawnSync } = require('node:child_process')
const { createHash } = require('node:crypto')
const fs = require('node:fs')
const path = require('node:path')
const { parseArgs } = require('node:util')
const driver = path.join(__dirname, 'retention.cjs')
const cases = ['bare', 'parent-load', 'require-only', 'pending-mixed']
const profiles = {
  smoke: { rounds: 2, workers: 4, discard: 0 },
  pilot: { rounds: 25, workers: 8, discard: 5 },
  full: { rounds: 400, workers: 100, discard: 100 }
}
const sha = file => createHash('sha256').update(fs.readFileSync(file)).digest('hex')

function slope(x, y) {
  if (x.length < 10 || y.some(v => v == null)) return null
  const mean = a => a.reduce((s, v) => s + v, 0) / a.length
  const mx = mean(x), my = mean(y)
  return x.reduce((s, v, i) => s + (v - mx) * (y[i] - my), 0) /
    x.reduce((s, v) => s + (v - mx) ** 2, 0)
}
function analyze(output, name, config) {
  const records = output.trimEnd().split('\n').map(line => JSON.parse(line))
  const [head, warm, ...samples] = records, done = samples.pop()
  assert.equal(head.event, 'header')
  assert.equal(head.settings.mode, name === 'parent-load' ? 'bare' : name)
  assert.equal(head.settings.mainAddon, name !== 'bare')
  assert.equal(head.settings.rounds, config.rounds)
  assert.equal(head.settings.workers, config.workers)
  assert.equal(head.settings.group, 4)
  assert.equal(head.settings.requests, 9)
  assert.equal(warm.event, 'warmup')
  assert.equal(done.event, 'complete')
  assert.equal(done.rounds, config.rounds)
  assert.equal(samples.length, config.rounds)
  assert(Number.isSafeInteger(warm.rss) && warm.rss > 0)
  for (const [i, r] of samples.entries()) {
    assert.equal(r.event, 'round')
    assert.equal(r.round, i + 1)
    assert.equal(r.work.workers, (i + 1) * config.workers)
    assert.equal(r.work.workerAsync, name === 'pending-mixed' ? 9 * r.work.workers : 0)
    assert.equal(r.work.workerClassAliases, name === 'pending-mixed' ? r.work.workers : 0)
    for (const k of ['rss', 'heapUsed']) assert(Number.isSafeInteger(r[k]) && r[k] > 0)
    assert.equal(r.growthMiB, (r.rss - warm.rss) / 1048576)
  }
  assert.deepEqual(done.work, samples.at(-1).work)
  const steady = samples.slice(config.discard), x = steady.map(r => r.work.workers)
  const rss = slope(x, steady.map(r => r.rss)), heap = slope(x, steady.map(r => r.heapUsed))
  const anon = slope(x, steady.map(r => Number.isSafeInteger(r.smapsKiB?.Anonymous) ? 1024 * r.smapsKiB.Anonymous : null))
  return { name, workers: done.work.workers, elapsedMs: samples.at(-1).elapsedMs, peakGrowthMiB: Math.max(0, ...samples.map(r => r.growthMiB)),
    finalGrowthMiB: samples.at(-1).growthMiB, rssBytesPerWorker: rss, heapBytesPerWorker: heap,
    anonymousBytesPerWorker: anon }
}
function differences(runs) {
  const by = name => runs.find(r => r.name === name).rssBytesPerWorker
  const result = {}
  for (let i = 1; i < cases.length; ++i) {
    const a = by(cases[i-1]), b = by(cases[i])
    result[cases[i] + ' minus ' + cases[i-1]] = a === null || b === null ? null : b - a
  }
  return result
}
function run() {
  const { values } = parseArgs({ options: {
    addon: { type: 'string' }, out: { type: 'string' }, profile: { type: 'string', default: 'pilot' }
  } })
  assert(Object.hasOwn(profiles, values.profile) && values.addon && values.out,
    'usage: node compare.cjs --addon DIST/addon.node --out NEW_DIR [--profile smoke|pilot|full]')
  const config = profiles[values.profile], dir = path.resolve(values.out), addon = fs.realpathSync(values.addon)
  assert(addon.endsWith('.node'), 'supply the built .node library directly')
  const binary = sha(addon), runs = []
  fs.mkdirSync(dir, { mode: 0o700 })
  const json = (file, value) => fs.writeFileSync(path.join(dir, file), JSON.stringify(value, null, 2) + '\n', { flag: 'wx', mode: 0o600 })
  const env = { ...process.env, GOMAXPROCS: '2' }
  // Preloaded modules or injected addon code invalidate the no-addon control.
  delete env.NODE_OPTIONS
  const plan = [cases, cases.toReversed()]
  json('plan.json', { diagnosticOnly: true, node: process.version, platform: process.platform, arch: process.arch,
    profile: values.profile, config, order: plan, gomaxprocs: 2, nodeOptionsCleared: true,
    addonSha256: binary, driverSha256: sha(driver), harnessSha256: sha(__filename) })
  for (const [pass, order] of plan.entries()) {
    const result = []
    for (const name of order) {
      assert.equal(sha(addon), binary, 'native binary changed')
      const args = ['--expose-gc', driver, '--mode', name === 'parent-load' ? 'bare' : name,
        '--rounds', String(config.rounds), '--worker-count', String(config.workers), '--smaps']
      if (name !== 'bare') args.push('--addon', addon)
      if (name === 'parent-load') args.push('--parent-addon')
      const stem = (pass + 1) + '-' + name
      const child = spawnSync(process.execPath, args, { encoding: 'utf8', env,
        timeout: (config.rounds + 2) * 120000, maxBuffer: 16 * 1024 * 1024 })
      fs.writeFileSync(path.join(dir, stem + '.jsonl'), child.stdout || '', { flag: 'wx', mode: 0o600 })
      assert(!child.error && !child.signal && child.status === 0 && !child.stderr,
        'diagnostic child did not complete cleanly: ' + stem)
      result.push(analyze(child.stdout, name, config))
      console.log(stem + ': ' + result.at(-1).workers + ' measured Workers')
    }
    runs.push({ pass: pass + 1, controls: result, incrementalRssBytesPerWorker: differences(result) })
  }
  assert.equal(sha(addon), binary, 'native binary changed')
  json('summary.json', { diagnosticOnly: true, profile: values.profile, runs })
  console.log('Wrote summary.json (diagnostic only).')
}
if (require.main === module) run()
module.exports = { analyze, differences, profiles, slope }
