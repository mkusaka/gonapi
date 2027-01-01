'use strict'

// Synthetic data only: these tests never inspect the host or launch Workers.
const assert = require('node:assert/strict')
const test = require('node:test')
const { parseSmaps } = require('./worker-smaps.cjs')

function mapping({ start, end, permissions, inode = 0, name = '', size, rss, anonymous, pss, privateDirty }) {
  return `${start}-${end} ${permissions} 00000000 00:00 ${inode} ${name}\n` +
    `Size: ${size} kB\nRss: ${rss} kB\nAnonymous: ${anonymous} kB\n` +
    (pss === undefined ? '' : `Pss: ${pss} kB\n`) +
    (privateDirty === undefined ? '' : `Private_Dirty: ${privateDirty} kB\n`) + 'VmFlags: rd mr\n'
}

test('aggregates bytes, disjoint size and permission groups, and zero-RSS mappings', () => {
  const rows = [
    { start: '100000', end: '110000', permissions: 'rw-p', size: 64, rss: 12, anonymous: 12, pss: 12 },
    { start: '120000', end: '130000', permissions: 'rw-p', size: 64, rss: 0, anonymous: 0 },
    { start: '140000', end: '180000', permissions: 'r-xp', inode: 47, name: '/private/agent/binary (deleted)', size: 256, rss: 16, anonymous: 4, pss: 8 },
    { start: '200000', end: '240000', permissions: 'rw-p', name: '[heap]', size: 256, rss: 64, anonymous: 64, pss: 64 },
    { start: '300000', end: '400000', permissions: 'rw-p', name: '[stack:9876]', size: 1024, rss: 32, anonymous: 32, pss: 32 },
    { start: '500000', end: '502000', permissions: 'rw-s', name: '[anon_shmem:private-name]', size: 8, rss: 4, anonymous: 0, pss: 2 },
    { start: '600000', end: '601000', permissions: 'r-xp', name: '[vdso]', size: 4, rss: 4, anonymous: 0, pss: 4 },
    { start: '700000', end: '702000', permissions: 'r-xp', name: '[anon:my-private-executable]', size: 8, rss: 4, anonymous: 4, pss: 4 },
    { start: '800000', end: '801000', permissions: 'rw-p', name: '/private/device', size: 4, rss: 0, anonymous: 0, pss: 0 },
    { start: '900000', end: 'd00000', permissions: '---p', size: 4096, rss: 0, anonymous: 0, pss: 0 }
  ]
  const result = parseSmaps(rows.map(mapping).join(''))
  assert.equal(result.unit, 'bytes')
  assert.equal(result.totals.mappings, rows.length)
  assert.equal(result.totals.Size, rows.reduce((sum, r) => sum + r.size * 1024, 0))
  assert.equal(result.totals.Rss, rows.reduce((sum, r) => sum + r.rss * 1024, 0))
  assert.equal(result.totals.Anonymous, rows.reduce((sum, r) => sum + r.anonymous * 1024, 0))
  assert.equal(result.totals.zeroRssMappings, 3)
  assert.equal(result.totals.zeroRssSizeBytes, (64 + 4 + 4096) * 1024)
  assert.equal(result.totals.Pss, null)
  assert.equal(result.totals.Private_Dirty, null)
  const smallAnon = result.groups.find(g => g.kind === 'anonymous' && g.permissions === 'rw-p' && g.sizeBin === '0-64KiB')
  assert.equal(smallAnon.mappings, 2)
  assert.equal(smallAnon.zeroRssMappings, 1)
  assert.equal(smallAnon.Rss, 12 * 1024)
  assert.equal(smallAnon.Pss, null)
  // COW anonymous pages can be present in a file-backed mapping.
  const file = result.groups.find(g => g.kind === 'file')
  assert.equal(file.Anonymous, 4 * 1024)
  assert.equal(file.Pss, 8 * 1024)
  const reserved = result.byPermission.find(g => g.permissions === '---p')
  assert.equal(reserved.zeroRssMappings, 1)
  assert.equal(reserved.Size, 4 * 1024 * 1024)
  assert.equal(reserved.Rss, 0)
  assert.equal(result.byPermission.reduce((sum, g) => sum + g.mappings, 0), rows.length)
  assert.equal(result.groups.reduce((sum, g) => sum + g.Rss, 0), result.totals.Rss)
  for (const kind of ['heap', 'stack', 'anonymous-shmem', 'file', 'kernel-special', 'other']) {
    assert(result.groups.some(g => g.kind === kind))
  }
  const serialized = JSON.stringify(result)
  for (const hidden of ['/private/', 'binary (deleted)', '9876', 'private-name', 'private-executable', '900000', 'd00000']) {
    assert(!serialized.includes(hidden), 'host-specific identity leaked')
  }
})

