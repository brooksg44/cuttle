// Fine-paper machine: a deterministic process model with a traversing (scanning) quality gauge.
//
// The plant is the 14-state model of "Interactive Control Engineering", vol. 6, chapter 3 (the APMonitor app
// https://apmonitor.com/apps/paper-machine/). Equation numbers below are the chapter's. States:
//   xs    thick stock valve NCV-101, %            v     machine speed, m/min
//   mf    oven-dry fiber to the headbox, kg/min    xp    steam valve SCV-301, %
//   Bd    dry basis weight on the wire, g/m2       P2    main dryer group pressure, kPa gauge
//   uP    moisture ratio leaving the press         T1-3  cylinder shell temperatures, C
//   phi   threaded fraction of the web, 0..1       u1-3  moisture ratio leaving each dryer group (kg water/kg fiber)
//
// Added to the chapter so that a PLC has a machine to run: a drive, a stock pump, a steam block valve, a tail
// threader, a web that parts when any of them is lost, and a cold, stopped start.
//
// Every command reads FALSE/0 when nothing drives it, which is also what OIP does when Modbus polls stop: the
// drive coasts down, both valves close and the web parts.

// ---- constants shared with tools/build_machine_part.py (geometry) ------------------------------------------
const HEAD_SPAN = 3.0        // scanner head travel, m
const VALVE_STROKE = 0.12
const WEB_DROP = 4.0         // a parted web panel drops this far, under the floor
const WEB_PANELS = 6
const STRIPE_RUNS = [['wire', 5.6], ['press', 3.0], ['dryA', 3.3], ['dryB', 6.7], ['dryC', 3.3], ['reel', 3.2]]
const PLUME_RISE = 2.0
const SPINS = ['spWire', 'spPress', 'spDry', 'spReel', 'spPump']
// every turning roll: its joint, the section whose speed it follows, and its direction (the web snakes through the
// dryers, so upper and lower cylinders turn opposite ways)
const ROLLS = [['roWire1', 'spWire', -1], ['roWire2', 'spWire', -1], ['roPress1', 'spPress', 1], ['roPress2', 'spPress', -1],
  ['roPress3', 'spPress', 1], ['roPress4', 'spPress', -1], ['roReel', 'spReel', -1], ['roPump', 'spPump', 1]]
for (let i = 1; i <= 16; i++) ROLLS.push(['roDry' + i, 'spDry', i % 2 ? -1 : 1])

// ---- model constants (table 3.2) ----------------------------------------------------------------------------
const W = 8.0, QTH = 31896.6
const TAU_V = 3.0, TAU_MIX = 22, TAU_FORM = 6.0, TAU_DRIVE = 8.0, TAU_PRESS = 6.0
const KB = 0.05, BD0 = 75.6
const HD = 0.39671, MU = [1.0, 1.0, 0.85], UC = 0.35, TEV0 = 78.0, KH = 0.05, H0 = 140, DHEV = 2.70
const CSH = [34000, 78000, 31000], UA = [1347.10, 4032.91, 368.84], UA_AMB = 6.0, T_HOOD = 55
const LD = [28, 58, 26], R1 = 0.30, R3 = 0.63
const TAU_ST = 14, TAU_VP = 4.0, KD = 0.024752, HFG = 2135, TAU_PM = 1.5
const TAU_THREAD = 15, TAU_BREAK = 2.0
const LB = 178, LS = 32          // slice to frame, last cylinder to frame, m
const V_MIN = 20                 // the balances divide by the speed
const STEP = 0.1                 // fixed integration step, model seconds (RK4)
const HIST = 900                 // transport history, steps (90 s)
const TWO_PI = Math.PI * 2

