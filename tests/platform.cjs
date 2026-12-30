'use strict'
// Test what an offline consumer actually installs. No publication, lifecycle
// scripts, package symlinks or registry requests are needed.
const { mkdtempSync, readFileSync, rmSync, writeFileSync } = require('node:fs')
const { join, resolve } = require('node:path')
const assert = require('node:assert/strict')

const target = process.platform + '-' + process.arch + (process.platform === 'linux' ? '-gnu' : '')
const output = resolve(process.argv[2] || 'npm')
const cwd = mkdtempSync(join(process.cwd(), '.gonapi-consumer-'))
const json = file => JSON.parse(readFileSync(file, 'utf8'))
const run = require('./run.cjs')(cwd)
const npm = (...args) => run('npm', [...args, '--offline', '--ignore-scripts', '--no-fund', '--no-audit'])

function packed(folder, expected) {
  const [pkg] = JSON.parse(npm('pack', join(output, folder), '--json'))
  assert.deepEqual(pkg.files.map(file => file.path).sort(), [...expected, 'THIRD-PARTY-NOTICES.txt'].sort())
  return pkg.filename
}

function expectFailure(name, expected) {
  for (const mode of ['commonjs', 'module']) {
    const load = mode === 'module' ? 'await import' : 'require'
    run(process.execPath, ['--input-type=' + mode, '-e', `
      try {
        ${load}(${name})
        process.exitCode = 1
      } catch (error) {
        if (error.code !== 'MODULE_NOT_FOUND' || error.message !== ${JSON.stringify(expected)}) process.exitCode = 1
      }
    `])
  }
}

try {
  const main = json(join(output, 'main', 'package.json'))
  const platform = json(join(output, target, 'package.json'))
  assert.equal(main.optionalDependencies[platform.name], platform.version)
  assert.deepEqual(platform.os, [process.platform])
  assert.deepEqual(platform.cpu, [process.arch])
  if (process.platform === 'linux') assert.deepEqual(platform.libc, ['glibc'])

  writeFileSync(join(cwd, 'package.json'), '{"private":true}')
  const root = packed('main', ['package.json', 'index.js', 'index.mjs', 'index.d.ts'])
  const native = packed(target, ['package.json', 'addon.node'])
  const name = JSON.stringify(main.name)
  const diagnostic = 'Missing native package or binary for ' + platform.name + '. Reinstall with optional dependencies enabled.'
  npm('install', '--omit=optional', './' + root)
  expectFailure(name, diagnostic)

  // Model a registry-provided optional package with an offline tarball.
  npm('install', '--save-optional', './' + native)
  const dir = join(cwd, 'node_modules', platform.name)
  rmSync(join(dir, 'addon.node'))
  expectFailure(name, diagnostic)
  writeFileSync(join(dir, 'package.json'), '{"main":"index.js"}')
  writeFileSync(join(dir, 'index.js'), "throw Object.assign(Error('application failure'), {code:'MODULE_NOT_FOUND'})")
  expectFailure(name, 'application failure')
  npm('ci', '--include=optional')
  const checks = `
    if (add(4, 5) !== 9 || new Counter().increment() !== 1) throw Error('runtime mismatch')
    if (await doubleAsync(4) !== 8) throw Error('async mismatch')
  `
  run(process.execPath, ['--input-type=commonjs', '-e', `
    const { add, Counter, doubleAsync } = require(${name})
    ;(async () => { ${checks} })().catch(() => { process.exitCode = 1 })
  `])
  run(process.execPath, ['--input-type=module', '-e', `
    import { add, Counter, doubleAsync } from ${name}
    ${checks}
  `])
  const consumer = `
    import type { User } from ${name}
    import { add, makeUser, doubleAsync } from ${name}
    const user: User = makeUser(1)
    const answer: Promise<number> = doubleAsync(add(user.id, user.age))
    // @ts-expect-error ensure the package didn't resolve as any
    add(user.name, user.id)
  `
  for (const ext of ['mts', 'cts']) writeFileSync(join(cwd, 'sample.' + ext), consumer)
  run(process.execPath, [require.resolve('typescript/bin/tsc', { paths: [cwd] }), '--strict',
    '--target', 'es2022', '--module', 'nodenext', '--types', 'node', '--noEmit', 'sample.mts', 'sample.cts'])
  console.log('Offline install, CJS, ESM and TypeScript consumers passed for ' + target)
} catch (error) {
  console.error('Platform smoke failed:', error.code || error.message)
  process.exitCode = 1
} finally {
  rmSync(cwd, { recursive: true, force: true })
}
