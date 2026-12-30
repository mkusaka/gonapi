'use strict'

// Run after both host builds. Report only controlled labels and digests.
const { createHash } = require('node:crypto')
const { readFileSync, readdirSync } = require('node:fs')
const { homedir } = require('node:os')
const { join, resolve } = require('node:path')

const roots = [resolve('.'), homedir(), process.env.RUNNER_TEMP]
  .filter(root => root && root.length > 3)
  .flatMap(root => [root, root.replaceAll('\\', '/')])

function inspect(dir) {
  let digest
  for (const name of readdirSync(dir)) {
    const content = readFileSync(join(dir, name))
    if (roots.some(root => content.includes(root) || content.includes(Buffer.from(root, 'utf16le')))) {
      throw Error('Build or home directory embedded in output')
    }
    if (name === 'addon.node') digest = createHash('sha256').update(content).digest('hex')
  }
  return digest
}

const single = inspect('dist')
const platforms = readdirSync('npm', { withFileTypes: true })
  .filter(entry => entry.isDirectory()).map(entry => inspect(join('npm', entry.name))).filter(Boolean)
if (!single || platforms.length !== 1) throw Error('Expected two host builds')
console.log('Single package SHA-256', single)
console.log('Platform package SHA-256', platforms[0])
if (process.platform === 'linux' && single !== platforms[0]) {
  throw Error('Native artifacts differ between build and pack')
}