// ---- tag params: [key, dir, stType, label]; dir 'in' = the PLC writes it, 'out' = the part writes it ----------
const TAGS = [
  ['driveCmd', 'in', 'BOOL', 'machine drive: run'],
  ['pumpCmd', 'in', 'BOOL', 'thick stock pump: run'],
  ['steamCmd', 'in', 'BOOL', 'XV-301 steam block valve: open (fails closed)'],
  ['threadCmd', 'in', 'BOOL', 'tail threader: thread the web'],
  ['breakCmd', 'in', 'BOOL', 'training: part the web'],
  ['lineUpCmd', 'in', 'BOOL', 'training: jump to the design line-up (rising edge)'],
  ['stockValve', 'in', 'INT', 'NCV-101 thick stock valve demand, % x100'],
  ['steamValve', 'in', 'INT', 'SCV-301 steam valve demand, % x100'],
  ['speedRef', 'in', 'INT', 'machine speed reference, m/min x10'],
  ['scanPeriod', 'in', 'INT', 'QT-401 scan period, s x10 (0 = 20 s)'],
  ['timeScale', 'in', 'INT', 'simulation speed, x (0 = real time)'],
  ['noisePct', 'in', 'INT', 'gauge noise, % of the part\'s repeatability settings'],
  ['dConsistency', 'in', 'INT', 'disturbance: stock consistency change, % x1000'],
  ['dDryness', 'in', 'INT', 'disturbance: press dryness change, points x100'],
  ['dHeader', 'in', 'INT', 'disturbance: steam header pressure change, kPa x10'],
  ['dHood', 'in', 'INT', 'disturbance: hood humidity change, g/kg x10'],
  ['driveRunning', 'out', 'BOOL', 'drive running'],
  ['pumpRunning', 'out', 'BOOL', 'stock pump running'],
  ['steamOpen', 'out', 'BOOL', 'XV-301 open limit'],
  ['sheetAtReel', 'out', 'BOOL', 'web detector at the dry end (TRUE = sheet)'],
  ['threaded', 'out', 'BOOL', 'web threaded full width'],
  ['scanCount', 'out', 'INT', 'QT-401 passes posted (wraps at 30000)'],
  ['bwPosted', 'out', 'INT', 'QT-401 basis weight, average of the last pass, g/m2 x100'],
  ['moistPosted', 'out', 'INT', 'QT-401 moisture, average of the last pass, % x1000'],
  ['pt301', 'out', 'INT', 'PT-301 main dryer group pressure, kPa x10'],
  ['ptHeader', 'out', 'INT', 'PT-300 mill steam header, kPa x10'],
  ['speed', 'out', 'INT', 'ST-401 machine speed, m/min x10'],
  ['stockPos', 'out', 'INT', 'ZT-101 thick stock valve position, % x100'],
  ['steamPos', 'out', 'INT', 'ZT-301 steam valve position, % x100'],
  ['threadPct', 'out', 'INT', 'threaded width, % x10'],
  ['steamFlow', 'out', 'INT', 'FT-301 steam condensed, kg/min x10'],
  ['shell1', 'out', 'INT', 'TT-311 group 1 shell, C x10'],
  ['shell2', 'out', 'INT', 'TT-312 group 2 shell, C x10'],
  ['shell3', 'out', 'INT', 'TT-313 group 3 shell, C x10'],
  ['headPos', 'out', 'INT', 'ZT-401 scanner head position, % x10'],
  ['trueBw', 'out', 'INT', 'simulation only: basis weight of the sheet at the frame now, g/m2 x100'],
  ['trueMoist', 'out', 'INT', 'simulation only: moisture of the sheet at the frame now, % x1000'],
  ['trueDry', 'out', 'INT', 'simulation only: dry weight of the sheet at the frame now, g/m2 x100'],
]

const LABELS = {
  // <labels> written by tools/build_machine_part.py
  chestLbl: "THICK STOCK CHEST",
  p101Lbl: "P-101",
  ncvLbl: "NCV-101 STOCK",
  hboxLbl: "HEADBOX",
  wireLbl: "WIRE: WATER DRAINS",
  pressLbl: "PRESS",
  grp1Lbl: "DRYER GROUP 1",
  grp2Lbl: "DRYER GROUP 2",
  grp3Lbl: "DRYER GROUP 3",
  scvLbl: "SCV-301 STEAM",
  xvLbl: "XV-301",
  qtLbl: "QT-401 SCANNING GAUGE",
  bwLbl: "BASIS WEIGHT",
  moLbl: "MOISTURE",
  sheetLbl: "SHEET",
  brkLbl: "BREAK",
  reelLbl: "REEL",
  m401Lbl: "M-401",
  // </labels>
}

