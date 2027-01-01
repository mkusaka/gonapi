'use strict'

// Inspect cross-built artifacts on the build host. Native CI also executes the
// packages built on their destination hosts.
const assert = require('node:assert/strict')
const { createHash } = require('node:crypto')
const { spawnSync } = require('node:child_process')
const { readFileSync } = require('node:fs')
const { join, resolve } = require('node:path')
const { homedir } = require('node:os')

const root = resolve(process.argv[2] || 'npm-cross')
// Optional second artifact from a standalone managed Zig build of the same
// source. Compare the entire PE image, including linker metadata.
const standalone = process.argv[3] === '--targets' ? undefined : process.argv[3]
const sha256 = bytes => createHash('sha256').update(bytes).digest('hex')
const manifest = id => JSON.parse(readFileSync(join(root, id, 'package.json'), 'utf8'))
const main = manifest('main')
const all = ['linux-x64-gnu', 'linux-arm64-gnu', 'darwin-arm64', 'win32-x64']
const targets = process.argv[3] === '--targets' ? process.argv[4].split(',') : all
assert(targets.length > 0 && new Set(targets).size === targets.length && targets.every(id => all.includes(id)))
assert.equal(main.engines.node, '>=22')
assert.equal(Object.keys(main.optionalDependencies).length, targets.length)
for (const id of targets) {
  const m = manifest(id)
  const [platform, cpu] = id.split('-')
  assert.deepEqual(m.os, [platform])
  assert.deepEqual(m.cpu, [cpu])
  assert.equal(m.engines.node, main.engines.node)
  assert.equal(m.name, main.name + '-' + id)
  assert.equal(m.version, main.version)
  assert.equal(main.optionalDependencies[m.name], m.version)
  const bin = readFileSync(join(root, id, 'addon.node'))
  assert(bin.includes('napi_register_module_v1'), 'Missing Node-API entry point name')
  for (const path of [process.cwd(), homedir(), process.env.RUNNER_TEMP]) {
    if (path && path.length > 3) assert(!bin.includes(path), 'Local path in cross build')
  }
  switch (platform) {
    case 'linux':
      assert.equal(bin.readUInt32BE(0), 0x7f454c46)
      assert.equal(bin[4], 2)
      assert.equal(bin.readUInt16LE(16), 3)
      assert.equal(bin.readUInt16LE(18), cpu === 'arm64' ? 183 : 62)
      assert.deepEqual(m.libc, ['glibc'])
      // Zig's managed Linux target uses the glibc 2.28 sysroot. Inspect the
      // actual dynamic version requirements on the Linux build host; merely
      // labeling the package as glibc would miss a newer host dependency.
      if (process.platform === 'linux') {
        const result = spawnSync('readelf', ['--version-info', join(root, id, 'addon.node')], {
          encoding: 'utf8',
          env: { ...process.env, LC_ALL: 'C' }
        })
        assert.equal(result.status, 0, 'could not inspect ELF version requirements')
        const versions = [...result.stdout.matchAll(/\bName: GLIBC_([^\s]+)/g)].map(match => match[1])
        assert(versions.length > 0, 'missing glibc version requirements')
        for (const required of versions) {
          assert.match(required, /^[0-9]+\.[0-9]+(?:\.[0-9]+)?$/, 'unsupported glibc version requirement')
          const [major, minor] = required.split('.').map(Number)
          assert(major < 2 || (major === 2 && minor <= 28), 'glibc requirement exceeds managed target floor')
        }
      }
      break
    case 'darwin':
      assert.equal(bin.readUInt32LE(0), 0xfeedfacf)
      assert.equal(bin.readUInt32LE(4), 0x0100000c)
      assert.equal(bin.readUInt32LE(12), 6)
      break
    case 'win32': {
      assert.equal(bin.readUInt16LE(0), 0x5a4d)
      const pe = bin.readUInt32LE(60)
      assert.equal(bin.readUInt32LE(pe), 0x4550)
      assert.equal(bin.readUInt16LE(pe + 4), 0x8664)
      assert(bin.readUInt16LE(pe + 22) & 0x2000)
      // Managed Zig Windows release builds omit the varying Go link ID,
      // strip CodeView/debug data and retain the deterministic PE marker.
      assert(!bin.includes(Buffer.from('\xff Go build ID:', 'latin1')), 'unexpected Go link build ID')
      const opt = pe + 24
      assert.equal(bin.readUInt16LE(opt), 0x20b)
      const sectionCount = bin.readUInt16LE(pe + 6)
      const sectionTable = opt + bin.readUInt16LE(pe + 20)
      const debugDirectory = opt + 112 + 6 * 8
      const debugRVA = bin.readUInt32LE(debugDirectory), debugSize = bin.readUInt32LE(debugDirectory + 4)
      assert(debugSize > 0 && debugSize % 28 === 0, 'missing reproducible PE debug-directory marker')
      let debugOffset
      for (let i = 0; i < sectionCount; i++) {
        const row = sectionTable + 40 * i
        const name = bin.subarray(row, row + 8).toString('latin1').replace(/\0+$/, '')
        assert(!/^\.(?:z?debug)/.test(name), 'unexpected PE debug section')
        const rva = bin.readUInt32LE(row + 12), size = bin.readUInt32LE(row + 16), raw = bin.readUInt32LE(row + 20)
        if (debugRVA >= rva && debugRVA + debugSize <= rva + size) debugOffset = raw + debugRVA - rva
      }
      assert.notEqual(debugOffset, undefined)
      const debugTypes = []
      for (let i = debugOffset; i < debugOffset + debugSize; i += 28) debugTypes.push(bin.readUInt32LE(i + 12))
      assert(debugTypes.includes(16), 'missing IMAGE_DEBUG_TYPE_REPRO')
      assert(!debugTypes.includes(2), 'unexpected CodeView debug metadata')
      if (standalone) {
        const packedHash = sha256(bin)
        const standaloneHash = sha256(readFileSync(resolve(standalone)))
        assert.equal(standaloneHash, packedHash, 'Windows standalone and split package PE digests differ')
        console.log(id, 'matched standalone SHA-256', packedHash)
      }
      break
    }
  }
  console.log(id, 'binary format and package metadata passed')
}
