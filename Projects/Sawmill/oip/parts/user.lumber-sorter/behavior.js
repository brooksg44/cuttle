// Lumber Sorter - the PLC-Lab "Sawmill Lumber Sorter" scene (source/Sawmill.plclabV4) as one deterministic machine.
// Boards lie across the line (length along Z) and move along +X:
//   saw house   while M0 runs, a new board leaves the saw every `pitch` metres of chain travel, its length picked
//               at random from the lengths switched on under Production (PLC-Lab's "production defaults").
//   M0          cross transport (lug chains). A board on it moves only while M0 runs, and stops behind the board
//               ahead (the chain slips under it).
//   B0..B3      length scanner, one-hot by length (B0 8 ft .. B3 16 ft), TRUE while a board is under the arch.
//               Normal mode: at the end of the cross transport, five boards before the entry, so the PLC has to
//               remember lengths (a shift register). Easy mode: on the entry rail, so the board measured is the
//               next one at the entry. Change the mode only right after Control ON, as PLC-Lab asks.
//   pre-storage live rolls, always running (PLC-Lab's helper conveyors): boards close up behind the gate.
//   entry rail  feeds the head board from the gate into the entry station while the station is empty and neither
//               M1 nor M2 runs (PLC-Lab's IM_RailInFrontOfB4), so the next board arrives once the last is sorted.
//   B4          a board stands at the entry station.
//   M2          the 8 ft lane, at the entry station: takes the station board lengthwise out to its rack.
//   M1          main transport (lug chains): takes the station board on along +X.
//   B5..B7      a board on the main transport at the 10 / 12 / 16 ft lane entry.
//   M3..M5      10 / 12 / 16 ft lanes: a lane that runs while a board passes its entry lifts it off the chains
//               (pop-up rolls) and carries it lengthwise out to its rack.
//   B8..B11     a board arrived at the lane end: TRUE from just before the end until the kicker has pushed it
//               onto the rack (`dwell` s at the end).
// A board that rides off the end of the main transport is scrapped (overruns), and one that reaches the wrong rack
// is counted (missorted); both show in the Inspector. When the E-stop lamp (P2) lights, every board on the line is
// scrapped, as the PLC forgets its queue. Use the sorter (C) to clear the line and the racks.
// A rack holds five boards; the sixth goes back into the pool, and so does the oldest stored board of a length
// when the saw needs one and none is free.

const LEN = [2.438, 3.048, 3.658, 4.877] // tools/build_sorter_part.py: LENGTHS_M
const POOL = 12, PARK_X = -1.2, X0 = 0.6, XC = 5.8, XS = 8.6, XB4 = 9.4, XEND = 16.4, ZR = -5.6 // build_sorter_part.py
const XL = [9.4, 11.4, 13.4, 15.4] // build_sorter_part.py: XL
const RACK_X0 = 0.42, RACK_PITCH = 0.17, RACK_SLOTS = 5 // build_sorter_part.py
const SCAN_NORMAL = 5.65, SCAN_EASY = 9.0, LUG_PITCH = 1.0, SLAT_PITCH = 0.5 // build_sorter_part.py
const BW = 0.15 // board width (x)
const ACC = 0.5 // closest spacing of two boards on the line
const ENTRY_WIN = [-0.1, 0.3] // a board on the main transport reads at a lane entry (and is taken) in this window
const END_SENSE = 0.4 // a lane-end eye sees a board this far before the end
const KICK_SPEED = 0.6 // m/s onto the rack
const FT = [8, 10, 12, 16]
const PLATES = {
  title: 'SAWMILL LUMBER SORTER', scanLabel: 'B0-B3 LENGTH', m0Label: 'M0 CROSS', m1Label: 'M1 MAIN',
  b0Label: 'B0 8', b1Label: 'B1 10', b2Label: 'B2 12', b3Label: 'B3 16',
  b4Label: 'B4', b5Label: 'B5', b6Label: 'B6', b7Label: 'B7', b8Label: 'B8', b9Label: 'B9', b10Label: 'B10', b11Label: 'B11',
  m2Label: 'M2', m3Label: 'M3', m4Label: 'M4', m5Label: 'M5',
  lane0Label: '8 FT', lane1Label: '10 FT', lane2Label: '12 FT', lane3Label: '16 FT',
}
const TAGS = [
  ['m0Tag', 'in', 'M0 cross transport'], ['m1Tag', 'in', 'M1 main transport'], ['m2Tag', 'in', 'M2 8 ft lane'],
  ['m3Tag', 'in', 'M3 10 ft lane'], ['m4Tag', 'in', 'M4 12 ft lane'], ['m5Tag', 'in', 'M5 16 ft lane'],
  ['eStopTag', 'in', 'E-stop lamp P2 (scraps the boards on the line)'],
  ['b0Tag', 'out', 'B0 new 8 ft'], ['b1Tag', 'out', 'B1 new 10 ft'], ['b2Tag', 'out', 'B2 new 12 ft'], ['b3Tag', 'out', 'B3 new 16 ft'],
  ['b4Tag', 'out', 'B4 board at the entry (8 ft lane)'], ['b5Tag', 'out', 'B5 board at the 10 ft lane'],
  ['b6Tag', 'out', 'B6 board at the 12 ft lane'], ['b7Tag', 'out', 'B7 board at the 16 ft lane'],
  ['b8Tag', 'out', 'B8 board in 8 ft storage'], ['b9Tag', 'out', 'B9 board in 10 ft storage'],
  ['b10Tag', 'out', 'B10 board in 12 ft storage'], ['b11Tag', 'out', 'B11 board in 16 ft storage'],
]

