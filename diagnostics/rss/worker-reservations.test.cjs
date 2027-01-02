'use strict'
const assert = require('node:assert/strict')
const test = require('node:test')
const { createReservationTracker } = require('./worker-reservations.cjs')
const { parseSmaps } = require('./worker-smaps.cjs')

// Synthetic VMAs only. No /proc reads or Workers.
const segment = 65536n
const size = 256n * 1024n * 1024n
const base = 0x400000000000n
function mapping(start, end, permission, name, rss, dirty = rss, inode = 0) {
  return `${start.toString(16)}-${end.toString(16)} ${permission} 00000000 00:00 ${inode} ${name}\n` +
    `Size: ${(end - start) / 1024n} kB\nRss: ${rss / 1024n} kB\n` +
    `Anonymous: ${rss / 1024n} kB\nPrivate_Dirty: ${dirty / 1024n} kB\n`
}

function table({ at = base, total = size, rw = 3n * segment, label = '[anon:synthetic-private-table]',
  prefixLabel = label } = {}) {
  return mapping(at, at + segment, 'r--p', prefixLabel, segment, 0n) +
    mapping(at + segment, at + segment + rw, 'rw-p', label, rw) +
    mapping(at + segment + rw, at + total, '---p', label, 0n)
}

test('exact reservation id stays stable across RW increments, with aligned segment fingerprint', () => {
  const tracker = createReservationTracker()
  const start = tracker.capture(table(), 'startup', 0)
  const [s] = start.spans
  assert.equal(s.id, 1)
  assert.equal(s.firstSeenSample, 1)
  assert.equal(s.firstSeenPhase, 'startup')
  assert.equal(s.firstSeenRound, 0)
  assert.equal(s.totalSizeBytes, Number(size))
  assert.equal(s.mixedSizeBytes, Number(size - segment))
  assert.equal(s.readOnlyPrefix.sizeBytes, Number(segment))
  assert.equal(s.readOnlyPrefix.privateDirtyBytes, 0)
  assert.equal(s.readWrite.rssBytes, Number(3n * segment))
  assert.equal(s.inaccessible.rssBytes, 0)
  assert.equal(s.rwSize64KiBUnits, 3)
  assert.equal(s.rwSize16KiBUnits, 12)
  assert.equal(s.allBoundariesAligned64KiB, true)
  assert.equal(s.allBoundariesAligned16KiB, true)
  assert.equal(s.matches256MiB64KiBPattern, true)
  assert.equal(s.matches256MiB16KiBPattern, true)
  const round = tracker.capture(table({ rw: 4n * segment }), 'round', 1)
  const [r] = round.spans
  assert.equal(r.id, s.id)
  assert.equal(r.firstSeenPhase, 'startup')
  assert.equal(r.readWrite.sizeBytes - s.readWrite.sizeBytes, Number(segment))
  assert.equal(r.inaccessible.sizeBytes - s.inaccessible.sizeBytes, -Number(segment))
  assert.equal(r.totalSizeBytes, s.totalSizeBytes)
  for (const forbidden of [base.toString(16), base.toString(), 'synthetic-private-table', 'address', 'name', 'key']) {
    assert(!JSON.stringify(round.spans).includes(forbidden), 'raw mapping identity leaked')
  }
})

test('id is not reused after boundary change, absence, or different anonymous label', () => {
  const tracker = createReservationTracker()
  assert.equal(tracker.capture(table(), 'startup', 0).spans[0].id, 1)
  const changed = tracker.capture(table({ total: size + segment }), 'warmup', 0).spans[0]
  assert.equal(changed.id, 2)
  assert.equal(changed.matches256MiB64KiBPattern, false)
  const absent = mapping(base, base + segment, 'r-xp', '/synthetic/path', segment, 0n, 42)
  assert.deepEqual(tracker.capture(absent, 'round', 1).spans, [])
  assert.equal(tracker.capture(table(), 'round', 2).spans[0].id, 3)
  const renamed = tracker.capture(table({ label: '[anon:another-table]' }), 'round', 3).spans[0]
  assert.equal(renamed.id, 4)
  assert.equal(renamed.firstSeenRound, 3)
  const moved = tracker.capture(table({ at: base + size }), 'round', 4).spans[0]
  assert.equal(moved.id, 5)
  assert.equal(moved.firstSeenRound, 4)
})

