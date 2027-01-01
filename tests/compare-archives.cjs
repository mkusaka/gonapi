'use strict'

// Report exact archive/native identity differences without dumping binary
// contents, embedded strings, archive paths, or compiler environments.
const assert = require('node:assert/strict')
const { readFileSync } = require('node:fs')
const { spawnSync } = require('node:child_process')
const { gunzipSync } = require('node:zlib')
const { readSet, digest } = require('./archives.cjs')

function member(archive, name) {
  const child = spawnSync('tar', ['-xOzf', archive, 'package/' + name], { timeout: 90_000, maxBuffer: 128 << 20 })
  assert.equal(child.status, 0, 'cannot inspect checked archive member')
  return child.stdout
}

function difference(a, b) {
  let bytes = Math.abs(a.length - b.length)
  const offsets = []
  for (let i = 0; i < Math.min(a.length, b.length); i++) {
    if (a[i] !== b[i]) {
      bytes++
      if (offsets.length < 32) offsets.push(i)
    }
  }
  return { bytes, firstOffsets: offsets }
}

function pe(data) {
  assert(data.length > 64 && data.readUInt16LE(0) === 0x5a4d)
  const offset = data.readUInt32LE(60)
  assert(data.readUInt32LE(offset) === 0x4550)
  const count = data.readUInt16LE(offset + 6)
  const optionalSize = data.readUInt16LE(offset + 20)
  const optional = offset + 24
  const table = optional + optionalSize
  const magic = data.readUInt16LE(optional)
  assert(magic === 0x20b || magic === 0x10b)
  const directory = optional + (magic === 0x20b ? 112 : 96)
  assert(directory + 7 * 8 <= table && data.readUInt32LE(directory - 4) >= 7)
  const sections = []
  const positions = []
  for (let i = 0; i < count; i++) {
    const row = table + 40 * i
    const name = data.subarray(row, row + 8).toString('latin1').replace(/\0+$/, '')
    const size = data.readUInt32LE(row + 16)
    const raw = data.readUInt32LE(row + 20)
    const rva = data.readUInt32LE(row + 12)
    const virtualSize = data.readUInt32LE(row + 8)
    assert(raw + size <= data.length)
    sections.push({ name: /^[A-Za-z0-9._$-]+$/.test(name) ? name : 'section-' + i,
      size, virtualSize, rva, sha256: digest('sha256', data.subarray(raw, raw + size)) })
    positions.push({ raw, size, rva })
  }
  const debugRVA = data.readUInt32LE(directory + 6 * 8)
  const debugSize = data.readUInt32LE(directory + 6 * 8 + 4)
  const debug = []
  if (debugSize > 0) {
    const section = positions.find(s => debugRVA >= s.rva && debugRVA + debugSize <= s.rva + s.size)
    if (section && debugSize % 28 === 0) {
      const start = section.raw + debugRVA - section.rva
      for (let i = start; i < start + debugSize; i += 28) {
        const size = data.readUInt32LE(i + 16)
        const ptr = data.readUInt32LE(i + 24)
        debug.push({ type: data.readUInt32LE(i + 12), size, timestamp: data.readUInt32LE(i + 4),
          sha256: ptr && ptr + size <= data.length ? digest('sha256', data.subarray(ptr, ptr + size)) : null })
      }
    }
  }
  // Go's build identifier is not needed as plaintext; compare its hashed
  // components to distinguish action ID changes from PE linker metadata.
  const buildId = data.toString('latin1').match(/\xff Go build ID: "([^"]+)"/)?.[1]
  return { size: data.length, timestamp: data.readUInt32LE(offset + 8),
    checksum: data.readUInt32LE(optional + 64), debugRVA, debugSize, debug,
    buildIDComponents: buildId?.split('/').map(part => digest('sha256', part)) || [],
    sections }
}

function inspect(a, b) {
  const left = readSet(a)
  const right = readSet(b)
  const all = new Set([...left, ...right].map(record => record.folder))
  let same = true
  for (const folder of [...all].sort()) {
    const l = left.find(record => record.folder === folder)
    const r = right.find(record => record.folder === folder)
    if (!l || !r) {
      console.log(JSON.stringify({ folder, missing: l ? 'second' : 'first' }))
      same = false
      continue
    }
    const { tarball: la, ...lm } = l
    const { tarball: ra, ...rm } = r
    if (JSON.stringify(lm) === JSON.stringify(rm)) {
      console.log(folder + ' exact archive identity matched')
      continue
    }
    same = false
    const bytes1 = readFileSync(la)
    const bytes2 = readFileSync(ra)
    const summary = {
      folder, archiveEqual: l.sha256 === r.sha256, nativeEqual: l.nativeSha256 === r.nativeSha256,
      archiveSHA256: [l.sha256, r.sha256], nativeSHA256: [l.nativeSha256, r.nativeSha256],
      metadataEqual: JSON.stringify(l.meta) === JSON.stringify(r.meta),
      tarEqual: gunzipSync(bytes1).equals(gunzipSync(bytes2))
    }
    console.log(JSON.stringify(summary))
    const files = new Set(['package.json', ...l.meta.files, ...r.meta.files])
    for (const file of [...files].sort()) {
      if (!l.meta.files.includes(file) && file !== 'package.json' || !r.meta.files.includes(file) && file !== 'package.json') continue
      // Generated package names are known allowlisted basenames.
      if (!/^[A-Za-z0-9._-]+$/.test(file)) continue
      const x = member(la, file), y = member(ra, file)
      if (file === 'addon.node') {
        assert.equal(digest('sha256', x), l.nativeSha256)
        assert.equal(digest('sha256', y), r.nativeSha256)
      }
      if (!x.equals(y)) {
        console.log(JSON.stringify({ folder, member: file, sizes: [x.length, y.length], ...difference(x, y) }))
        if (folder === 'win32-x64' && file === 'addon.node') {
          try { console.log(JSON.stringify({ folder, pe: [pe(x), pe(y)] })) } catch { console.log('PE inspection unavailable') }
        }
      }
    }
  }
  return same
}

try {
  assert.equal(process.argv.length, 4)
  if (!inspect(process.argv[2], process.argv[3])) process.exitCode = 1
} catch (err) {
  console.error('Archive comparison failed:', err.code || err.name)
  process.exitCode = 1
}
