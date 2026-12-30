#!/usr/bin/env node
// Runs one experiment on the running controller and measures the sheet, so every lesson in docs/LEARN.md can be
// repeated exactly. It only talks to cuttle (HTTP), so it works with OIP or with tools/oip_server.js.
//
//   node tools/lesson.js                 list the lessons
//   node tools/lesson.js decoupler       run one; watch the operator screen while it does
//   options: --speed 10   simulation speed (1 to 20)      --csv out.csv   save the trend
//            --noise 100  gauge noise, % (each lesson has its own default)
//            --set Tag=value,Tag=value   change any setpoint for the run, e.g. --set MIC_Kc=30,Decouple=true
//            --url http://127.0.0.1:8082
//
// Each lesson puts every setting back to its default, jumps the machine to the design line-up, and starts timing.
'use strict'
const fs = require('fs'), path = require('path')
const arg = (n, d) => { const i = process.argv.indexOf('--' + n); return i > 0 ? process.argv[i + 1] : d }
const URL_ = arg('url', 'http://127.0.0.1:8082'), SPEED = Math.max(1, Math.min(20, Number(arg('speed', 10))))

// setpoints that every lesson starts from, read from the project so they cannot drift apart
const DEFAULTS = {}
for (const line of fs.readFileSync(path.join(__dirname, '..', 'cuttle', 'tags', 'machine.yaml'), 'utf8').split('\n')) {
  const g = line.match(/name: (\w+), role: setpoint, type: (\w+), init: ([^,]+),/)
  if (g) DEFAULTS[g[1]] = g[2] === 'BOOL' ? g[3] === 'true' : Number(g[3])
}

// at: [process second, { tag: value } or an event]; t0: when the experiment's event happens; end: when to stop
const L = {
  valves: { title: '1. By hand: one step of each valve moves both qualities', t0: 120, end: 1000, noise: 0,
    set: { QcsAuto: false, ProdAuto: false, PIC_Auto: false }, at: [[120, { StockManual: 57 }]] },
  steam: { title: '1. By hand: the steam valve changes the basis weight too', t0: 120, end: 1000, noise: 0,
    set: { QcsAuto: false, ProdAuto: false, PIC_Auto: false }, at: [[120, { SteamManual: 66 }]] },
  hold: { title: '2. In automatic, nothing disturbed: the gauge noise goes into the paper', t0: 60, end: 1140, set: {}, at: [] },
  ringing: { title: '3. Moisture loop tuned for the 1.9 s transport delay, not the 21.9 s it really faces', t0: 120, end: 1400, noise: 0,
    set: { MIC_Kc: 44, MIC_Ti: 60, WIC_Kc: 0.5, WIC_Ti: 60 }, at: [[120, { MoistSP: 5.0 }]] },
  fastscan: { title: '3. The same bad tuning with an 8 s pass: only the gauge changed', t0: 120, end: 1400, noise: 0,
    set: { MIC_Kc: 44, MIC_Ti: 60, WIC_Kc: 0.5, WIC_Ti: 60, ScanPeriodSP: 8 }, at: [[120, { MoistSP: 5.0 }]] },
  interaction: { title: '4. +8 g/m2 with two independent loops', t0: 120, end: 900, noise: 0, set: {}, at: [[120, { WeightSP: 88 }]] },
  decoupler: { title: '5. +8 g/m2 with the decoupler', t0: 120, end: 900, noise: 0, set: { Decouple: true }, at: [[120, { WeightSP: 88 }]] },
  swapped: { title: '6. The wrong pairing, after a small consistency dip', t0: 150, end: 1500, noise: 0,
    set: { SwapPairing: true, ProdAuto: false }, at: [[150, { Dist_Consistency: -0.15 }]] },
  natural: { title: '6. The right pairing, same dip', t0: 150, end: 1500, noise: 0, set: { ProdAuto: false }, at: [[150, { Dist_Consistency: -0.15 }]] },
  header: { title: '7. Steam header sags 170 kPa: PIC-301 sees it at once', t0: 150, end: 900, set: { Decouple: true }, at: [[150, { Dist_Header: -170 }]] },
  felt: { title: '7. Felt plugs, press dryness -2: only the gauge can find out', t0: 150, end: 900, set: { Decouple: true }, at: [[150, { Dist_PressDryness: -2 }]] },
  dilution: { title: '7. Stock chest diluted 3.5 to 3.3 %', t0: 150, end: 900, set: { Decouple: true }, at: [[150, { Dist_Consistency: -0.2 }]] },
  break: { title: '8. Sheet break for five minutes, then rethread', t0: 450, end: 1100, set: { Decouple: true }, at: [[150, 'buttons.BREAK'], [450, 'buttons.THREAD']] },
  grade: { title: '9. Grade change: 80 to 64 g/m2, 5.5 to 6.0 %, 38.4 to 34 t/h', t0: 120, end: 1900, set: { Decouple: true },
    at: [[120, { WeightSP: 64, MoistSP: 6.0, ProdSP: 34 }]] },
}