const params = {
  title: { type: 'string', default: 'PM-1  BASIS WEIGHT AND MOISTURE CONTROL', label: 'Machine sign', group: 'Labels' },
  consistency: { type: 'number', default: 3.5, min: 2.5, max: 4.5, step: 0.05, label: 'Stock consistency (%)', group: 'Process',
    desc: 'Fiber in the thick stock. Nothing on the machine measures it. The PLC\'s Dist_Consistency adds to this.' },
  dryness: { type: 'number', default: 43, min: 36, max: 48, step: 0.5, label: 'Press dryness (%)', group: 'Process',
    desc: 'Solids leaving the press. A plugged felt lowers it. The PLC\'s Dist_PressDryness adds to this.' },
  header: { type: 'number', default: 550, min: 350, max: 700, step: 10, label: 'Mill steam header (kPa)', group: 'Process' },
  hood: { type: 'number', default: 140, min: 60, max: 260, step: 10, label: 'Hood humidity (g/kg)', group: 'Process' },
  retention: { type: 'number', default: 0.985, min: 0.9, max: 1, step: 0.005, label: 'Retention', group: 'Process' },
  sigmaB: { type: 'number', default: 0.25, min: 0, max: 1.5, step: 0.05, label: 'Basis weight repeatability (g/m2)', group: 'Gauge' },
  sigmaM: { type: 'number', default: 0.12, min: 0, max: 0.8, step: 0.02, label: 'Moisture repeatability (points)', group: 'Gauge' },
}
for (const [k, v] of Object.entries(LABELS)) params[k] = { type: 'string', default: v, label: v + ' label', group: 'Labels' }
for (const [k, dir, st, label] of TAGS) params[k] = { type: 'tag', dir, stType: st, default: '', label, group: 'Comms' }

// ---- joints and lamps -----------------------------------------------------------------------------------------
const JOINTS = ['head', 'ncv', 'scv', ...ROLLS.map((r) => r[0])]
for (let i = 1; i <= WEB_PANELS; i++) JOINTS.push('web' + i)
for (const [n] of STRIPE_RUNS) for (let i = 1; i <= 2; i++) JOINTS.push('st_' + n + i)
for (let i = 1; i <= 3; i++) JOINTS.push('plume' + i)
const LAMPS = ['drive', 'pump', 'steam', 'sheet', 'brk', 'posted', 'hot1', 'hot2', 'hot3', 'ncv_o', 'ncv_c', 'scv_o', 'scv_c']

// ---- helpers ----------------------------------------------------------------------------------------------------
const clamp = (x, a, b) => Math.max(a, Math.min(b, x))
const tsat = (P) => 100.75 * Math.pow((Math.max(0, P) + 101.325) / 100, 0.2549)            // (3.18)
function wrap(a) { a %= TWO_PI; if (a > Math.PI) a -= TWO_PI; if (a < -Math.PI) a += TWO_PI; return a }

let rng = 20260913
function rand() { rng = (Math.imul(rng, 1664525) + 1013904223) >>> 0; return (rng + 0.5) / 4294967296 }
function gauss() { return Math.sqrt(-2 * Math.log(rand())) * Math.cos(TWO_PI * rand()) }

