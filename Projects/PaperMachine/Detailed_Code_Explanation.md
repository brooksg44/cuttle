# Paper Machine PM-1: Detailed Code Explanation

This document walks through the code of the project, file by file: what it does, and why it is written that way. Read
[README.md](README.md) first for the overview and how to run it. To learn the *control problem* by experiment, use
[docs/LEARN.md](docs/LEARN.md); this document is about the *program*.

Listings are taken from the source, sometimes shortened with `...`. Numbers in brackets such as (3.26) are equations in
*Interactive Control Engineering*, volume 6, chapter 3. To see any block as a diagram, open its file in VS Code with
*cuttle: Open Visual Editor*, or run `cuttle graph -type MachineSequence cuttle`.

**Contents**

1. [The big picture](#1-the-big-picture)
2. [Following one scanner pass end to end](#2-following-one-scanner-pass-end-to-end)
3. [The process model: `behavior.js`](#3-the-process-model)
4. [The generators](#4-the-generators)
5. [Configuration: `cuttle.yaml`, the tags, `types.st`](#5-configuration-and-data)
6. [The wiring: `app.fb`](#6-the-wiring-appfb)
7. [Sequence, protection and alarms: `machine.fb`](#7-sequence-protection-and-alarms-machinefb)
8. [The quality loops: `quality.fb`](#8-the-quality-loops-qualityfb)
9. [The operator's side: `operator.fb`](#9-the-operators-side-operatorfb)
10. [The operator screen: `hmi/index.html`](#10-the-operator-screen)
11. [The acceptance tests](#11-the-acceptance-tests)
12. [Bench and lesson tools](#12-bench-and-lesson-tools)
13. [Design rules and the problems they prevent](#13-design-rules-and-the-problems-they-prevent)
14. [How to extend it](#14-how-to-extend-it)

---

## 1. The big picture

```
 +------------- Open Industry Project (OIP) -------------+          +------------------ cuttle run ------------------+
 |                                                       |          |                                                |
 |  user.paper-machine part (behavior.js, 60 Hz)         |          |  READ_ blocks --events--> function blocks      |
 |    stock, wire, press, dryers, web, scanning gauge    |  Modbus  |    settle  seq  prot  qcs                      |
 |    writes sensors ----------> %IX / %IW --------------+--- TCP --+->  stations  alarms  totals  display           |
 |    reads commands <---------- %QX / %QW <-------------+-- :5020 -+--  WRITE_ blocks <--events--                   |
 |                                                       |          |                                                |
 |  panel: buttons, lamps, displays                      |          |  http://127.0.0.1:8082       the blocks, live  |
 |    (also bound to %I / %Q)                            |          |  http://127.0.0.1:8082/hmi/  operator screen   |
 +-------------------------------------------------------+          +------------------------------------------------+
```

- **OIP is the Modbus TCP server and cuttle is the client**, polling every 20 ms.
- **OIP knows nothing about control**, and the controller knows nothing about physics. They share only the I/O points.

### The control problem in four lines

- Two qualities, **basis weight** and **moisture**, are controlled with two handles, the **stock valve** and the **dryer
  pressure**.
- Both are seen only by a **scanning gauge** that reports once per pass across the sheet, 20 s by default.
- **Each handle moves both qualities**, because the gauge weighs the water with the fiber.
- So the interesting code is about *when* a loop may act, and what each loop tells the other.

### Three ideas from IEC 61499

If you know IEC 61131-3, these are what is different here.

1. **A block runs when an event reaches it**, not on every scan.
2. **Data travels on wires, with events.** There are no global variables. `REQ WITH Machine, Trip` means those inputs
   are sampled when `REQ` arrives, and at no other time. An output reaches its wires only when an event that lists it is
   emitted.
3. **A block's behavior is an execution control chart (ECC).** Each state runs algorithms, then emits events:

```st
MIX : Mix, Back;
RESTRUCTURED : -> REBASE;
DONE : -> CNF;
```

| Transition | Taken |
|---|---|
| `:= START` | when `START` arrives |
| `:= REQ [Settled]` | when `REQ` arrives and the condition holds |
| `:= [Trip]` | when the condition holds, checked on any event the block receives |
| `:= 1` | at once |

Transitions out of a state are tried **in the order they are written**. Events wait in one first-in, first-out queue,
and a block finishes with one before the next is delivered. A block built from other blocks, with `FBS` and connections
instead of a chart, is a **composite**: `QualityControl`, `LineUp` and `Pulse` are.

This project suits events unusually well. "A scanner pass has been posted" *is* an event, and two loops should run on it
and on nothing else.

---

## 2. Following one scanner pass end to end

The gauge finishes a pass and the sheet is too light. What happens?

1. **`behavior.js`** averages the pass, adds gauge noise, and writes three neighbouring registers: the pass counter
   `%IW0`, basis weight `%IW1` and moisture `%IW2`. One Modbus read carries all three, so a new count can't arrive with
   an old weight.
2. **Modbus.** 7920 in `%IW1`, with `scale: 0.01`, becomes `QT401_BasisWeight` = 79.20 g/m².
3. **`gauge`**, a `READ_GaugeIn`, gathers the three into one structure and passes it to `qcs`.
4. **`qcs.clk`** (`ScanClock`), on the next 20 ms tick, sees that the count has changed. It emits **`PASS`**, with the
   time since the last one.
5. **`qcs.wic`** (`EventPI`) gets `PASS` as `EXEC` and acts once: the error has gone from 0 to
   +0.8, so its output rises. `mic` acts on
   the same pass.
6. **`qcs.out`** (`QualityOutputs`) turns the two loop outputs into the two handles, through the decoupler if it is on.
7. **`qcs.gate`** (`LoopOutputs`) lets the stock valve demand through only while the pump is allowed to run.
8. **`loopOut`** writes `NCV101_Cmd`, holding register 0, as an integer ×100.
9. The valve moves, and the heavier sheet reaches the gauge about 11 s later, plus the machine's own lags. Until the
   next `PASS`, `wic` holds its output.

Steps 4 to 8 happen at one instant.

---

## 3. The process model

`oip/parts/user.paper-machine/behavior.js` is an OIP part behavior. OIP calls `step(ctx)` 60 times a second. It is the
14-state model of the book's chapter 3, plus what a controller needs to have a machine to run: a drive, a pump, a steam
block valve, a web that can break, and a cold start.

### 3.1 The states

| State | Meaning | Follows |
|---|---|---|
| `xs`, `xp` | stock and steam valve positions, % | their commands, with lags of 3 s and 4 s |
| `mf` | dry fiber to the headbox, kg/min | the stock valve, mixing lag 22 s |
| `Bd` | dry weight on the wire, g/m² | fiber ÷ (speed × width), lag 6 s |
| `v` | machine speed, m/min | the reference, lag 8 s |
| `uP` | moisture ratio leaving the press | press dryness, slightly worse for a heavy sheet |
| `P2` | dryer group 2 pressure, kPa | steam in, less steam condensed, lag 14 s |
| `T1`–`T3` | shell temperatures | steam heat in, less evaporation and losses |
| `u1`–`u3` | moisture ratio leaving each dryer group | evaporation |
| `phi` | threaded fraction of the web | 15 s to thread, 2 s to break |

`deriv()` holds the equations, each with its number from the book. `drying()` gives evaporation: more with a hotter
shell, less as the sheet dries.

**This is where the two qualities couple.** More stock means more fiber for the same steam, so the sheet gets heavier
*and* wetter. More steam removes water, and that water was part of the weight.

### 3.2 Integration and simulation speed

The model advances in fixed steps of 0.1 model seconds with a fourth-order Runge-Kutta method (`rk4`). At 10x speed it
simply takes ten times as many steps, so the physics doesn't change with the speed. All plant times are **process
seconds**.

### 3.3 The scanning gauge

`plantStep()` does two things the controller must live with:

- **Transport delay.** Weight is set at the headbox, 178 m before the gauge; moisture at the last dryer, 32 m before.
  Two ring buffers hold the last 90 s, and `delayed()` looks back by distance ÷ speed. At 1000 m/min that is 10.7 s and
  1.9 s.
- **Averaging and holding.** The gauge averages one pass, posts it with noise, and holds it to the end of the next. A
  pass with sheet for less than half its time posts nothing.

`S.frame` is the sheet at the gauge right now. It is sent as `True_BasisWeight` and `True_Moisture`, marked *simulation
only*. The control loops never use it.

### 3.4 Web, line-up, and failing safe

- The web holds only with the drive and pump on, speed above 300 m/min and dry weight above 25 g/m². Otherwise it
  breaks.
- `lineUpCmd` jumps to the design point: 55 % stock valve, 306 kPa, 1000 m/min. It also restarts the noise sequence, so
  a lesson repeats exactly.
- Every command reads FALSE or 0 when nothing drives it, which is also what OIP does when polling stops for 1 s: drive
  off, both valves shut, web broken.

### 3.5 Signals

`TAGS` lists every signal as `[key, dir, type, label]`; `'in'` means the controller writes it. A Modbus register holds a
16-bit integer, so analogs are scaled: weight ×100, moisture ×1000, pressure ×10. The rest of `step()` moves the 3D
scene and fills the readouts.

---

## 4. The generators

### `tools/build_machine_part.py`

Writes the 3D rig, `manifest.json`: shapes, moving joints, lamps and labels. A few dimensions are shared with
`behavior.js` and marked `behavior` in the comments. `tools/test_part.js` checks that the two agree.

### `tools/build_project.py`: the I/O map

The **single source of truth** for the 72 I/O points:

```python
io("NCV101_Cmd", "%QW0", "REAL", "NCV-101 thick stock valve demand", m("stockValve"), 0.01, "%")
#   point name    address  type    description                          owner in the scene  scale  unit
```

From this list it writes the OIP scene, the Modbus manifest, `cuttle/tags/io.yaml` and a CSV for people. Addresses
convert simply: `%IX4.1` is discrete input 4·8+1 = 33, and `%QW2` is holding register 2.

- It fails if an address or a name is used twice, or a BOOL sits on a register.
- `chart_steps()` reads the step names out of `MachineSequence` in `machine.fb`, so the panel's step display can't
  disagree with the chart.
- A `host:` you changed in the manifest survives a rebuild.

---

## 5. Configuration and data

### `cuttle/cuttle.yaml`

- **`scan-rate: 20ms`.** At 10x speed, 50 ms of real delay is half a second to the process, so the controller polls as
  fast as the loops run.
- **`events:`** is the complete list of events a browser may send.
- **`hmi: hmi`** serves the operator screen at `/hmi/`.
- **There are no tasks.** The timing is in `app.fb`.

### `cuttle/tags/machine.yaml`

Every setpoint: grade, modes, manual stations, tuning, decoupler, simulation settings and limits, each with a unit and
description. Values the controller computes aren't points; you read them by path, such as `qcs.StockCmd` or `seq.Step`.
A setpoint changed while running isn't saved: copy it into `init:` to keep it.

### `cuttle/types.st`

The structures that travel on the wires. Fields are named after points, so `READ_Grade` reads `WeightSP`, `MoistSP` and
the rest as one value, and `WRITE_Grade` writes them back. Fields that change together arrive as one event.

---

## 6. The wiring: `app.fb`

`app.fb` has no logic. Three clocks drive it:

| Clock | Every | Runs |
|---|---|---|
| `tick` | 20 ms | `settle` → `seq`, and `qcs` → `loopOut` |
| `fast` | 50 ms | `prot` |
| `slow` | 100 ms | `stations`, and `alarms` → `totals` → `display` → `panelOut` |

**Protection also runs whenever something changes:**

```st
fast.EO TO prot.REQ;
machine.IND TO prot.REQ;
panel.IND TO prot.REQ;
seq.CHG TO prot.REQ;
lineUp.CHG TO prot.REQ;
prot.CNF TO cmdOut.REQ;
prot.CNF TO seq.REQ;
```

An E-stop goes from `panel.IND` through `prot` to the outputs at one instant. The 50 ms clock is still needed: trip
delays use `TON` timers, and a `TON` notices the time only when its block runs.

`seq` and `prot` run each other. That circle ends because `seq` emits `CHG` only when it changes state. If one never
settled, cuttle would halt the device as an "event storm" and return the outputs to their `init` values.

**Settings flow in a circle too.** A panel button reaches `keys`, which writes the `WeightSP` point through `gradeOut`;
`grade` then reads it and passes it on. The panel, the screen and the HTTP API all change the same point, so there is
only one setpoint.

---

## 7. Sequence, protection and alarms: `machine.fb`

### 7.1 `MachineSequence`

```
          START                 Settled                 threaded
 STOPPED ------> STARTING ------------------> THREADING ---------> MAKING_PAPER
    ^                                             ^                     |
    | STOP or Trip, from any state                | THREAD              | no sheet at the reel
    |                                             +---- SHEET_BREAK <---+
```

| `Step` | State | `RunReq` | `ThreadReq` | `Permissive` |
|---|---|---|---|---|
| 0 | `STOPPED` | off | off | off |
| 1 | `STARTING` | on | off | off |
| 2 | `THREADING` | on | on | unchanged |
| 3 | `MAKING_PAPER` | on | off | on |
| 4 | `SHEET_BREAK` | on | off | unchanged |

**"Unchanged" is deliberate.** `Permissive` lets the quality loops run. On a first start it stays off until there is
paper. After a break it stays on through rethreading, so the loops keep their last outputs instead of starting over.

In each running state, STOP and Trip are written first, so they win. The line-up can jump to `MAKING_PAPER` from
anywhere, except with a trip.

### 7.2 `SettleTimer`

Counts **process** seconds with speed within 20 m/min and pressure within 15 kPa of target. Either one leaving its band
restarts the count. After `SettleTimeSP`, 90 s, threading may begin; by then the stock flow has settled as well.

### 7.3 `MachineProtection`

The sequence only *asks* (`RunReq`, `ThreadReq`). This block decides, so a sequence bug can't run the machine through a
trip.

| Algorithm | Does |
|---|---|
| `Detect` | finds the causes: E-stop; drive silent 10 s after its command; pump silent 5 s after |
| `Latch` | keeps the first cause in `FirstOut` (1 E-stop, 2 drive, 3 pump) and holds `Trip` |
| `Release` | on `RESET` only, and only if no cause is left |
| `Permit` | turns requests into commands |

```st
running := Machine.M401_Running OR LineUp;
Pump := RunReq AND NOT Trip AND running;
Steam := RunReq AND NOT Trip AND running;
```

No stock goes onto a stopped wire, and no steam into cylinders that aren't turning: they would heat on one side and bow.

The E-stop and STOP contacts are **normally closed**. A press reads FALSE, and so does a broken wire.

### 7.4 `MachineAlarms`

Quality alarms count only after 2 s of making paper with sheet at the reel, because the gauge holds its last reading
through a break. `SteamAtLimit` deserves attention: with the steam valve wide open, PIC-301 has nothing left and
moisture is about to be lost.

---

## 8. The quality loops: `quality.fb`

`QualityControl` is a composite, and the heart of the project.

```
 REQ --> sig --> clk --PASS--> wic, mic, wicS, micS      act once per scanner pass
                  |
                  +----REG---> pic, sic                  act every 0.5 process seconds
                  |
                  +----CNF---> wic > mic > wicS > micS > out > pic > sic > gate --> CNF
                                                          |
                                                          +--REBASE--> the four quality loops
```

The `CNF` chain runs on every tick. In it, a loop that isn't in automatic follows its handle; one that is just holds.

| Loop | Block | Measures | Moves | Acts on |
|---|---|---|---|---|
| WIC-401 | `wic` | basis weight | stock valve, 15–95 % | `PASS` |
| MIC-401 | `mic` | moisture | PIC-301's setpoint, 60–480 kPa | `PASS` |
| PIC-301 | `pic` | dryer pressure | steam valve, 0–100 % | `REG` |
| SIC-401 | `sic` | production | machine speed, 400–1250 m/min | `REG` |
| swapped pair | `wicS`, `micS` | the same two | each other's handle, for lesson 6 | `PASS` |

### 8.1 `ScanClock`: when to act

```st
dtp := DT * INT_TO_REAL(SCALE);
sincePass := sincePass + dtp;
newPass := started AND Gauge.QT401_ScanCount <> lastCount;
regDue := sinceReg >= REG_S - 0.001;
```

- **A new pass is a change in the counter**, not in the reading. Two passes may well post the same weight.
- **`started`** stops the counter's first value from looking like a pass.
- **`PASS_DT` is limited to two periods.** After a break the last pass could be minutes ago, and one huge integral step
  would throw the valve to its stop.

**Why not run the loops continuously?** The reading is held for 20 s. At every 0.5 s, a loop would integrate the same
old error forty times before seeing what its first move did.

### 8.2 `EventPI`: the controller

All six loops use this one type. It is a PI in velocity form:

```st
p := KC * ERR;
sumP := sumP + (p - lastP);
lastP := p;
raw := base + sumP + integ;
CV := LIMIT(CV_MIN, raw, CV_MAX);
integ := integ + (KC * ERR + (CV - raw)) / TI * DT;
```

- **`base`** is the output when the loop took over. The loop only adds changes to it, which is what makes the changeover
  **bumpless**.
- **Proportional action comes from the *change* in error**, so an error that was already there at the changeover doesn't
  kick the valve.
- **Anti-windup by back-calculation.** While the output is at a limit, `CV - raw` is not zero and pulls the integral
  back. When the error turns, the valve leaves its limit promptly.
- **`primed`** makes the first `EXEC` after a changeover take its own error as the starting point. The reading held
  before could be minutes old, or the 0 a gauge shows before its first sheet.
- **`DIRECT`** is TRUE for moisture: a wetter sheet asks for more steam.

The chart separates *when* from *what*:

```st
HOLD TO REBASED := REBASE;
HOLD TO ACTING := EXEC [AUTO AND TI > 0.0];
HOLD TO TRACKING := REQ [NOT AUTO];
HOLD TO HOLDING := REQ;
```

`EXEC` acts, `REQ` follows or holds, and `REBASE` restarts from the present output. `TI > 0.0` prevents a division by
zero.

### 8.3 `QualityOutputs`: the decoupler

`Mix` turns the two controller outputs, `cB` and `cM`, into the two handles (3.26):

```st
STOCK := LIMIT(STOCK_MIN, cB + a12 * (cM - D.RefPress), STOCK_MAX);
PRESS := LIMIT(PRESS_MIN, cM + a21 * (cB - D.RefStock), PRESS_MAX);
```

When WIC-401 adds 1 % of stock, `D21` = 14.5 raises the dryer pressure setpoint by 14.5 kPa at the same moment. The
extra fiber gets its extra drying before the gauge sees anything. `D12` = 0.023 works the other way. They come from the
process gains: `D21` = −K21/K22 and `D12` = −K12/K11.

**The harder half is changing over without a bump.** `Back` solves those two equations in reverse: given where the
handles are *now*, what controller outputs would put them there?

```st
k1 := STOCK + a12 * D.RefPress;
k2 := PRESS + a21 * D.RefStock;
TRACK_B := (k1 - a12 * k2) / (1.0 - a12 * a21);
TRACK_M := k2 - a21 * TRACK_B;
```

A loop in manual follows its `TRACK` value. When the decoupler or the pairing changes, the handles hold for that pass,
and `REBASE` makes every loop start again from `TRACK`, so nothing moves.

The division needs `a12 * a21` well below 1. With the defaults it is 0.33, and `Mix` limits it to 0.9 whatever is
entered.

### 8.4 `LoopSignals`: who is in automatic

`Choose` works out each loop's mode:

- Every quality loop needs `Permissive`, the `QcsAuto` master switch, and no line-up in progress.
- Moisture also needs PIC-301 in automatic, since it moves that loop's setpoint.
- Production needs WIC-401 in automatic and a full-width web. Speed changes tonnage only while something else holds the
  weight.
- With the steam block valve shut, PIC-301's output waits at 0, so opening it can't slam steam into cold cylinders.

`Measure` computes production the way a mill computer does: weight × speed × width × 60 ÷ 1 000 000, in t/h. At the
design point, 80 × 1000 × 8 × 60 ÷ 1 000 000 = 38.4.

### 8.5 `LoopOutputs`

The last gate: stock is 0 without the pump, and speed is 0 without the drive.

---

## 9. The operator's side: `operator.fb`

| Block | Job |
|---|---|
| `Buttons` | panel presses (found with `R_TRIG`) and events from the screen both become the same commands |
| `SettingKeys` | AUTO/MAN, DECOUPLE, WT ±1, MO ±0.1, SIM SPEED |
| `ManualStations` | the four manual values |
| `LineUp`, `LineUpSteps` | the training jump to the design point |
| `Pulse` | the 0.3 s web-break command |
| `Simulation` | simulation settings, held in range |
| `Totals` | tonnes made and off specification |
| `PanelDisplay` | lamps, readouts, stack light |

Four of these are worth a closer look.

**`SettingKeys` limits setpoints whoever wrote them.** `grade.IND` fires its `CLAMP` event after any change, including
one from the HTTP API. A weight of 500 is written back as 130. It emits only if a value was out of range, so the circle
ends.

**`ManualStations` follows the loops.** While a loop is in automatic, its manual value copies the loop's output.
Switching to manual then holds what is there. A start or a line-up loads the design values instead.

**`LineUp` presets first, then jumps.** `Active` puts every loop at its design output and starts the drive. Half a
second later, with those commands already at the machine, `Jump` tells the simulation to move. The two delays are
`E_DELAY` blocks around a three-state chart, `OFF` → `PRESET` → `JUMP_NOW`.

**`Totals` judges the true sheet**, which only a simulation can read. This is scorekeeping, not control. A mill would
judge it on the reel, in the laboratory.

---

## 10. The operator screen

`cuttle/hmi/index.html` is one plain file with no build step. It loads `/hmi.js`, cuttle's small screen kit.

```js
hmi.command('commands', 'Thread', () => hmi.send('buttons.THREAD'), () => step() === SHEET_BREAK);
hmi.field('grade', 'WeightSP', { label: 'Basis weight', unit: 'g/m²', min: 45, max: 130 });
```

- **Reading.** `hmi.get('seq.Step')` returns a block's value and `hmi.get('PT301_Dryer')` a point's.
- **Writing.** The page can only write setpoints and send the events listed in `cuttle.yaml`. The blocks still decide.
- **The two upper trends are the lesson.** The dashed line is the setpoint, the stairs are what the gauge posted, and
  the smooth line is the sheet itself. The gap between the last two is what the controller can't see.
- **Dead time** is worked out live: distance ÷ speed, plus one pass. At design that is 30.7 s for weight and 21.9 s for
  moisture.
- **A manual value can be edited only when its loop doesn't own it**; otherwise the screen shows the loop's output.
- **Trends sample on a clock**, not when data arrives, so a quiet controller doesn't squeeze the time axis.

---

## 11. The acceptance tests

`cuttle test cuttle` runs 18 tests in **virtual time**: minutes of papermaking take milliseconds, and timers are exact.

| File | Tests | Covers |
|---|---|---|
| `loops_test.yaml` | 7 | acting once per pass, direction, bumpless changes, windup, production |
| `machine_test.yaml` | 6 | start, sheet break, E-stop, a drive that doesn't answer, broken STOP wire, buttons |
| `events_test.yaml` | 5 | same-instant trips, screen commands, the break pulse, setpoint limits |

**There is no machine in a test.** Each one plays the machine: it *gives* readings and pass counts, and *expects* valve
commands. To check that a loop holds between passes, a test changes the reading without changing the count and expects
no movement.

The tests cover the logic, not whether the tuning is good. For that, use the tools below.

---

## 12. Bench and lesson tools

| Tool | What it does | Needs |
|---|---|---|
| `tools/oip_mock.js` | stands in for OIP's part runtime; the others use it | |
| `tools/oip_server.js` | stands in for OIP: the real `behavior.js`, the panel and a Modbus server on port 5020 | |
| `tools/test_model.js` | checks the model against the book's numbers | nothing |
| `tools/test_part.js` | checks the scene, the rig and the behavior against each other | nothing |
| `tools/test_hmi.mjs` | works the operator screen in headless Chrome, on its own simulator | Chrome |
| `tools/lesson.js` | runs one lesson on the running controller and measures the sheet | `cuttle run` |
| `tools/closed_loop.js` | machine and control law together in one process, with a chosen lag | nothing |
| `tools/explain.js` | prints the offline figures in LEARN.md | nothing |

**`closed_loop.js` has its own copy of the control law, in JavaScript.** It answers in seconds what a lesson takes
minutes to show. Because it is a copy, a change to `quality.fb` must be made there by hand too.

---

## 13. Design rules and the problems they prevent

| Rule | Prevents | Where |
|---|---|---|
| **Act once per measurement** | integrating the same old error forty times | `ScanClock`, `EventPI` |
| **Every changeover starts from where the handle is** | a bump on AUTO/MAN, decoupler or pairing changes | `TRACK`, `REBASE` |
| **Limit the time step after a gap** | one huge integral step after a sheet break | `PASS_DT` |
| **Ignore the first reading's history** | a kick from a stale or zero reading | `primed` |
| **Stop the integral at a limit** | a steam valve slow to come back from wide open | back-calculation |
| **Sequences ask, protection commands** | a sequence bug bypassing a trip | `RunReq` and `Permit` |
| **FALSE and 0 are safe** | a running machine with a dead controller | every command |
| **Never control on the "true" values** | a scheme that works only in simulation | `True_...` points |

---

## 14. How to extend it

**Before you start: time has to agree in several places.** `ScanClock.DT` and `SettleTimer.DT` are 0.02 s to match
`tick`, and `Totals.DT` is 0.1 s to match `slow`. If you change a clock in `app.fb`, change its `DT`, or integrals,
settling and tonnage run at the wrong speed.

**Add an I/O point**

1. Add an `io(...)` line in `tools/build_project.py`; for a machine signal, add it to `TAGS` in `behavior.js` too.
2. Run `python3 tools/build_project.py`.
3. Add the field to a structure in `types.st`, use it in a block, and add a test.
4. Run `cuttle check cuttle`, `cuttle test cuttle` and `node tools/test_part.js`.

**Add a trip**

1. In `MachineProtection`, add its condition in `Detect` and to `cause`.
2. Add an `FO_` constant and a line in `Latch`, placed by priority.
3. Add its text to `FIRST_OUT` in `hmi/index.html`, and test both sides of its delay.

**Add an alarm**

1. Add an output to `MachineAlarms`, list it in `CNF WITH`, and set it in `Judge`.
2. Add it to `Quality` or `Condition`, so the stack light shows it, and to `ALARMS` in `hmi/index.html`.

**Add an operator command**

1. Add an event input to an application-level block, and a transition that uses it.
2. List it under `events:` in `cuttle.yaml` as `instance.EVENT`.
3. Add a `hmi.command(...)` to the screen, and a test that uses `send:`.

**Retune a loop** from the operator screen while `node tools/lesson.js` measures the result. When you are happy with a
value, copy it into `init:` in `tags/machine.yaml`. Its gain is in output units per input unit, so WIC-401's 0.32 means
0.32 % of valve for each g/m².
