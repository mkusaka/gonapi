'use strict'
const assert = require('node:assert/strict')
const { test } = require('node:test')
const { spawnSync } = require('node:child_process')
const { join } = require('node:path')
const { analyze, differences, profiles, slope } = require('./compare.cjs')
test('bytes per Worker use workers as the independent variable', () => {
  const x = Array.from({ length: 11 }, (_, i) => (i + 1) * 100)
  assert.equal(slope(x, x.map(v => v * 3 + 87)), 3)
  assert.equal(slope(x, x.map((v, i) => i === 1 ? null : v)), null)
  assert.equal(slope([100, 200], [99, 200]), null)
  assert.deepEqual(Object.values(differences([
    { name: 'pending-mixed', rssBytesPerWorker: 5 }, { name: 'require-only', rssBytesPerWorker: 3 },
    { name: 'parent-load', rssBytesPerWorker: 4 }, { name: 'bare', rssBytesPerWorker: null }
  ])), [null, -1, 2])
})
test('bare creates real Workers without any addon; truncated or wrong-arm evidence is rejected', () => {
  const r = spawnSync(process.execPath, ['--expose-gc', join(__dirname, 'retention.cjs'),
    '--mode', 'bare', '--rounds', '2', '--worker-count', '4', '--smaps'], { encoding: 'utf8', timeout: 30000 })
  assert.equal(r.status, 0, r.stderr)
  assert.equal(analyze(r.stdout, 'bare', profiles.smoke).workers, 8)
  assert.throws(() => analyze(r.stdout.trimEnd().split('\n').slice(0, -1).join('\n'), 'bare', profiles.smoke))
  assert.throws(() => analyze(r.stdout, 'parent-load', profiles.smoke))
})
