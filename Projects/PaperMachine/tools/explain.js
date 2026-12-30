#!/usr/bin/env node
// The "offline" figures in docs/LEARN.md, section by section. It runs the machine and the control law together in
// this process (tools/closed_loop.js), so it needs no controller and no OIP. The PLC programs are the real thing:
// tools/lesson.js measures those, and lands close to these figures, not exactly on them.
//
//   node tools/explain.js            every lesson, about half a minute
//   node tools/explain.js 5 8        only those
'use strict'
const { run, swing } = require('./closed_loop')
const LAG = 0.3                                    // process s each way, about what the bench has
const NOISE = [1, { tags: { noisePct: 100 } }]     // the gauge's own noise; without it the gauge is perfect
const FROZEN = { wic: [1e-9, 1e9], mic: [1e-9, 1e9] }
const go = (o) => run({ lag: LAG, ...o })

const f = (v, d = 2) => v.toFixed(d)
const range = (a, d = 2) => a.map((v) => v.toFixed(d)).filter((v, i, all) => all.indexOf(v) === i).sort((x, y) => x - y).filter((v, i, all) => i === 0 || i === all.length - 1).join(' to ')
const at = (rows, t) => rows.find((r) => r.t >= t - 0.01) || rows[rows.length - 1]
function table(head, body) {
  const all = [head, ...body].map((r) => r.map(String)), w = head.map((_, i) => Math.max(...all.map((r) => r[i].length)))
  for (const r of all) console.log('  ' + r.map((c, i) => (i ? c.padStart(w[i]) : c.padEnd(w[i]))).join('   '))
  console.log()
}
const note = (s) => console.log('  ' + s)
// what the sheet did after t0, against setpoints B and M; off-spec tonnes count from t0
function judge(rows, t0, B, M) {
  const s = { peakB: 0, peakM: 0, tB: 0, tM: 0, lastB: 0, lastM: 0, firstB: null, off: 0, offB: 0, offM: 0, loM: 99, hiM: 0 }
  for (const r of rows) {
    if (r.t < t0 || !r.sheet || !(r.bw > 0)) continue
    const b = r.bw - B, m = r.mo - M, t = r.t - t0, tonnes = r.bw * r.speed * 8 * 60 / 1e6 / 36000
    const outB = Math.abs(b) > 0.8, outM = Math.abs(m) > 0.3
    if (Math.abs(b) > Math.abs(s.peakB)) { s.peakB = b; s.tB = t }
    if (Math.abs(m) > Math.abs(s.peakM)) { s.peakM = m; s.tM = t }
    if (outB) s.lastB = t; else if (s.firstB === null) s.firstB = t
    if (outM) s.lastM = t
    if (outB || outM) s.off += tonnes
    if (outB) s.offB += tonnes
    if (outM) s.offM += tonnes
    s.loM = Math.min(s.loM, r.mo); s.hiM = Math.max(s.hiM, r.mo)
  }
  return s
}