test('adjacency is spatial and only groups anonymous private spans with both permission kinds', () => {
  const rows = [
    // rw -> inaccessible, total 8 MiB: one span.
    { start: '10000000', end: '10400000', permissions: 'rw-p', size: 4096, rss: 100, anonymous: 100 },
    { start: '10400000', end: '10800000', permissions: '---p', size: 4096, rss: 0, anonymous: 0 },
    // Not contiguous, so not part of the first span.
    { start: '11000000', end: '11010000', permissions: 'rw-p', size: 64, rss: 0, anonymous: 0 },
    // Different anonymous label: no grouping despite adjacent endpoints.
    { start: '11010000', end: '11020000', permissions: '---p', size: 64, rss: 0, anonymous: 0, name: '[anon:another-reservation]' },
    // Contiguous, same named anonymous range, alternating permissions.
    { start: '12000000', end: '12010000', permissions: '---p', size: 64, rss: 0, anonymous: 0, name: '[anon:some-label]' },
    { start: '12010000', end: '12020000', permissions: 'rw-p', size: 64, rss: 12, anonymous: 12, name: '[anon:some-label]' },
    { start: '12020000', end: '12030000', permissions: '---p', size: 64, rss: 0, anonymous: 0, name: '[anon:some-label]' },
    // Contiguous but file-backed, not anonymous private.
    { start: '12030000', end: '12040000', permissions: 'rw-p', inode: 41, size: 64, rss: 8, anonymous: 8, name: '/file' },
    // Opposite order; flush this last span at EOF.
    { start: '13000000', end: '13010000', permissions: '---p', size: 64, rss: 0, anonymous: 0 },
    { start: '13010000', end: '13020000', permissions: 'rw-p', size: 64, rss: 4, anonymous: 4 }
  ]
  const result = parseSmaps(rows.map(mapping).join(''))
  const spans = result.adjacentAnonymousPrivateSpans
  assert.equal(spans.length, 3)
  const forward = spans.find(g => g.shape === 'rw-to-reserved')
  assert.equal(forward.spans, 1)
  assert.equal(forward.sizeBin, '4-8MiB')
  assert.equal(forward.readWrite.Rss, 100 * 1024)
  assert.equal(forward.inaccessible.zeroRssSizeBytes, 4 * 1024 * 1024)
  const alternating = spans.find(g => g.shape === 'alternating')
  assert.equal(alternating.sizeBin, '64-256KiB')
  assert.equal(alternating.inaccessible.mappings, 2)
  assert.equal(alternating.readWrite.Rss, 12 * 1024)
  const reverse = spans.find(g => g.shape === 'reserved-to-rw')
  assert.equal(reverse.sizeBin, '64-256KiB')
  assert.equal(reverse.readWrite.Rss, 4 * 1024)
  for (const hidden of ['some-label', 'another-reservation', '10400000', '/file']) {
    assert(!JSON.stringify(spans).includes(hidden))
  }
})

test('rejects truncated, overlapping or malformed mapping data without needing host files', () => {
  const one = mapping({ start: '10000', end: '11000', permissions: 'rw-p', size: 4, rss: 4, anonymous: 4 })
  for (const invalid of ['', one.replace('Rss: 4 kB\n', ''), one + 'Size: 4 kB\n',
    one.replace('Anonymous: 4 kB', 'Anonymous: 4 MB'), one.replace('rw-p', 'rw-q'), one + one,
    one.replace('Size: 4 kB', 'Size: 99999999999999999999999 kB')]) {
    assert.throws(() => parseSmaps(invalid))
  }
})
