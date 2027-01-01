'use strict'

// Local, read-only registry fixture. Serve only explicitly reviewed archives.
// Never contacts a registry or performs a publication.
const { createServer } = require('node:http')
const { createReadStream, readFileSync } = require('node:fs')

const records = JSON.parse(readFileSync(process.argv[2], 'utf8'))
let origin
const byName = new Map(records.map(record => [record.meta.name, record]))
const byTarball = new Map(records.map(record => ['/tarballs/' + encodeURIComponent(record.filename), record]))
const registry = createServer((req, res) => {
  const path = new URL(req.url, origin).pathname
  if (req.method !== 'GET' && req.method !== 'HEAD') {
    res.writeHead(405).end()
    return
  }
  const archive = byTarball.get(path)
  if (archive) {
    res.writeHead(200, { 'content-type': 'application/octet-stream' })
    if (req.method === 'HEAD') res.end()
    else createReadStream(archive.tarball).on('error', () => res.destroy()).pipe(res)
    return
  }
  let record
  try { record = byName.get(decodeURIComponent(path.slice(1))) } catch {}
  if (!record) {
    res.writeHead(404).end()
    return
  }
  const { meta, integrity, shasum, filename } = record
  const version = { ...meta, dist: { integrity, shasum, tarball: origin + '/tarballs/' + encodeURIComponent(filename) } }
  const body = JSON.stringify({ name: meta.name, 'dist-tags': { latest: meta.version }, versions: { [meta.version]: version } })
  res.writeHead(200, { 'content-type': 'application/json' })
  res.end(req.method === 'HEAD' ? undefined : body)
})
registry.listen(0, '127.0.0.1', () => {
  origin = 'http://127.0.0.1:' + registry.address().port
  process.send(origin)
})
