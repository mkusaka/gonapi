'use strict'

// Exercise a real npm dependency resolution and lockfile without publishing or
// contacting a public registry. Cross CI installs the exact transferred tgz files
// from the Linux build host. Host CI packs the local package directories first.
const { fork } = require('node:child_process')
const { once } = require('node:events')
const { existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } = require('node:fs')
const { join, resolve } = require('node:path')
const assert = require('node:assert/strict')
const { createSet, readSet, digest } = require('./archives.cjs')

const target = process.platform + '-' + process.arch + (process.platform === 'linux' ? '-gnu' : '')
const cwd = mkdtempSync(join(process.cwd(), '.gonapi-consumer-'))
const json = file => JSON.parse(readFileSync(file, 'utf8'))
const run = require('./run.cjs')(cwd, 180_000)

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

function hostSet(records) {
  const main = records.find(record => record.folder === 'main').meta
  const native = records.find(record => record.folder === target)
  assert(native, 'missing destination archive')
  const platform = native.meta
  assert.equal(main.optionalDependencies[platform.name], platform.version)
  if (process.env.CANDIDATE_VERSION) assert.equal(main.version, process.env.CANDIDATE_VERSION)
  assert.deepEqual(platform.os, [process.platform])
  assert.deepEqual(platform.cpu, [process.arch])
  assert.equal(main.engines.node, '>=22')
  assert.equal(platform.engines.node, main.engines.node)
  if (process.platform === 'linux') assert.deepEqual(platform.libc, ['glibc'])
  return { main, platform, native }
}

