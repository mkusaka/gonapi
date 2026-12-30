'use strict'

const { spawnSync } = require('node:child_process')
const { dirname, join } = require('node:path')

// Windows distributes npm.cmd beside node.exe. Run the same CLI entrypoint
// directly to preserve arguments containing spaces and avoid shell quoting.
module.exports = function runner(cwd, timeout = 90_000) {
  return function run(bin, args) {
    const action = bin === 'npm' ? args[0] : 'execution'
    if (bin === 'npm' && process.platform === 'win32') {
      args = [join(dirname(process.execPath), 'node_modules/npm/bin/npm-cli.js'), ...args]
      bin = process.execPath
    }
    const child = spawnSync(bin, args, { cwd, encoding: 'utf8', timeout })
    if (child.status !== 0) {
      // Child diagnostics may contain absolute paths. Keep CI messages relative.
      const code = child.error?.code || child.signal || child.status
      const detail = [child.stdout, child.stderr].join('\n').match(/TS\d+|ERR_[A-Z_]+|E[A-Z]{3,}/)?.[0] || ''
      throw Error(`consumer ${action} failed (${code}) ${detail}`)
    }
    return child.stdout
  }
}
