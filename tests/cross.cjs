'use strict'

// Inspect cross-built artifacts on the build host. Native CI also executes the
// packages built on their destination hosts.
const assert = require('node:assert/strict')
const { createHash } = require('node:crypto')
const { readFileSync } = require('node:fs')
const { join, resolve } = require('node:path')
const { homedir } = require('node:os')

const root = resolve(process.argv[2] || 'npm-cross')
// Optional second artifact from a standalone managed Zig build of the same
// source. Compare the entire PE image, including linker metadata.
const standalone = process.argv[3]
const sha256 = bytes => createHash('sha256').update(bytes).digest('hex')
const manifest = id => JSON.parse(readFileSync(join(root, id, 'package.json'), 'utf8'))
const main = manifest('main')
const targets = ['linux-x64-gnu', 'linux-arm64-gnu', 'darwin-arm64', 'win32-x64']
assert.equal(Object.keys(main.optionalDependencies).length, targets.length)
for (const id of targets) {
  const m = manifest(id)
  const [platform, cpu] = id.split('-')
  assert.deepEqual(m.os, [platform])
  assert.deepEqual(m.cpu, [cpu])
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