// ---- the plant: state vector x = [xs, mf, Bd, v, uP, xp, P2, T1, T2, T3, u1, u2, u3, phi] -----------------------
const XS = 0, MF = 1, BD = 2, V = 3, UP = 4, XP = 5, P2 = 6, T1 = 7, U1 = 10, PHI = 13
// evaporation from each group (g/m2 s), its duty (kW), and the steam condensed (kg/min)
function drying(x, d) {
  const tev = TEV0 + KH * (d.H - H0)                                                         // (3.11)
  const e = [0, 0, 0], Q = [0, 0, 0]
  let up = x[UP], sum = 0
  for (let j = 0; j < 3; j++) {
    const ubar = 0.5 * (up + x[U1 + j])
    e[j] = HD * MU[j] * Math.max(0, x[T1 + j] - tev) * (1 - Math.exp(-ubar / UC)) * x[PHI]   // (3.9)
    Q[j] = e[j] * LD[j] * W * DHEV                                                           // (3.12)
    sum += Q[j]
    up = x[U1 + j]
  }
  return { e, Q, mst: 60 * sum / HFG }                                                       // (3.15)
}
function deriv(x, i, d) {
  const f = new Array(14)
  const v = Math.max(V_MIN, x[V]), Bd = Math.max(1, x[BD])
  const dr = drying(x, d)
  f[XS] = (i.xs - x[XS]) / TAU_V                                                             // (3.1)
  f[MF] = (i.pump * QTH * x[XS] / 100 * d.c / 100 - x[MF]) / TAU_MIX                         // (3.2)
  f[BD] = (1000 * d.R * x[MF] / (v * W) - x[BD]) / TAU_FORM                                  // (3.3)
  f[V] = (i.v - x[V]) / TAU_DRIVE                                                            // (3.4)
  const dp = clamp(d.Dp / 100 * (1 - KB * (Bd / BD0 - 1)), 0.20, 0.70)                       // (3.5)
  f[UP] = ((1 - dp) / dp - x[UP]) / TAU_PRESS                                                // (3.6)
  f[XP] = (i.xp - x[XP]) / TAU_VP                                                            // (3.16)
  f[P2] = (clamp(i.steam * d.Phdr * x[XP] / 100 - KD * dr.mst, 0, d.Phdr) - x[P2]) / TAU_ST  // (3.17)
  const Pg = [R1 * x[P2], x[P2], R3 * x[P2]]                                                 // (3.14)
  let up = x[UP]
  for (let j = 0; j < 3; j++) {
    // no steam in the cylinder: it cools through the hood loss alone
    const heat = x[P2] > 1 ? UA[j] * (tsat(Pg[j]) - x[T1 + j]) : 0
    f[T1 + j] = (heat - dr.Q[j] - UA_AMB * (x[T1 + j] - T_HOOD)) / CSH[j]                    // (3.13)
    f[U1 + j] = (up - x[U1 + j]) / (LD[j] / (v / 60)) - dr.e[j] / Bd                         // (3.10)
    up = x[U1 + j]
  }
  f[PHI] = (i.web - x[PHI]) / (i.web < x[PHI] ? TAU_BREAK : TAU_THREAD)                      // (3.19)
  return f
}
function rk4(x, h, i, d) {
  const add = (a, b, s) => a.map((q, n) => q + s * b[n])
  const k1 = deriv(x, i, d), k2 = deriv(add(x, k1, h / 2), i, d), k3 = deriv(add(x, k2, h / 2), i, d), k4 = deriv(add(x, k3, h), i, d)
  const y = x.map((q, n) => q + h / 6 * (k1[n] + 2 * k2[n] + 2 * k3[n] + k4[n]))
  y[XS] = clamp(y[XS], 0, 100); y[XP] = clamp(y[XP], 0, 100); y[MF] = Math.max(0, y[MF]); y[BD] = Math.max(1, y[BD])
  y[PHI] = clamp(y[PHI], 0, 1)
  for (let j = 0; j < 3; j++) y[U1 + j] = clamp(y[U1 + j], 0.0005, 6)
  return y
}

