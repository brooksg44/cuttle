// The machine and the control law together, in one process, with a chosen communication lag. It answers in
// a second what tools/lesson.js takes minutes to run, and shows what the network and the simulation speed add.
//   node tools/closed_loop.js            the ringing table: scan period against swing, for three lags
// The control law is copied from cuttle/quality.fb by hand; the function blocks are the real thing.
'use strict'
const path = require('path'), M = require('./oip_mock')
const clip = (x, a, b) => Math.max(a, Math.min(b, x))
function PI(kc, ti, lo, hi, direct, bias) {
  let S = 0, last = null, I = 0
  return { cv: bias, run(sp, pv, dt) {
    const p = kc * (direct ? pv - sp : sp - pv)
    if (last === null) last = p
    S += p - last; last = p
    const raw = bias + S + I
    this.cv = clip(raw, lo, hi)
    I += (p + this.cv - raw) / ti * dt
    return this.cv
  } }
}
// o: { T, wic:[kc,ti], mic:[kc,ti], end, lag (process s each way), at:[[t,{bw,mo,prod}]], decouple }
// and for tools/explain.js:
//   at:[[t,{tags:{...}}]]   write the machine's own tags: disturbances, noise, break, thread
//   swap     weight on the steam and moisture on the stock (lesson 6)      prod: false   machine speed held
//   manual   no loops: at:[[t,{stock,valve}]] sets the two valves, %       cap           longest integral step, passes (2)
//   readings an array that receives { t, bw, mo } for each pass as the controller sees it
function run(o) {
  const spec = M.load(path.join(__dirname, '..', 'oip/parts/user.paper-machine/behavior.js'))
  const P = M.defaults(spec); for (const k in P) if (spec.params[k].type === 'tag') P[k] = k
  const ctx = M.makeCtx(spec, P, 0.1), t = ctx.tags, rows = []
  const wic = PI(...(o.wic || [0.32, 70]), 15, 95, false, 55), mic = PI(...(o.mic || [18, 90]), 60, 480, true, 306)
  const pic = PI(0.45, 20, 0, 100, false, 60), ws = PI(6, 200, 60, 480, true, 306), ms = PI(0.35, 200, 15, 95, false, 55)
  let sic = PI(16, 240, 400, 1250, false, 1000), webOff = false
  const sp = { bw: 80, mo: 5.5, prod: 38.4, stock: 55, valve: 60 }, d12 = o.decouple ? 0.023 : 0, d21 = o.decouple ? 14.5 : 0
  Object.assign(t, { driveCmd: true, pumpCmd: true, steamCmd: true, stockValve: 5500, steamValve: 6000, speedRef: 10000, scanPeriod: (o.T || 20) * 10, timeScale: 1, lineUpCmd: true })
  const n = Math.round((o.lag || 0) / 0.1), inq = [], outq = []
  let count = null, since = 0, psp = 306, stock = 55, valve = 60, speed = 1000
  for (let k = 0; k < o.end * 10; k++) {
    M.step(spec, ctx); if (k === 5) t.lineUpCmd = false
    const now = k / 10
    for (const [at, v] of o.at || []) if (Math.abs(now - at) < 0.01) { const { tags, ...rest } = v; Object.assign(sp, rest); Object.assign(t, tags) }
    inq.push({ c: t.scanCount, bw: t.bwPosted / 100, mo: t.moistPosted / 1000, p: t.pt301 / 10, v: t.speed / 10 })
    const y = inq.length > n ? inq.splice(0, inq.length - n)[0] : inq[0]
    since += 0.1
    if (count === null) count = y.c
    if (y.c !== count) {
      count = y.c; const dt = Math.min(since, (o.cap || 2) * (o.T || 20)); since = 0
      if (o.readings) o.readings.push({ t: now, bw: y.bw, mo: y.mo })
      wic.run(sp.bw, y.bw, dt); mic.run(sp.mo, y.mo, dt)
      stock = clip(wic.cv + d12 * (mic.cv - 306), 15, 95); psp = clip(mic.cv + d21 * (wic.cv - 55), 60, 480)
      if (o.swap) { psp = ws.run(sp.bw, y.bw, dt); stock = ms.run(sp.mo, y.mo, dt) }
    }
    if (k % 5 === 0) {
      valve = pic.run(psp, y.p, 0.5)
      // without a full web SIC-401 holds the speed, and starts from there when the web is back
      if (k > 5 && t.threadPct < 950) webOff = true
      else if (o.prod !== false) {
        if (webOff) { sic = PI(16, 240, 400, 1250, false, speed); webOff = false }
        speed = sic.run(sp.prod, y.bw * y.v * 8 * 60 / 1e6, 0.5)
      }
    }
    if (o.manual) { stock = sp.stock; valve = sp.valve; speed = 1000 }
    outq.push([stock, valve, speed])
    const u = outq.length > n ? outq.splice(0, outq.length - n)[0] : outq[0]
    t.stockValve = Math.round(u[0] * 100); t.steamValve = Math.round(u[1] * 100); t.speedRef = Math.round(u[2] * 10)
    rows.push({ t: now, bw: t.trueBw / 100, mo: t.trueMoist / 1000, p: y.p, psp, stock, valve, speed, sheet: t.sheetAtReel, shell2: t.shell2 / 10, steam: t.steamFlow / 10 })
  }
  return rows
}
const swing = (rows, a, b, k = 'mo') => { const v = rows.filter((r) => r.t >= a && r.t <= b).map((r) => r[k]); return Math.max(...v) - Math.min(...v) }
module.exports = { run, swing }
if (require.main === module) {
  console.log('moisture swing, points, 700 to 1400 s after a 0.5 point setpoint step, with the lesson 3 tuning\n scan     no lag   0.5 s each way   1 s each way    (book: 30 s 12.6, 20 s 8.72, 10 s 0.33, 8 s 0.12)')
  for (const T of [30, 20, 10, 8]) console.log(` ${String(T).padStart(2)} s  ` + [0, 0.5, 1].map((lag) => swing(run({ T, lag, end: 1400, wic: [0.5, 60], mic: [44, 60], at: [[120, { mo: 5 }]] }), 700, 1400).toFixed(2).padStart(9)).join('     '))
}
