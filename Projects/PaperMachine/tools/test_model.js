#!/usr/bin/env node
// Checks the process model in oip/parts/user.paper-machine/behavior.js against the numbers printed in chapter 3
// of "Interactive Control Engineering" vol. 6. No PLC: the valves are moved by hand (scenario 1 and 2).
//   node tools/test_model.js
'use strict'
const path = require('path'), M = require('./oip_mock')
const FILE = path.join(__dirname, '..', 'oip', 'parts', 'user.paper-machine', 'behavior.js')
let fails = 0
function near(what, got, want, tol) {
  const ok = Math.abs(got - want) <= tol
  if (!ok) fails++
  console.log(`${ok ? 'ok  ' : 'FAIL'} ${what}: ${got.toFixed(3)} (book ${want}, +/-${tol})`)
}
// a machine on the design line-up, with every tag wired to its own param name
function machine() {
  const spec = M.load(FILE), p = M.defaults(spec)
  for (const [k, d] of Object.entries(spec.params)) if (d.type === 'tag') p[k] = k
  const c = M.makeCtx(spec, p, 1 / 60)
  Object.assign(c.tags, { driveCmd: true, pumpCmd: true, steamCmd: true, stockValve: 5500, steamValve: 6000, speedRef: 10000, timeScale: 20, scanPeriod: 200, lineUpCmd: true })
  M.step(spec, c)
  const t = c.tags
  return { t, run(s) { for (let i = 0; i < s * 3; i++) M.step(spec, c) },
    get B() { return t.trueBw / 100 }, get m() { return t.trueMoist / 1000 }, get P() { return t.pt301 / 10 } }
}
// hold the group pressure with PIC-301's own PI tuning (0.45 % per kPa, 20 s), 1 s at a time
function holdP(q, P, s) {
  let I = q.t.steamValve / 100
  for (let i = 0; i < s; i++) { const e = P - q.P; I += 0.45 * e / 20; q.t.steamValve = Math.max(0, Math.min(10000, 100 * (I + 0.45 * e))); q.run(1) }
}

let q = machine(); q.run(600)
near('design basis weight, g/m2', q.B, 80.0, 0.02)
near('design moisture, %', q.m, 5.5, 0.02)
near('shell 1, C', q.t.shell1 / 10, 112.9, 0.15); near('shell 2, C', q.t.shell2 / 10, 138.0, 0.15); near('shell 3, C', q.t.shell3 / 10, 125.5, 0.15)
near('steam, kg/min', q.t.steamFlow / 10, 969, 2)
near('group pressure, kPa', q.P, 306, 0.5)

q = machine(); q.t.stockValve = 5700; q.run(1500)
near('stock +2 %, steam valve fixed: weight change', q.B - 80, 4.58, 0.04)
near('stock +2 %, steam valve fixed: moisture change', q.m - 5.5, 1.86, 0.03)
q = machine(); q.t.steamValve = 6600; q.run(1500)
near('steam valve +6 %: moisture change', q.m - 5.5, -1.79, 0.03)
near('steam valve +6 %: weight change', q.B - 80, -1.48, 0.03)

// the gain matrix at constant group pressure (3.24), by finite steps
const gain = (dx, dP) => { const r = [1, -1].map((s) => { const a = machine(); a.t.stockValve += s * dx * 100; holdP(a, 306 + s * dP, 1500); return [a.B, a.m] }); return [0, 1].map((i) => (r[0][i] - r[1][i]) / 2) }
const [k11, k21] = gain(1, 0), [a12, a22] = gain(0, 10)
near('K11, g/m2 per % stock', k11, 2.207, 0.03); near('K21, points per % stock', k21, 0.889, 0.02)
near('K12, g/m2 per kPa', a12 / 10, -0.0514, 0.002); near('K22, points per kPa', a22 / 10, -0.0607, 0.002)
near('relative gain', 1 / (1 - (a12 * k21) / (k11 * a22)), 1.517, 0.04)

q = machine(); q.t.dDryness = -200; q.run(1500)
near('felt plug, valves held: moisture change', q.m - 5.5, 3.43, 0.06)
q = machine(); q.t.dHeader = -1700; q.run(1500)
near('header dip, valves held: moisture change', q.m - 5.5, 8.06, 0.15)
q = machine(); q.t.dConsistency = -200; q.run(1500)
near('chest dilution, valves held: weight change', q.B - 80, -6.6, 0.1); near('chest dilution, valves held: moisture change', q.m - 5.5, -2.7, 0.1)

// the scanner: half a posted step late (figure 3.2)
q = machine(); q.run(20); q.t.stockValve = 5700
let tTrue = 0, tPost = 0
for (let s = 1; s < 150; s++) { q.run(1); if (!tTrue && q.B > 82.29) tTrue = s; if (!tPost && q.t.bwPosted / 100 > 82.29) tPost = s }
near('stock step: sheet half way, s', tTrue, 36, 2); near('stock step: posted value half way, s', tPost, 60, 2)
console.log(fails ? `${fails} failure(s)` : 'test_model: the model matches the book')
process.exit(fails ? 1 : 0)