async function exercise() {
  const args = process.argv.slice(2)
  let records
  let advancedRecords = []
  if (args[0] === '--archives') {
    assert(args.length === 2 || args.length === 3)
    records = readSet(args[1])
    if (args[2]) advancedRecords = readSet(args[2])
  } else {
    assert(args.length <= 1)
    const root = resolve(args[0] || 'npm')
    const archivePath = join(cwd, 'archives')
    createSet(root, archivePath)
    records = readSet(archivePath)
  }
  const { main, platform, native } = hostSet(records)
  const advanced = advancedRecords.length ? hostSet(advancedRecords) : null
  writeFileSync(join(cwd, 'package.json'), '{"private":true}')
  writeFileSync(join(cwd, '.npmrc'), '')
  const table = join(cwd, 'registry.json')
  writeFileSync(table, JSON.stringify([...records, ...advancedRecords]))
  const child = fork(join(__dirname, 'registry.cjs'), [table], { stdio: ['ignore', 'ignore', 'ignore', 'ipc'] })
  const exited = once(child, 'exit')
  try {
    const [origin] = await Promise.race([once(child, 'message'), exited.then(() => { throw Error('registry exited') })])
    assert.match(origin, /^http:\/\/127\.0\.0\.1:[0-9]+$/)
    // Use an isolated cache and user config. Every package name and tarball
    // comes from the local read-only registry.
    const npm = (...args) => run('npm', [...args, '--registry=' + origin,
      '--cache=' + join(cwd, 'cache'), '--userconfig=' + join(cwd, '.npmrc'),
      '--ignore-scripts', '--no-fund', '--no-audit', '--fetch-retries=0'])
    const spec = main.name + '@' + main.version
    const name = JSON.stringify(main.name)
    const diagnostic = 'Missing native package or binary for ' + platform.name + '. Reinstall with optional dependencies enabled.'
    npm('install', '--omit=optional', spec)
    expectFailure(name, diagnostic)
    npm('install', '--include=optional', spec, ...(advanced ? [advanced.main.name + '@' + advanced.main.version] : []))
    const root = json(join(cwd, 'package.json'))
    assert.equal(root.optionalDependencies, undefined)
    assert.equal(root.dependencies[platform.name], undefined, 'native package must resolve transitively')
    const lock = json(join(cwd, 'package-lock.json'))
    function validateInstall(set, list, lock) {
      const key = 'node_modules/' + set.platform.name
      assert.equal(lock.packages[key].version, set.platform.version)
      assert.equal(lock.packages[key].optional, true)
      assert.equal(lock.packages[key].integrity, set.native.integrity)
      for (const r of list.filter(x => x.folder !== 'main' && x.folder !== target)) {
        assert(!existsSync(join(cwd, 'node_modules', r.meta.name)), 'incorrect platform package installed')
      }
      const dir = join(cwd, key)
      assert.equal(digest('sha256', readFileSync(join(dir, 'addon.node'))), set.native.nativeSha256)
      return dir
    }
    const dir = validateInstall({ main, platform, native }, records, lock)
    if (advanced) validateInstall(advanced, advancedRecords, lock)
    rmSync(join(dir, 'addon.node'))
    expectFailure(name, diagnostic)
    writeFileSync(join(dir, 'package.json'), '{"main":"index.js"}')
    writeFileSync(join(dir, 'index.js'), "throw Object.assign(Error('application failure'), {code:'MODULE_NOT_FOUND'})")
    expectFailure(name, 'application failure')
    npm('ci', '--offline', '--include=optional')
    validateInstall({ main, platform, native }, records, lock)
    if (advanced) validateInstall(advanced, advancedRecords, lock)
    const checks = `
      const original = new Counter()
      if (add(4, 5) !== 9 || original.increment() !== 1) throw Error('runtime mismatch')
      const alias = counterAlias(original)
      if (!(alias instanceof Counter) || alias === original || alias.increment() !== 2) throw Error('class transfer mismatch')
      original.dispose()
      if (alias.increment() !== 3) throw Error('shared class handle closed early')
      alias.dispose()
      if (await doubleAsync(4) !== 8) throw Error('async mismatch')
      if (typeof $gonapi.configure !== 'function' || typeof $gonapi.stats !== 'function') throw Error('missing async runtime')
      if (typeof iterate !== 'function') throw Error('missing stream helper')
      let closed = 0
      const stream = iterate({next: async () => [42, true], stop: () => { closed++ }, dispose: () => { closed++ }})
      const value = await stream.next()
      if (value.value !== 42 || value.done) throw Error('stream helper mismatch')
      if (!(await stream.return()).done || closed !== 2) throw Error('stream helper cleanup mismatch')
    `
    run(process.execPath, ['--input-type=commonjs', '-e', `
      const { add, Counter, counterAlias, doubleAsync, $gonapi } = require(${name})
      const { iterate } = require(${JSON.stringify(main.name + '/stream')})
      ;(async () => { ${checks} })().catch(() => { process.exitCode = 1 })
    `])
    run(process.execPath, ['--input-type=module', '-e', `
      import { add, Counter, counterAlias, doubleAsync, $gonapi } from ${name}
      import { iterate } from ${JSON.stringify(main.name + '/stream')}
      ${checks}
    `])
    const consumer = `
      import type { User } from ${name}
      import { add, makeUser, doubleAsync, $gonapi } from ${name}
      import { iterate } from ${JSON.stringify(main.name + '/stream')}
      const iterable = iterate({
        next: async () => [1, true] as [number, boolean],
        stop: () => {}, dispose: () => {}
      })
      const nextValue: Promise<IteratorResult<number>> = iterable.next()
      // @ts-expect-error stream helper must be typed and yields numbers
      const invalidValue: Promise<IteratorResult<string>> = iterable.next()
      const user: User = makeUser(1)
      const answer: Promise<number> = doubleAsync(add(user.id, user.age))
      $gonapi.stats()
      // @ts-expect-error ensure the package didn't resolve as any
      add(user.name, user.id)
    ` + (advanced ? `
      import { big, Accumulator } from ${JSON.stringify(advanced.main.name)}
      const number: bigint = big(1n)
      const pending: Promise<number> = new Accumulator(2).increment(40)
      // @ts-expect-error int64 represented as bigint
      big(1)
    ` : '')
    for (const ext of ['mts', 'cts']) writeFileSync(join(cwd, 'sample.' + ext), consumer)
    run(process.execPath, [require.resolve('typescript/bin/tsc', { paths: [cwd] }), '--strict',
      '--target', 'es2022', '--module', 'nodenext', '--types', 'node', '--noEmit', 'sample.mts', 'sample.cts'])
    if (advanced) {
      run(process.execPath, ['--expose-gc', join(__dirname, 'advanced.cjs'), join(cwd, 'node_modules', advanced.main.name), join(cwd, 'node_modules', main.name)])
    }
    console.log('Registry install, offline lockfile restore, CJS, ESM and TypeScript passed for ' + target)
  } finally {
    child.kill()
    await exited
  }
}

exercise().catch(error => {
  console.error('Platform smoke failed:', error.code || error.message)
  process.exitCode = 1
}).finally(() => rmSync(cwd, { recursive: true, force: true, maxRetries: 3 }))