test('fingerprint is conditional on actual adjacency, permission and alignment', () => {
  const tracker = createReservationTracker()
  const [unaligned] = tracker.capture(table({ rw: 3n * segment + 4096n }), 'startup', 0).spans
  assert.equal(unaligned.rwSize64KiBUnits, null)
  assert.equal(unaligned.rwSize16KiBUnits, null)
  assert.equal(unaligned.allBoundariesAligned64KiB, false)
  assert.equal(unaligned.matches256MiB64KiBPattern, false)
  assert.equal(unaligned.matches256MiB16KiBPattern, false)
  const [prefixDifferent] = tracker.capture(table({ prefixLabel: '[anon:different]' }), 'warmup', 0).spans
  assert.equal(prefixDifferent.readOnlyPrefix.sizeBytes, 0)
  assert.equal(prefixDifferent.totalSizeBytes, Number(size - segment))
  assert.equal(prefixDifferent.matches256MiB64KiBPattern, false)
  const [aligned] = tracker.capture(table(), 'round', 1).spans
  assert.equal(aligned.matches256MiB64KiBPattern, true)
  const mixedAgain = mapping(base, base + segment, 'r--p', '', segment, 0n) +
    mapping(base + segment, base + 3n * segment, 'rw-p', '', 2n * segment) +
    mapping(base + 3n * segment, base + 5n * segment, '---p', '', 0n) +
    mapping(base + 5n * segment, base + 6n * segment, 'rw-p', '', segment) +
    mapping(base + 6n * segment, base + size, '---p', '', 0n)
  const [alternating] = tracker.capture(mixedAgain, 'round', 2).spans
  assert.equal(alternating.permissionTransitions, 3)
  assert.equal(alternating.readWrite.vmas, 2)
  assert.equal(alternating.rwSize64KiBUnits, 3)
  assert.equal(alternating.matches256MiB64KiBPattern, true)
})

test('16 KiB segments with split 64 KiB read-only prefix remain identifiable', () => {
  const small = segment / 4n
  const at = base + small // 16 KiB aligned, deliberately not 64 KiB aligned.
  const tracker = createReservationTracker()
  function splitTable(units) {
    let text = ''
    for (let i = 0n; i < 4n; ++i) text += mapping(at + i * small, at + (i + 1n) * small, 'r--p', '', small, 0n)
    text += mapping(at + segment, at + segment + units * small, 'rw-p', '', units * small)
    text += mapping(at + segment + units * small, at + size, '---p', '', 0n)
    return text
  }
  const [a] = tracker.capture(splitTable(5n), 'startup', 0).spans
  const [b] = tracker.capture(splitTable(6n), 'round', 1).spans
  assert.equal(a.id, b.id)
  assert.equal(a.readOnlyPrefix.sizeBytes, Number(segment))
  assert.equal(a.readOnlyPrefix.vmas, 4)
  assert.equal(a.baseAligned16KiB, true)
  assert.equal(a.baseAligned64KiB, false)
  assert.equal(a.allBoundariesAligned16KiB, true)
  assert.equal(a.allBoundariesAligned64KiB, false)
  assert.equal(a.matches256MiB16KiBPattern, true)
  assert.equal(a.matches256MiB64KiBPattern, false)
  assert.equal(a.rwSize16KiBUnits, 5)
  assert.equal(b.rwSize16KiBUnits, 6)
  assert.equal(a.rwSize64KiBUnits, null)

  // A longer contiguous read-only region must not be called a 64 KiB prefix.
  const longer = mapping(at - small, at, 'r--p', '', small, 0n) + splitTable(5n)
  const [other] = tracker.capture(longer, 'round', 2).spans
  assert.equal(other.readOnlyPrefix.vmas, 0)
  assert.equal(other.totalSizeBytes, Number(size - segment))
  assert.equal(other.matches256MiB16KiBPattern, false)
})

test('existing aggregate shape is unchanged by optional in-process VMA callback', () => {
  const text = table()
  const seen = []
  assert.deepEqual(parseSmaps(text, vma => seen.push(vma.permissions)), parseSmaps(text))
  assert.deepEqual(seen, ['r--p', 'rw-p', '---p'])
})