// ---- run state ----------------------------------------------------------------------------------------------------
let S = null
const DESIGN = { c: 3.5, Dp: 43, Phdr: 550, H: 140, R: 0.985 }
// the design line-up: 55 % stock valve, 306 kPa, 1000 m/min, settled with the group pressure held
function designState() {
  let x = [55, 614, 75.6, 1000, 1.326, 60, 306, 112.9, 138, 125.5, 1.029, 0.139, 0.058, 1]
  for (let n = 0; n < 20000; n++) {
    x[P2] = 306
    x = rk4(x, 0.1, { xs: 55, xp: x[XP], v: 1000, pump: 1, steam: 1, web: 1 }, DESIGN)
    x[XP] = (306 + KD * drying(x, DESIGN).mst) / DESIGN.Phdr * 100
  }
  x[P2] = 306
  return x
}
let design = null
function loadState(x, web) {
  S.x = x.slice()
  S.web = web
  S.pm = x[P2]
  S.hB = new Array(HIST).fill(x[BD])
  S.hU = new Array(HIST).fill(x[U1 + 2])
  S.hi = 0
  S.pass = { t: 0, on: 0, sB: 0, sM: 0 }
  S.drive = x[V] > 50; S.pump = x[MF] > 10; S.steam = x[P2] > 10
  S.acc = 0
}
const DESIGN_POST = [80, 5.5]
function init() {
  S = { t: 0, x: null, count: 0, bw: 0, mo: 0, flash: 0, dir: 1, head: 0, lastLineUp: false, frame: { B: 0, m: 0, Bd: 0 },
    spin: {}, stripes: {}, plume: [0, 0, 0], webPos: new Array(WEB_PANELS).fill(0), T: 20 }
  for (const s of SPINS) S.spin[s] = 0
  for (const [n, len] of STRIPE_RUNS) S.stripes[n] = [0, len / 2]
  loadState([0, 0, 1, 0, 1.326, 0, 0, T_HOOD, T_HOOD, T_HOOD, 1.326, 1.326, 1.326, 0], 0)
}
// a value delayed by theta model seconds, from the ring of past steps
function delayed(ring, theta) {
  const n = clamp(theta / STEP, 0, HIST - 2), k = Math.floor(n), f = n - k
  const at = (q) => ring[(S.hi - 1 - q + 2 * HIST) % HIST]
  return at(k) * (1 - f) + at(k + 1) * f
}
function plantStep(inp, d, p, noise) {
  const x = S.x
  // the web needs the drive, the stock and enough weight to hold together; the threader starts it
  const canRun = inp.drive && inp.pump && x[V] > 300 && x[BD] > 25
  if (inp.brk || !canRun) S.web = 0
  else if (inp.thread) S.web = 1
  S.x = rk4(x, STEP, { xs: inp.xs, xp: inp.xp, v: inp.drive ? inp.v : 0, pump: inp.pump ? 1 : 0, steam: inp.steam ? 1 : 0, web: S.web }, d)
  S.pm += (S.x[P2] - S.pm) * STEP / TAU_PM                       // PT-301
  S.hB[S.hi] = S.x[BD]; S.hU[S.hi] = S.x[U1 + 2]; S.hi = (S.hi + 1) % HIST
  S.t += STEP

  // the sheet at the frame, transport delays from the live speed (3.20, 3.21)
  const vs = Math.max(V_MIN, S.x[V]) / 60
  const Bd = delayed(S.hB, LB / vs), u3 = delayed(S.hU, LS / vs), on = S.x[PHI] > 0.5
  const m = u3 / (1 + u3)
  S.frame = on ? { B: Bd / (1 - m), m: 100 * m, Bd } : { B: 0, m: 0, Bd: 0 }

  // QT-401 averages one traverse, posts it, and holds it until the next (3.22)
  const q = S.pass
  q.t += STEP
  if (on) { q.on += STEP; q.sB += S.frame.B * STEP; q.sM += S.frame.m * STEP }
  if (q.t >= S.T - 1e-6) {
    if (q.on >= S.T / 2) {                                       // less than half a pass of sheet posts nothing
      S.bw = q.sB / q.on + noise * p.sigmaB * gauss()
      S.mo = Math.max(0, q.sM / q.on + noise * p.sigmaM * gauss())
      S.count = (S.count + 1) % 30000
      S.flash = 0.4
    }
    S.pass = { t: 0, on: 0, sB: 0, sM: 0 }
    S.dir = -S.dir
  }
}