const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
async function post(what, name, value) {
  const r = await fetch(`${URL_}/api/${what}`, { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ name, value }) })
  if (!r.ok) throw new Error(`${name}${value === undefined ? '' : ' := ' + value} refused: ${(await r.text()).trim()}`)
}
const write = (name, value) => post('point', name, value), send = (event) => post('event', event)
const WATCH = ['RunSeconds', 'SeqStep', 'WeightSP', 'MoistSP', 'QT401_BasisWeight', 'QT401_Moisture', 'True_BasisWeight', 'True_Moisture',
  'StockCmd', 'PressSP', 'PT301_Dryer', 'SCV301_Cmd', 'ST401_Speed', 'Production', 'OffSpecTonnes', 'TonnesMade', 'TT312_Shell2', 'QT401_ScanCount']
// the controller's own values, by the block that has them; everything else in WATCH is a point
const OWN = { RunSeconds: ['totals', 'RunSeconds'], SeqStep: ['seq', 'Step'], StockCmd: ['qcs', 'StockCmd'], PressSP: ['qcs', 'PressSP'],
  Production: ['qcs', 'Production'], OffSpecTonnes: ['totals', 'OffSpecTonnes'], TonnesMade: ['totals', 'TonnesMade'] }
async function read() {
  const s = await (await fetch(URL_ + '/api/state')).json(), points = Object.fromEntries(s.points.map((p) => [p.name, p.value]))
  const blocks = Object.fromEntries(s.instances.map((i) => [i.path, i.vars]))
  return Object.fromEntries(WATCH.map((k) => [k, OWN[k] ? blocks[OWN[k][0]][OWN[k][1]] : points[k]]))
}

