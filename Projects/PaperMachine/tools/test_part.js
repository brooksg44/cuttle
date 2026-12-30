#!/usr/bin/env node
// Offline checks of the OIP side, no app needed:
//  1. every scene part's params are params its package declares, with a legal value
//  2. the machine rig (manifest.json) and its behavior agree on joints, lamps and text params
//  3. the machine with no PLC sits stopped, the line-up holds the design point, a break parts the web, and every
//     output stays inside a 16-bit register
//   node tools/test_part.js
'use strict'
const fs = require('fs'), path = require('path'), M = require('./oip_mock')
const ROOT = path.join(__dirname, '..', 'oip')
let fails = 0
const check = (ok, msg) => { if (!ok) { fails++; console.log('FAIL ' + msg) } }

const scene = JSON.parse(fs.readFileSync(path.join(ROOT, 'scene.json'), 'utf8'))
const project = JSON.parse(fs.readFileSync(path.join(ROOT, 'project.json'), 'utf8'))
const specs = {}
for (const pkg of project.packages) {
  const id = path.basename(pkg)
  check(fs.existsSync(path.join(ROOT, pkg, 'manifest.json')), `package ${pkg} has no manifest.json`)
  const b = path.join(ROOT, pkg, 'behavior.js')
  if (fs.existsSync(b)) specs[id] = M.load(b)
}
for (const p of scene.parts) {
  const spec = specs[p.packageId]
  check(project.packages.some((k) => path.basename(k) === p.packageId), `${p.id}: package ${p.packageId} not in project.json`)
  if (!spec) continue
  for (const [k, v] of Object.entries(p.params || {})) {
    const d = spec.params && spec.params[k]
    check(!!d, `${p.id}: param ${k} is not declared by ${p.packageId}`)
    if (d && d.options) check(d.options.map((o) => (typeof o === 'object' ? o.value : o)).includes(v), `${p.id}: ${k}=${v} not one of its options`)
  }
}

const man = JSON.parse(fs.readFileSync(path.join(ROOT, 'parts', 'user.paper-machine', 'manifest.json'), 'utf8'))
const spec = specs['user.paper-machine']
const g = man.geometry
const mj = new Set(g.joints.map((j) => j.name)), ml = new Set(g.links.flatMap((l) => (l.lamps || []).map((x) => x.name)))
const names = (x) => new Set(Array.isArray(x) ? x.map((e) => (typeof e === 'object' ? e.name : e)) : Object.keys(x || {}))
const sj = names(spec.joints), sl = names(spec.lamps)
for (const j of sj) check(mj.has(j), `behavior joint ${j} not in the rig`)
for (const j of mj) check(sj.has(j), `rig joint ${j} not driven`)
for (const l of sl) check(ml.has(l), `behavior lamp ${l} not in the rig`)
for (const l of ml) check(sl.has(l), `rig lamp ${l} not driven`)
for (const l of g.links) if (l.shape.textParam) check(!!spec.params[l.shape.textParam], `rig label ${l.name}: param ${l.shape.textParam} not declared`)

const params = Object.assign(M.defaults(spec), scene.parts.find((p) => p.id === 'machine').params)
const ctx = M.makeCtx(spec, params)
const t = ctx.tags, jr = Object.fromEntries(g.joints.map((j) => [j.name, j]))
function run(seconds) {
  for (let i = 0; i < 60 * seconds; i++) {
    M.step(spec, ctx)
    for (const [k, v] of Object.entries(ctx.joints)) if (!(v >= jr[k].min - 1e-3 && v <= jr[k].max + 1e-3)) { check(false, `joint ${k} = ${v} outside ${jr[k].min}..${jr[k].max}`); return }
    for (const [k, v] of Object.entries(t)) if (typeof v === 'number' && !(Math.abs(v) <= 32767)) { check(false, `${k} = ${v} out of int16`); return }
  }
}
const A = params, near = (v, want, tol, what) => check(Math.abs(v - want) <= tol, `${what}: ${v}, want ${want}`)
run(30)                                                     // no PLC
check(!t[A.driveRunning] && !t[A.sheetAtReel] && t[A.speed] === 0, 'with no PLC the machine should sit stopped')
// what the PLC holds at the design line-up
Object.assign(t, { [A.driveCmd]: true, [A.pumpCmd]: true, [A.steamCmd]: true, [A.stockValve]: 5500, [A.steamValve]: 6000, [A.speedRef]: 10000, [A.scanPeriod]: 200, [A.timeScale]: 10, [A.lineUpCmd]: true })
run(30); t[A.lineUpCmd] = false; run(30)
near(t[A.trueBw] / 100, 80, 0.02, 'line-up basis weight'); near(t[A.trueMoist] / 1000, 5.5, 0.02, 'line-up moisture')
check(ctx.joints.web6 === 0 && t[A.threaded], 'line-up: the web should be up and threaded')
for (const l of g.links) if (l.shape.textFrom) check(typeof ctx.displayData[l.shape.textFrom] === 'string', `readout ${l.name}: ${l.shape.textFrom} is never published`)
const n0 = t[A.scanCount]; t[A.breakCmd] = true; run(1); t[A.breakCmd] = false; run(20)
check(!t[A.sheetAtReel] && ctx.joints.web6 < -3.9, 'a break should part the web and drop it')
check(t[A.scanCount] - n0 <= 1, 'the gauge must not post passes with no sheet')
t[A.threadCmd] = true; run(20)
check(t[A.sheetAtReel] && t[A.threaded] && t[A.scanCount] > n0 + 1, 'THREAD should bring the web and the gauge back')
console.log(fails ? `${fails} failure(s)` : 'test_part: all checks passed')
process.exit(fails ? 1 : 0)