const LESSONS = {
  1() {
    const runs = [['stock +2 %', { stock: 57 }], ['steam +6 %', { valve: 66 }], ['both', { stock: 57, valve: 66 }], ['stock -2 %', { stock: 53 }]]
      .map(([n, v]) => [n, go({ manual: true, end: 1500, at: [[120, v]] })])
    const line = (n, r) => [n, f(r.bw), f(r.bw * (1 - r.mo / 100)), f(r.bw * r.mo / 100), f(r.mo), f(r.p, 0)]
    table(['valves by hand', 'weight', 'fiber', 'water', 'moisture', 'kPa'],
      [line('start', at(runs[0][1], 119)), ...runs.map(([n, r]) => line(n, at(r, 1499)))])
  },
  2() {
    const dist = []
    const rows = [['gain 0.32', {}], ['gain 0.9', { wic: [0.9, 70] }], ['gain 0.9, production loop off', { wic: [0.9, 70], prod: false }], ['every loop frozen', { ...FROZEN, prod: false }]].map(([n, o]) => {
      const readings = [], r = go({ end: 1140.1, readings, at: [NOISE], ...o }), g = readings.filter((x) => x.t >= 790), w = r.filter((x) => x.t >= 790)
      const span = (k) => f(Math.max(...g.map((x) => x[k])) - Math.min(...g.map((x) => x[k])))
      const far = (k, sp) => f(Math.max(...r.filter((x) => x.t >= 60).map((x) => Math.abs(x[k] - sp))))
      dist.push([n, far('bw', 80), far('mo', 5.5)])
      return [n, span('bw'), f(swing(r, 790, 1140, 'bw')), span('mo'), f(swing(r, 790, 1140)), f(w.reduce((s, x, i) => s + (i ? Math.abs(x.stock - w[i - 1].stock) : 0), 0), 1)]
    })
    table(['highest minus lowest, 350 s', 'weight: gauge', 'sheet', 'moisture: gauge', 'sheet', 'stock valve travel, %'], rows)
    table(['sheet, farthest from setpoint, whole run', 'weight, g/m2', 'moisture, points'], dist)
  },
  3() {
    const bad = (T, kc, ti = 60) => go({ T, wic: [0.5, 60], mic: [kc, ti], end: 1400, at: [[120, { mo: 5 }]] })
    table(['moisture gain, integral 60 s', '20 s pass', '8 s pass'], [32, 40, 44, 50].map((k) => [k, ...[20, 8].map((T) => f(swing(bad(T, k), 1050, 1400)))]))
    const r = bad(20, 44), w = r.filter((x) => x.t >= 1050), mid = w.reduce((s, x) => s + x.mo, 0) / w.length
    const up = w.filter((x, i) => i && w[i - 1].mo < mid && x.mo >= mid)
    const ext = (k, d) => `${f(Math.min(...w.map((x) => x[k])), d)} to ${f(Math.max(...w.map((x) => x[k])), d)}`
    note(`gain 44, 20 s: moisture ${ext('mo', 1)} %, one cycle about ${f((up[up.length - 1].t - up[0].t) / (up.length - 1), 0)} s, steam valve ${ext('valve', 0)} %, pressure setpoint ${ext('psp', 0)} kPa`)
    const good = bad(20, 18, 90)
    note(`gain 18, integral 90 s, 20 s pass: swing ${f(swing(good, 1050, 1400))}, in tolerance for good after ${f(judge(good, 120, 80, 5).lastM, 0)} s\n`)
  },
  4() {
    const r = go({ end: 900, at: [[120, { bw: 88 }]] }), j = judge(r, 120, 88, 5.5)
    table(['s after the change', 'moisture', 'pressure SP', 'stock', 'weight'], [0, 20, 40, 60, 100, 200].map((t) => { const x = at(r, 120 + t); return [t, f(x.mo), f(x.psp, 0), f(x.stock), f(x.bw, 1)] }))
    note(`peak ${f(j.peakM)} points at ${f(j.tM, 0)} s, back for good after ${f(j.lastM, 0)} s; off-spec ${f(j.off)} t: moisture ${f(j.offM)}, weight ${f(j.offB)}, some of it both\n`)
  },
  5() {
    const rows = [['two loops', {}], ['decoupled', { decouple: true }], ['decoupled, gain 0.5', { decouple: true, wic: [0.5, 70] }], ['decoupled, gain 0.7', { decouple: true, wic: [0.7, 70] }]].map(([n, o]) => {
      const r = go({ end: 900, at: [[120, { bw: 88 }]], ...o }), j = judge(r, 120, 88, 5.5)
      const out = r.find((x) => x.t > 120 + j.firstB && Math.abs(x.bw - 88) > 0.8)
      return [n, f(j.peakM), f(j.firstB, 0), out ? f(out.t - 120, 0) : 'never', f(j.lastB, 0), f(Math.max(...r.map((x) => x.bw))), f(j.off), f(j.offM)]
    })
    table(['', 'worst moisture', 'weight in, s', 'out again', 'in for good', 'highest', 'off-spec, t', 'on moisture'], rows)
  },
  6() {
    for (const [n, swap] of [['right pairing', false], ['swapped', true]]) {
      const r = go({ swap, prod: false, end: 1500, at: [[150, { tags: { dConsistency: -150 } }]] })
      table([n + ', s after the dip', 'weight', 'moisture', 'stock', 'pressure SP'], [40, 200, 700, 1349].map((t) => { const x = at(r, 150 + t); return [t, f(x.bw, 1), f(x.mo, 1), f(x.stock, 1), f(x.psp, 0)] }))
    }
  },
  7() {
    const upset = (tags, first = {}) => go({ decouple: true, end: 900, at: [[1, { tags: first }], [150, { tags }]] })
    table(['', 'worst moisture', 'at, s', 'worst weight', 'at, s', 'off-spec, t', 'steam valve after 10 s', 'end'],
      [['header', { dHeader: -1700 }], ['felt', { dDryness: -200 }], ['dilution', { dConsistency: -200 }]].map(([n, tags]) => {
        const r = upset(tags), j = judge(r, 150, 80, 5.5)
        return [n, f(j.peakM), f(j.tM, 0), f(j.peakB), f(j.tB, 0), f(j.off), f(at(r, 160).valve, 0), f(at(r, 899).valve, 0)]
      }))
    table(['header sag, off-spec t', 'before', 'after', 'total', 'highest steam valve'], [['normal hood', {}], ['humid hood from the start', { dHood: 400 }]].map(([n, first]) => {
      const r = upset({ dHeader: -1700 }, first), a = judge(r.filter((x) => x.t < 150), 0, 80, 5.5).off, b = judge(r, 150, 80, 5.5).off
      return [n, f(a), f(b), f(a + b), f(Math.max(...r.map((x) => x.valve)), 0)]
    }))
  },
  8() {
    const brk = (T0, o = {}) => {
      const readings = [], r = go({ decouple: true, end: T0 + 650, readings, ...o, at: [NOISE, [T0 - 300, { tags: { breakCmd: true } }], [T0 - 299, { tags: { breakCmd: false } }], [T0, { tags: { threadCmd: true } }], [T0 + 50, { tags: { threadCmd: false } }]] })
      return { r, T0, j: judge(r, T0, 80, 5.5), first: readings.filter((x) => x.t > T0).slice(0, 4).map((x) => f(x.mo, 1)).join(', ') }
    }
    const line = (n, { r, T0, j, first }) => [n, first, f(j.loM), f(Math.max(...r.filter((x) => x.t >= T0).map((x) => x.psp)), 0), j.lastM > 645 ? 'not yet' : f(j.lastM, 0), f(j.off)]
    // the thread at 460 s puts the scanner head where it is in the lesson
    const normal = brk(460)
    table(['', 'first readings, %', 'driest', 'highest kPa SP', 'moisture back, s', 'off-spec, t'],
      [line('normal', normal), line('quality loops frozen', brk(460, FROZEN)), line('no two-pass cap', brk(460, { cap: 1e9 }))])
    const e = at(normal.r, 459)
    note(`empty dryers just before THREAD: group 2 shells ${f(e.shell2, 0)} C, steam condensed ${f(e.steam, 0)} kg/min, steam valve ${f(e.valve, 0)} %`)
    const all = []; for (let T0 = 450; T0 < 470; T0 += 2) all.push(brk(T0).j)
    note(`wherever the scanner head is: moisture back after ${range(all.map((j) => j.lastM), 0)} s, off-spec ${range(all.map((j) => j.off), 1)} t\n`)
  },
  9() {
    const rows = [['default', {}], ['default, no noise', { quiet: true }], ['10 s pass', { T: 10 }], ['10 s pass, gain 0.6, integral 60 s', { T: 10, wic: [0.6, 60] }], ['20 s pass, gain 0.6, integral 60 s', { wic: [0.6, 60] }]].map(([n, { quiet, ...o }]) => {
      const js = [0, 5, 10, 15].map((ph) => judge(go({ decouple: true, end: 1900, ...o, at: [...(quiet ? [] : [NOISE]), [120 + ph, { bw: 64, mo: 6, prod: 34 }]] }), 120 + ph, 64, 6))
      return [n, range(js.map((j) => j.off), 1), range(js.map((j) => j.firstB), 0), range(js.map((j) => j.lastB), 0), range(js.map((j) => j.hiM), 1)]
    })
    table(['four positions of the scanner head', 'off-spec, t', 'weight in, s', 'in for good, s', 'wettest, %'], rows)
  },
}

if (require.main === module) {
  const want = process.argv.slice(2), bad = want.filter((n) => !LESSONS[n])
  if (bad.length) { console.error(`no lesson ${bad.join(', ')}: node tools/explain.js [1 to 9 ...]`); process.exit(1) }
  for (const n of want.length ? want : Object.keys(LESSONS)) { console.log(`Lesson ${n}, offline\n`); LESSONS[n]() }
}