const params = {
  mode: { type: 'enum', default: 'normal', label: 'Length scanner', options: [
    { value: 'normal', label: 'Normal: end of the cross transport (queue of 5)' },
    { value: 'easy', label: 'Easy: on the entry rail (no queue)' }],
    desc: 'PLC-Lab IM_EasyMode. Change it only right after Control ON.' },
  make8: { type: 'boolean', default: true, label: 'Produce 8 ft', group: 'Production' },
  make10: { type: 'boolean', default: true, label: 'Produce 10 ft', group: 'Production' },
  make12: { type: 'boolean', default: true, label: 'Produce 12 ft', group: 'Production' },
  make16: { type: 'boolean', default: true, label: 'Produce 16 ft', group: 'Production' },
  seed: { type: 'number', default: 1, min: 1, max: 9999, step: 1, label: 'Random seed', group: 'Production', desc: 'The same seed gives the same sequence of lengths.' },
  pitch: { type: 'number', default: 1.2, min: 0.6, max: 4, step: 0.1, label: 'Board spacing on the cross transport (m)', group: 'Production' },
  crossSpeed: { type: 'number', default: 0.6, min: 0.1, max: 2, step: 0.05, label: 'M0 cross transport (m/s)', group: 'Speeds' },
  preSpeed: { type: 'number', default: 0.8, min: 0.1, max: 2, step: 0.05, label: 'Pre-storage rolls (m/s)', group: 'Speeds' },
  railSpeed: { type: 'number', default: 0.6, min: 0.1, max: 2, step: 0.05, label: 'Entry rail (m/s)', group: 'Speeds' },
  mainSpeed: { type: 'number', default: 0.6, min: 0.1, max: 2, step: 0.05, label: 'M1 main transport (m/s)', group: 'Speeds' },
  laneSpeed: { type: 'number', default: 1.0, min: 0.1, max: 3, step: 0.05, label: 'M2..M5 lanes (m/s)', group: 'Speeds' },
  dwell: { type: 'number', default: 0.6, min: 0.1, max: 5, step: 0.1, label: 'Lane end dwell before the kicker (s)', group: 'Speeds' },
}
for (const [k, v] of Object.entries(PLATES)) params[k] = { type: 'string', default: v, label: k, group: 'Plates' }
for (const [k, dir, label] of TAGS) params[k] = { type: 'tag', dir, stType: 'BOOL', default: '', label, group: 'Comms' }

// ---- state (module level: persists for the run) ----
const boards = [] // { li, st: park|line|station|main|lane|end|kick|rack, x, z, lane, t, slot, seq }
for (let li = 0; li < 4; li++) for (let i = 0; i < POOL; i++) boards.push({ li, st: 'park', x: PARK_X, z: 0, lane: -1, t: 0, slot: -1, seq: 0 })
const rackCount = [0, 0, 0, 0]
let crossLug = 0, mainLug = 0, laneSlat = [0, 0, 0, 0], scanPos = SCAN_NORMAL
let makeAcc = 1e9 // start: the first board leaves the saw as soon as M0 runs
let rng = 0, rngSeed = -1, seq = 0
let lastEStop = false
let created = 0, overruns = 0, missorted = 0, scrapped = 0
const stored = [0, 0, 0, 0]

