'use strict'
// Compare fresh caches followed by an unchanged rebuild. Pre-install the
// toolchains and fetch dependencies; no downloads occur in measured steps.
const assert = require('node:assert/strict')
const { mkdtempSync, rmSync, mkdirSync, readFileSync } = require('node:fs')
const { createHash } = require('node:crypto')
const { tmpdir } = require('node:os')
const path = require('node:path')
const { spawnSync } = require('node:child_process')
const { performance } = require('node:perf_hooks')
const repo = path.resolve(__dirname,'..')
const temp = mkdtempSync(path.join(tmpdir(),'gonapi-build-bench-'))
const cli = path.join(temp,'gonapi')

function run(command,args,cwd,env,label,expectHit = false) {
  const start = performance.now()
  const result = spawnSync(command,args,{cwd,env:{...process.env,...env},encoding:'utf8',timeout:900000,maxBuffer:16*1024*1024})
  assert.equal(result.status,0,label+' failed')
  if (expectHit) assert.match(result.stderr + result.stdout, /cache-hit/, 'expected native artifact reuse')
  return Math.round(performance.now()-start)
}
try {
  run('go',['build','-trimpath','-o',cli,'./cmd/gonapi'],repo,{},'CLI build')
  const steps = [
    {label:'gonapi',go:true,cmd:cli,args:['build','-source','examples/basic','-out',path.join(temp,'dist'),'-compiler','system','-offline'],cwd:repo},
    {label:'napi-go',go:true,cmd:'go',args:['build','-trimpath','-buildmode=c-shared','-ldflags=-s -w','-o',path.join(temp,'baseline.node'),'.'],cwd:path.join(repo,'benchmarks/baseline')},
    {label:'napi-rs',go:false,cmd:'cargo',args:['build','--release','--locked','--offline'],cwd:path.join(repo,'benchmarks/napi-rs')},
  ]
  console.log(JSON.stringify({platform:process.platform,arch:process.arch,profile:'fresh-cache-then-warm',goWorkers:2,cargoJobs:2}))
  for (const step of steps) {
    const cache = path.join(temp,"cache-"+step.label)
    mkdirSync(cache)
    const env = step.go?{GOCACHE:cache,GOPROXY:'off',GOTOOLCHAIN:'local',GOMAXPROCS:'2'}:{CARGO_TARGET_DIR:cache,CARGO_BUILD_JOBS:'2'}
    const times = []
    for(let pass=0;pass<2;pass++) times.push(run(step.cmd,step.args,step.cwd,env,step.label))
    console.log(JSON.stringify({implementation:step.label,coldMs:times[0],warmMs:times[1]}))
  }
  if (process.argv.includes('--managed-cache')) {
    const cache = path.join(temp, 'cache-gonapi-managed')
    mkdirSync(cache)
    const env = { GOCACHE:cache, GOPROXY:'off', GOTOOLCHAIN:'local', GOMAXPROCS:'2' }
    const output = path.join(temp, 'managed-dist')
    const args = ['build','-source','examples/basic','-out',output,'-compiler','zig','-offline']
    const digest = () => createHash('sha256').update(readFileSync(path.join(output,'addon.node'))).digest('hex')
    const coldMs = run(cli,[...args,'-cache'],repo,env,'managed cold')
    const original = digest()
    const cachedMs = run(cli,[...args,'-cache'],repo,env,'managed cache hit',true)
    assert.equal(digest(),original)
    const warmMs = run(cli,[...args,'-cache=false'],repo,env,'managed fresh link')
    assert.equal(digest(),original)
    console.log(JSON.stringify({implementation:'gonapi-managed-zig',coldMs,cachedMs,warmMs,identical:true}))
  }
} finally {
  rmSync(temp,{recursive:true,force:true})
}