const fx = (v, n = 2) => (v >= 0 ? ' ' : '') + v.toFixed(n)
function report(l, rows) {
  const T = l.t0, before = rows.filter((r) => r.t < T && r.t > T - 40), after = rows.filter((r) => r.t >= T && r.True_BasisWeight > 0)
  if (!after.length) { console.log('no sheet at the frame after the event'); return }
  const last = rows[rows.length - 1], first = before[before.length - 1] || rows[0]
  const peak = (f) => after.reduce((a, r) => (Math.abs(f(r)) > Math.abs(f(a)) ? r : a))
  const eB = (r) => r.True_BasisWeight - r.WeightSP, eM = (r) => r.True_Moisture - r.MoistSP
  const settle = (f, tol) => { let t = 0; for (const r of after) if (Math.abs(f(r)) > tol) t = r.t - T; return after.length && last.t - T - t < 15 ? 'not in band at the end' : t ? fx(t, 0) + ' s' : ' never left' }
  const range = (k, a, b) => { const v = rows.filter((r) => r.t >= a && r.t <= b && r[k] > 0).map((r) => r[k]); return Math.max(...v) - Math.min(...v) }
  const pb = peak(eB), pm = peak(eM)
  console.log(`                       before    end     change`)
  for (const [n, k, d] of [['basis weight, g/m2', 'True_BasisWeight', 2], ['moisture, %', 'True_Moisture', 2], ['stock valve, %', 'StockCmd', 2],
    ['dryer pressure, kPa', 'PT301_Dryer', 1], ['steam valve, %', 'SCV301_Cmd', 1], ['speed, m/min', 'ST401_Speed', 0]])
    console.log(`  ${n.padEnd(20)} ${first[k].toFixed(d).padStart(7)} ${last[k].toFixed(d).padStart(7)}  ${fx(last[k] - first[k], d)}`)
  console.log(`  worst weight error     ${fx(eB(pb))} g/m2, ${(pb.t - T).toFixed(0)} s after the event   back inside +/-0.8 for good: ${settle(eB, 0.8)}`)
  console.log(`  worst moisture error   ${fx(eM(pm))} points, ${(pm.t - T).toFixed(0)} s after the event   back inside +/-0.3 for good: ${settle(eM, 0.3)}`)
  const w = Math.min(700, last.t - T) / 2
  console.log(`  swing over the last ${w.toFixed(0)} s: weight ${range('True_BasisWeight', last.t - w, last.t).toFixed(2)} g/m2, moisture ${range('True_Moisture', last.t - w, last.t).toFixed(2)} points`)
  console.log(`  off-spec paper         ${last.OffSpecTonnes.toFixed(2)} t of ${last.TonnesMade.toFixed(2)} t`)
}

async function main() {
  const name = process.argv[2], l = L[name]
  if (!l) {
    console.log('node tools/lesson.js <lesson> [--speed 10] [--csv file] [--noise %] [--set Tag=value,...]\n')
    for (const [k, v] of Object.entries(L)) console.log(`  ${k.padEnd(12)} ${v.title}`)
    process.exit(name ? 1 : 0)
  }
  const extra = {}
  for (const kv of (arg('set', '') || '').split(',').filter(Boolean)) {
    const [k, v] = kv.split('=')
    if (!(k in DEFAULTS)) throw new Error(`${k} is not a setpoint (cuttle/tags/machine.yaml lists them)`)
    extra[k] = v === 'true' ? true : v === 'false' ? false : Number(v)
  }
  const set = { ...DEFAULTS, ...l.set, NoiseSP: Number(arg('noise', l.noise ?? 100)), SimSpeedSP: SPEED, ...extra }
  try { await read() } catch { throw new Error(`no controller at ${URL_}: start it with  cuttle run cuttle`) }
  for (const [k, v] of Object.entries(set)) await write(k, v)
  await send('buttons.LINEUP')
  await sleep(2200)
  let s = await read()
  if (s.SeqStep !== 3) throw new Error(`the machine did not reach the line-up (sequence step ${s.SeqStep}): is OIP playing, and is the trip clear?`)
  console.log(`${l.title}\n  ${l.end} s of process time at ${SPEED}x: about ${Math.ceil(l.end / SPEED)} s`)
  const events = l.at.map(([t, v]) => ({ t, v })), rows = []
  let started = Date.now()
  while (true) {
    s = await read()
    const t = s.RunSeconds
    rows.push({ t, ...s })
    while (events.length && t >= events[0].t) { const e = events.shift(); if (typeof e.v === 'string') await send(e.v); else for (const [k, v] of Object.entries(e.v)) await write(k, v) }
    if (t >= l.end) break
    if (Date.now() - started > (l.end / SPEED) * 1500 + 15000) throw new Error('the process clock is running slow: is the simulation paused?')
    await sleep(40)
  }
  report(l, rows)
  const csv = arg('csv')
  if (csv) { fs.writeFileSync(csv, ['t', ...WATCH].join(',') + '\n' + rows.map((r) => ['t', ...WATCH].map((k) => r[k]).join(',')).join('\n') + '\n'); console.log('  trend saved to ' + csv) }
}
main().catch((e) => { console.error(e.message); process.exit(1) })