function rand(seed) {
  if (seed !== rngSeed) { rngSeed = seed; rng = (seed * 2654435761) >>> 0 }
  rng = (rng * 1664525 + 1013904223) >>> 0
  return rng / 4294967296
}
function cmd(ctx, tag) { return tag ? !!ctx.readTag(tag) : false }
function park(b) { b.st = 'park'; b.x = PARK_X; b.z = 0; b.lane = -1; b.slot = -1 }
function rackX(lane, slot) { return XL[lane] + RACK_X0 + slot * RACK_PITCH }
function takeBoard(li) {
  let b = boards.find((q) => q.li === li && q.st === 'park')
  if (!b) { // recycle the oldest stored board of this length
    let old = null
    for (const q of boards) if (q.li === li && q.st === 'rack' && (!old || q.seq < old.seq)) old = q
    if (old) { park(old); b = old }
  }
  return b || null
}

definePart({
  interactive: true,
  joints: ['crossLugs', 'mainLugs', 'scanX', 'lane0', 'lane1', 'lane2', 'lane3', ...boards.flatMap((_, n) => ['bx' + n, 'bz' + n])],
  lamps: ['m0', 'm1', 'm2', 'm3', 'm4', 'm5', 'b0', 'b1', 'b2', 'b3', 'b4', 'b5', 'b6', 'b7', 'b8', 'b9', 'b10', 'b11'],
  params,
  step(ctx) {
    const p = ctx.params
    const dt = ctx.dt
    const m = [0, 1, 2, 3, 4, 5].map((i) => cmd(ctx, p['m' + i + 'Tag']))
    const laneOn = [m[2], m[3], m[4], m[5]]

    // clear: the operator (Use), or an E-stop (the PLC forgets its queue, so the line is scrapped too)
    const eStop = cmd(ctx, p.eStopTag)
    const clearAll = !!(ctx.used && ctx.used())
    if (clearAll || (eStop && !lastEStop)) {
      for (const b of boards) if (clearAll || b.st !== 'rack') { if (b.st !== 'park' && b.st !== 'rack') scrapped++; park(b) }
      if (clearAll) for (let k = 0; k < 4; k++) rackCount[k] = 0
    }
    lastEStop = eStop

    // the scanner arch slides to its mode's position
    const scanTarget = p.mode === 'easy' ? SCAN_EASY : SCAN_NORMAL
    scanPos = ctx.approach(scanPos, scanTarget, 1.5 * dt)

    // chains
    if (m[0]) crossLug = (crossLug + p.crossSpeed * dt) % LUG_PITCH
    if (m[1]) mainLug = (mainLug + p.mainSpeed * dt) % LUG_PITCH
    for (let k = 0; k < 4; k++) if (laneOn[k]) laneSlat[k] = (laneSlat[k] + p.laneSpeed * dt) % SLAT_PITCH

    // the entry station, and the line behind it (head first)
    let station = boards.find((b) => b.st === 'station') || null
    if (station && m[2]) { station.st = 'lane'; station.lane = 0; station = null }
    else if (station && m[1]) { station.st = 'main'; station = null }
    const railOpen = !m[1] && !m[2] && !station
    const line = boards.filter((b) => b.st === 'line').sort((a, b) => b.x - a.x)
    let ahead = null
    for (const b of line) {
      let v
      if (b.x < XC - 1e-6) v = m[0] ? p.crossSpeed : 0
      else if (b.x < XS - 1e-6) v = p.preSpeed
      else v = railOpen ? p.railSpeed : 0
      // only the head board goes onto the entry rail; the rest close up behind the gate
      const limit = ahead ? Math.min(ahead.x - ACC, XS) : (railOpen ? XB4 : XS)
      const nx = Math.min(b.x + v * dt, Math.max(limit, b.x))
      b.x = nx
      if (!ahead && railOpen && b.x >= XB4 - 1e-6) { b.x = XB4; b.st = 'station'; station = b }
      ahead = b
    }

    // the saw: a new board every `pitch` metres of chain travel, if its place is clear
    if (m[0]) {
      makeAcc += p.crossSpeed * dt
      const last = line.length ? line[line.length - 1] : null
      const clear = !last || last.x >= X0 + ACC
      const on = [p.make8, p.make10, p.make12, p.make16].map((x, i) => (x ? i : -1)).filter((i) => i >= 0)
      if (makeAcc >= p.pitch && clear && on.length) {
        const li = on[Math.min(on.length - 1, Math.floor(rand(Math.round(p.seed)) * on.length))]
        const b = takeBoard(li)
        if (b) { b.st = 'line'; b.x = X0; b.z = 0; b.seq = ++seq; created++; makeAcc = 0 }
      }
    }

    // main transport: carries boards along +X; a running lane takes a board at its entry
    for (const b of boards) {
      if (b.st !== 'main') continue
      if (m[1]) b.x += p.mainSpeed * dt
      for (let k = 1; k < 4; k++) {
        if (laneOn[k] && b.x >= XL[k] + ENTRY_WIN[0] && b.x <= XL[k] + ENTRY_WIN[1]) { b.st = 'lane'; b.lane = k; b.x = XL[k]; break }
      }
      if (b.st === 'main' && b.x > XEND) { overruns++; scrapped++; park(b) }
    }

    // lanes: lengthwise to the end, a dwell, then the kicker pushes the board onto the rack
    for (const b of boards) {
      if (b.st === 'lane') {
        if (laneOn[b.lane]) b.z -= p.laneSpeed * dt
        if (b.z <= ZR) { b.z = ZR; b.st = 'end'; b.t = 0 }
      } else if (b.st === 'end') {
        b.t += dt
        if (b.t >= p.dwell) {
          const k = b.lane, slot = rackCount[k] % RACK_SLOTS
          for (const q of boards) if (q.st === 'rack' && q.lane === k && q.slot === slot) park(q)
          rackCount[k]++
          b.st = 'kick'; b.slot = slot
          if (FT[b.li] !== FT[k]) missorted++
          stored[k]++
        }
      } else if (b.st === 'kick') {
        b.x = Math.min(rackX(b.lane, b.slot), b.x + KICK_SPEED * dt)
        if (b.x >= rackX(b.lane, b.slot) - 1e-6) b.st = 'rack'
      }
    }

    // sensors
    const scan = [false, false, false, false]
    for (const b of boards) if (b.st === 'line' && Math.abs(b.x - scanPos) <= BW / 2 + 0.02) scan[b.li] = true
    const entry = [false, false, false, false]
    const atEnd = [false, false, false, false]
    for (const b of boards) {
      if (b.st === 'station') entry[0] = true
      if (b.st === 'main') {
        if (b.x < XB4 + BW) entry[0] = true
        for (let k = 1; k < 4; k++) if (b.x >= XL[k] + ENTRY_WIN[0] && b.x <= XL[k] + ENTRY_WIN[1]) entry[k] = true
      }
      if (b.st === 'lane') {
        if (b.z > -0.4) entry[b.lane] = true
        if (b.z <= ZR + END_SENSE) atEnd[b.lane] = true
      }
      if (b.st === 'end' || (b.st === 'kick' && b.x < XL[b.lane] + 0.2)) atEnd[b.lane] = true
    }
    const sense = [...scan, ...entry, ...atEnd]
    for (let i = 0; i < 12; i++) {
      const t = p['b' + i + 'Tag']
      if (t) ctx.writeTag(t, sense[i])
      ctx.lamps['b' + i] = sense[i]
    }
    for (let i = 0; i < 6; i++) ctx.lamps['m' + i] = m[i]

    // joints
    ctx.joints.crossLugs = crossLug
    ctx.joints.mainLugs = mainLug
    ctx.joints.scanX = scanPos - SCAN_NORMAL
    for (let k = 0; k < 4; k++) ctx.joints['lane' + k] = laneSlat[k]
    boards.forEach((b, n) => { ctx.joints['bx' + n] = b.x; ctx.joints['bz' + n] = b.z })

    ctx.report('boards made', created)
    ctx.report('stored 8/10/12/16', stored.join(' / '))
    ctx.report('missorted', missorted)
    ctx.report('overruns', overruns)
    ctx.report('scrapped', scrapped)
    ctx.report('on line', boards.filter((b) => b.st === 'line').length)
  },
})