definePart({
  joints: JOINTS,
  lamps: LAMPS,
  params,
  step(ctx) {
    const p = ctx.params, dt = ctx.dt
    if (S === null) init()
    const cmd = (k) => (p[k] ? !!ctx.readTag(p[k]) : false)
    const num = (k, scale) => { const v = p[k] ? Number(ctx.readNumber(p[k])) : 0; return Number.isFinite(v) ? v * scale : 0 }

    const lineUp = cmd('lineUpCmd')
    if (lineUp && !S.lastLineUp) {
      if (!design) design = designState()
      loadState(design, 1)
      S.bw = DESIGN_POST[0]; S.mo = DESIGN_POST[1]; S.count = (S.count + 1) % 30000   // the gauge has been reading this sheet
      rng = 20260913                                             // the same noise every time, so a lesson repeats
    }
    S.lastLineUp = lineUp

    const scale = clamp(Math.round(num('timeScale', 1)) || 1, 1, 20)
    S.T = clamp(num('scanPeriod', 0.1) || 20, 4, 40)
    const d = { c: clamp(p.consistency + num('dConsistency', 0.001), 1, 6), Dp: clamp(p.dryness + num('dDryness', 0.01), 25, 60),
      Phdr: clamp(p.header + num('dHeader', 0.1), 0, 900), H: clamp(p.hood + num('dHood', 0.1), 40, 300), R: p.retention }
    const inp = { drive: cmd('driveCmd'), pump: cmd('pumpCmd'), steam: cmd('steamCmd'), thread: cmd('threadCmd'), brk: cmd('breakCmd'),
      xs: clamp(num('stockValve', 0.01), 0, 100), xp: clamp(num('steamValve', 0.01), 0, 100), v: clamp(num('speedRef', 0.1), 0, 1400) }
    const noise = clamp(num('noisePct', 0.01), 0, 5)
    S.acc += dt * scale
    while (S.acc >= STEP) { S.acc -= STEP; plantStep(inp, d, p, noise) }
    const x = S.x, dr = drying(x, d)

    // ---- signals to the PLC ----
    const B = (k, v) => { if (p[k]) ctx.writeTag(p[k], !!v) }
    const N = (k, v) => { if (p[k]) ctx.writeNumber(p[k], clamp(Math.round(v), -32768, 32767)) }
    const driving = x[V] > 50 && inp.drive
    B('driveRunning', driving); B('pumpRunning', inp.pump); B('steamOpen', inp.steam)
    B('sheetAtReel', x[PHI] > 0.5); B('threaded', x[PHI] >= 0.95)
    N('scanCount', S.count); N('bwPosted', S.bw * 100); N('moistPosted', S.mo * 1000)
    N('pt301', S.pm * 10); N('ptHeader', d.Phdr * 10); N('speed', x[V] * 10)
    N('stockPos', x[XS] * 100); N('steamPos', x[XP] * 100); N('threadPct', x[PHI] * 1000); N('steamFlow', dr.mst * 10)
    N('shell1', x[T1] * 10); N('shell2', x[T1 + 1] * 10); N('shell3', x[T1 + 2] * 10)
    N('trueBw', S.frame.B * 100); N('trueMoist', S.frame.m * 1000); N('trueDry', S.frame.Bd * 100)

    // ---- the 3D scene ----
    const J = ctx.joints, L = ctx.lamps
    const onSheet = x[PHI] > 0.5
    const frac = clamp(S.pass.t / S.T, 0, 1)
    const want = onSheet ? (S.dir > 0 ? frac : 1 - frac) : 0      // off the sheet the head parks at the front
    S.head = ctx.approach(S.head, want, dt * Math.max(1, 2 * scale / S.T))
    J.head = HEAD_SPAN * S.head
    N('headPos', S.head * 1000)
    J.ncv = VALVE_STROKE * x[XS] / 100
    J.scv = VALVE_STROKE * x[XP] / 100
    const spd = x[V] / 1000                                      // 1 at the design speed
    const turn = { spWire: 5, spPress: 6, spDry: 4, spReel: 3 }
    for (const k in turn) S.spin[k] = wrap(S.spin[k] + turn[k] * spd * dt)
    S.spin.spPump = wrap(S.spin.spPump + (inp.pump ? 10 : 0) * dt)
    for (const [j, k, sign] of ROLLS) J[j] = sign * S.spin[k]
    // the web comes up panel by panel as it threads, and drops through the floor when it parts
    for (let i = 0; i < WEB_PANELS; i++) {
      const up = i < 2 ? (x[BD] > 5 && inp.pump) : x[PHI] > 0.15 * (i - 1)
      S.webPos[i] = ctx.approach(S.webPos[i], up ? 1 : 0, dt / (up ? 0.8 : 0.4))
      J['web' + (i + 1)] = -WEB_DROP * (1 - S.webPos[i])
    }
    // the stripes ride on the panels, so they come and go with them
    for (const [n, len] of STRIPE_RUNS) {
      const a = S.stripes[n]
      for (let i = 0; i < 2; i++) { a[i] = (a[i] + 2.0 * spd * dt) % len; J['st_' + n + (i + 1)] = a[i] }
    }
    const steaming = dr.mst > 50
    for (let i = 0; i < 3; i++) {
      let h = S.plume[i]
      if (steaming) { if (h === 0) h = PLUME_RISE * (i + 0.01) / 3; h += 0.7 * dt; if (h >= PLUME_RISE) h -= PLUME_RISE }
      else if (h > 0) { h += 0.7 * dt; if (h >= PLUME_RISE) h = 0 }
      S.plume[i] = h; J['plume' + (i + 1)] = h
    }
    S.flash = Math.max(0, S.flash - dt)
    L.drive = driving; L.pump = inp.pump; L.steam = inp.steam; L.sheet = onSheet; L.brk = driving && !onSheet; L.posted = S.flash > 0
    L.ncv_o = x[XS] > 1; L.ncv_c = !L.ncv_o; L.scv_o = x[XP] > 1; L.scv_c = !L.scv_o
    for (let j = 0; j < 3; j++) L['hot' + (j + 1)] = x[T1 + j] > 100

    // ---- readouts, published every tick (a textFrom label that is not refreshed is not kept) ----
    const f = (v, n) => v.toFixed(n)
    const show = {
      gBw: S.count ? 'GAUGE  ' + f(S.bw, 1) + ' g/m2' : 'GAUGE  ----',
      gMo: S.count ? 'GAUGE  ' + f(S.mo, 2) + ' %' : 'GAUGE  ----',
      tBw: onSheet ? 'SHEET  ' + f(S.frame.B, 1) + ' g/m2' : 'SHEET  NO WEB',
      tMo: onSheet ? 'SHEET  ' + f(S.frame.m, 2) + ' %' : 'SHEET  NO WEB',
      ncv: f(x[XS], 1) + ' %', scv: f(x[XP], 1) + ' %',
      spdTxt: f(x[V], 0) + ' m/min',
      p1Txt: f(R1 * x[P2], 0) + ' kPa  ' + f(x[T1], 0) + ' C', p2Txt: f(x[P2], 0) + ' kPa  ' + f(x[T1 + 1], 0) + ' C',
      p3Txt: f(R3 * x[P2], 0) + ' kPa  ' + f(x[T1 + 2], 0) + ' C',
      drPress: f(100 / (1 + x[UP]), 1) + ' % DRY', drG1: f(100 / (1 + x[U1]), 1) + ' % DRY', drG2: f(100 / (1 + x[U1 + 1]), 1) + ' % DRY',
      drG3: f(100 / (1 + x[U1 + 2]), 1) + ' % DRY',
      hdrTxt: 'HEADER ' + f(d.Phdr, 0) + ' kPa', simTxt: 'SIM x' + scale + '   SCAN ' + f(S.T, 0) + ' s',
    }
    for (const k in show) ctx.display(k, show[k])
    ctx.report('stock valve / fiber', f(x[XS], 1) + ' % / ' + f(x[MF], 0) + ' kg/min')
    ctx.report('steam valve / group 2', f(x[XP], 1) + ' % / ' + f(x[P2], 0) + ' kPa')
    ctx.report('sheet now', f(S.frame.B, 2) + ' g/m2, ' + f(S.frame.m, 2) + ' %')
    ctx.report('gauge posted', f(S.bw, 2) + ' g/m2, ' + f(S.mo, 2) + ' % (pass ' + S.count + ')')
    ctx.report('speed', f(x[V], 0) + ' m/min')
    ctx.report('model time', f(S.t, 0) + ' s')
  },
})
