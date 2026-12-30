# Compressor Station 410: Detailed Code Explanation

This document walks through the code of the project, file by file: what it does, and why it is written that way. Read
[README.md](README.md) first for the overview and how to run it. The process itself is explained in
[Gas_Pipeline_Control_Processes.md](Gas_Pipeline_Control_Processes.md).

Listings are taken from the source, sometimes shortened with `...`. To see any block as a diagram, open its file in VS Code
with *cuttle: Open Visual Editor*, or run `cuttle graph -type UnitSequencer cuttle`.

**Contents**

1. [The big picture](#1-the-big-picture)
2. [Following one signal end to end](#2-following-one-signal-end-to-end)
3. [The process model: `behavior.js`](#3-the-process-model)
4. [The generators: `build_station_part.py` and `build_project.py`](#4-the-generators)
5. [Configuration: `cuttle.yaml`, the tags, `types.st`](#5-configuration-and-data)
6. [The wiring: `app.fb`](#6-the-wiring-appfb)
7. [The station: `station.fb`](#7-the-station-stationfb)
8. [Load control: `load.fb`](#8-load-control-loadfb)
9. [One compressor unit: `unit.fb`](#9-one-compressor-unit-unitfb)
10. [The operator screen: `hmi/index.html`](#10-the-operator-screen)
11. [The acceptance tests](#11-the-acceptance-tests)
12. [Bench tools](#12-bench-tools)
13. [Design rules and the bugs they prevent](#13-design-rules-and-the-bugs-they-prevent)
14. [How to extend it](#14-how-to-extend-it)

---

## 1. The big picture

```
 +------------- Open Industry Project (OIP) -------------+          +------------------ cuttle run ------------------+
 |                                                       |          |                                                |
 |  user.compressor-station part (behavior.js, 60 Hz)    |          |  READ_ blocks --events--> function blocks      |
 |    gas network, compressors, turbines, scrubber       |  Modbus  |    station  leadLag  load  unit1  unit2        |
 |    writes sensors ----------> %IX / %IW --------------+--- TCP --+->  esd  aux  display                           |
 |    reads commands <---------- %QX / %QW <-------------+-- :5020 -+--  WRITE_ blocks <--events--                   |
 |                                                       |          |                                                |
 |  panel: buttons, selectors, lamps, displays           |          |  http://127.0.0.1:8081       the blocks, live  |
 |    (also bound to %I / %Q)                            |          |  http://127.0.0.1:8081/hmi/  operator screen   |
 +-------------------------------------------------------+          +------------------------------------------------+
```

- **OIP is the Modbus TCP server and cuttle is the client.** Every 50 ms the driver reads the discrete inputs and input
  registers, and writes the outputs that changed. It also rewrites every output each 100 ms.
- **OIP knows nothing about control.** The station part only simulates physics: it reads commands and writes sensors.
- **The controller knows nothing about physics.** It sees named points, such as `PT102_Discharge`.

### Three ideas from IEC 61499

If you know IEC 61131-3, these are what is different here.

1. **A block runs when an event reaches it**, not on every scan. Between events it does nothing.
2. **Data travels on wires, with events.** There are no global variables. `REQ WITH In, SP` means that `In` and `SP` are
   sampled when `REQ` arrives, and at no other time. An output reaches its wires only when an event that lists it is emitted.
3. **A block's behavior is an execution control chart (ECC).** Each state runs algorithms, then emits events:

```st
EC_STATES
  WAIT;
  CHECK : Detect, Latch, Permit -> CNF;
  ACK : Detect, Latch, Release, Permit -> CNF;
END_STATES
EC_TRANSITIONS
  WAIT TO CHECK := REQ;
  WAIT TO ACK := RESET;
```

Read it as: in `CHECK`, run `Detect`, `Latch` and `Permit`, in that order, then emit `CNF`. The forms of a transition are:

| Transition | Taken |
|---|---|
| `:= REQ` | when `REQ` arrives |
| `:= REQ [x > 5.0]` | when `REQ` arrives and the condition holds |
| `:= [Trip]` | when the condition holds, checked on any event the block receives |
| `:= 1` | at once |

Transitions out of a state are tried **in the order they are written**. One event takes at most one event transition; only
transitions without an event can follow it. Events wait in one first-in, first-out queue, and a block finishes with one
before the next is delivered.

A block built from other blocks, with `FBS` and connections instead of a chart, is a **composite**. `CompressorUnit` and
`LoadControl` are composites.

### The "want → permission → command" pattern

The most important structural idea in the project:

```
 UnitSequencer                    UnitProtection                            field
 -------------                    ------------------------------------      ----------------------------------
 Want.Fuel  ------- event ----->  Cmd.FuelValveCmd := Want.Fuel      ---->  U1_FuelValveCmd --> %QX1.5 --> valve
   "I would like fuel"                                AND NOT Trip
```

- A sequence never writes an output. It only sets `Want...`.
- The protection block owns the output and decides whether each request is honored.

So no sequence bug can open a fuel valve during an ESD. Real turbine controls separate *sequencing* from *protection* in the
same way. The same pattern joins `Station` to `StationProtection`.

---

## 2. Following one signal end to end

Here is the life of **pressing U1 START** until the lube oil pump runs.

1. **OIP panel.** The `u1_pb_start` button is bound to `%IX6.0`. A press makes it TRUE for 0.3 s.
2. **Modbus.** `%IX6.0` is discrete input 6·8+0 = **48**, which `modbus_manifest.yaml` names `U1_PB_Start`.
3. **`in1`**, a `READ_UnitIn(PREFIX := 'U1_')`, sees one of its points change. It gathers all of them into one `UnitIn`
   structure and emits `IND`, which runs the unit's protection. The sequence takes the button on its next 100 ms `REQ`.
4. **`unit1.sense`** (`UnitSense`) finds the rising edge and sets `StartEdge`.
5. **`unit1.seq`** (`UnitSequencer`) is in `STOPPED`. If the station is ready and nothing is tripped, it moves to `PRELUBE`.
   There `Ask` sets `Want.Lube`, and the state emits `CHG`.
6. **`unit1.prot`** (`UnitProtection`) receives `CHG` as `REQ`. Lube oil is never refused, so `Cmd.LubePumpCmd` goes TRUE. It
   emits `CNF`, which leaves the unit as `CMDS`.
7. **`cmd1`**, a `WRITE_UnitCmd(PREFIX := 'U1_')`, writes the point `U1_LubePumpCmd`. That is coil `%QX1.0`, address **8**.
   Steps 4 to 7 happen at one instant, with no scan between them.
8. **`behavior.js`** reads the coil and lube pressure rises toward 45 psig. It writes 450 to `%IW16`; the manifest's
   `scale: 0.1` makes `U1_PT_LubeOil` 45.0.
9. `UnitSense` sees at least 20 psig for 5 s and sets `LubeHeld`, and the chart moves on to `PURGE`.

The operator screen's button is shorter. It sends the event `unit1.DO_START`, which goes straight to `sense` and is
remembered there until the next `REQ`.

---

## 3. The process model

`oip/parts/user.compressor-station/behavior.js` is an OIP part behavior. The migration did not change it. OIP calls `step(ctx)` at
60 Hz. The part reads its command tags, advances the physics by `ctx.dt`, and writes sensor tags, joint
positions (moving 3D pieces), lamps, and text.

### 3.1 Constants

```js
const VALVE_STROKE = 0.12, RC_STROKE = 0.2, LG_SPAN = 1.5, PLUME_RISE = 2.5
const PATHS = [['mainUp', 5.0], ['bypass', 19.0], ...]   // flow-marker paths and their lengths in metres
```

The first block is shared with the geometry generator, `build_station_part.py`. For example, a valve stem's
prismatic joint travels 0 to 0.12 m, so the behavior must write `0.12 × position`. Both files must agree; the
comment says so.

The process constants define the gas network:

| Constant | Meaning |
|---|---|
| `ATM = 14.7` | pressures are kept **absolute** (psia) inside the model, and gauge (psig) at the tags |
| `PCG = 464.7` | the downstream "city gate" pressure the demand flows into (450 psig) |
| `K_*` | valve and pipe **conductances**, MMSCFD per psi when fully open. `K_SV = 40` means SV-101 passes 40 MMSCFD per psi of difference across it |
| `C_*` | **capacitances** of each volume, MMSCFD·s per psi. The mainline volumes (`C_UP`, `C_LINE` = 60) are big and slow; the unit cases (`C_CS`, `C_CD` = 0.6) are small and fast |
| `QCH, RMAX, SURGE_HN, PREF` | the compressor map (below) |

### 3.2 Tag parameters

`STATION_TAGS` and `UNIT_TAGS` list every signal as `[key, dir, type, label]`:

- `dir: 'in'` means the PLC writes it (a command), and `'out'` means the part writes it (a sensor).
- A loop after `params` turns each into an OIP **tag parameter**, which shows up in OIP's Inspector under
  "Comms". The scene binds each one to a Modbus address, e.g. `"svOpenCmd": "%QX0.0"`.
- Unit tags are generated twice, with `u1` / `u2` prefixes, so `UNIT_TAGS` describes one unit and the code stays
  symmetric.

Analog values travel as **INT ×10** (one decimal place), because a Modbus register is a 16-bit integer.
Vibration is ×100 (mils need two decimals) and T5 is ×1 (1,150°F ×10 would overflow 32,767). The
Modbus manifest's `scale:` undoes each factor.

The other params appear in the Inspector as knobs:

- **Plates** (text on signs).
- **Labels:** the name tags on every valve and machine (USV-1, UDV-1, LUBE OIL PUMP, STARTER, COMBUSTOR /
  IGNITOR and so on). `build_station_part.py` writes them between the `// <labels>` markers of `LABELS`, and each becomes
  a string param, so you can rename any of them in the Inspector.
- **Process:** demand, upstream pressure, ambient temperature, condensate rate, PSV set.
- **Faults** to inject: `u1Fault`, `u2Fault`, `slug`, `fanFail`.

### 3.3 State and initialization

`S` holds everything that changes: pressures, valve positions, unit states, and animation state. `newUnit()`
creates one unit's state: case pressures `pcs` / `pcd`, speed `N` (0–1), flame, T5, lube, vibration, the
valve positions, and surge bookkeeping.

`init()` starts the station in the **bypass-only steady state**, so nothing lurches when you press Play. With
the station closed, gas flows source → upstream line → bypass → downstream line → demand. In steady state the
three flows are equal:

```
K_SRC*(Psrc - Pu) = K_BV*(Pu - Pl) = Kd*(Pl - PCG)
```

The code solves this for `pl` in closed form. With the defaults that gives the downstream line
≈ 659 psig at ≈ 209 MMSCFD. `test_part.js` checks this. The yard (`pys`, `pyd`) starts at atmospheric: blown
down, as a station would be after maintenance.

`demandAt()` returns the downstream draw as a fraction:

- In `fixed` mode it is the `demand` param.
- In `swing` mode it is a sine between `swingLow` and `swingHigh` over `swingPeriod` seconds, a compressed daily
  load cycle.

### 3.4 One tick: valves

```js
S.sv = stroke(ctx, S.sv, cmd(ctx, p.svOpenCmd), 6)          // fails closed: no command -> closes
S.bv = stroke(ctx, S.bv, !cmd(ctx, p.bvCloseCmd), 6)        // fails open: the command is "close"
S.bdv = stroke(ctx, S.bdv, !cmd(ctx, p.bdvCloseCmd), 2)     // fails open = blows the yard down
```

`stroke()` moves a position (0 = closed, 1 = open) toward its target at full stroke in N seconds. **The polarity
of each command is chosen so that FALSE is the safe state.** OIP sets every PLC output to FALSE when Modbus
polls stop for 1 s, so a dead PLC automatically gives the ESD posture: suction and discharge closed, bypass
open, yard vented, fuel off.

The anti-surge valve is the analog case. Its command is a **close demand** in % ×10:

```js
const rcWant = 1 - clamp(num(ctx, p[pre + 'RecycleCloseCmd']) / 1000, 0, 1)   // 0 -> fully open
u.rc = ctx.approach(u.rc, rcWant, dt / (rcWant > u.rc ? 1.0 : 4.0))           // opens in 1 s, closes in 4 s
```

A lost signal reads 0, which means fully open: the safe position for an anti-surge valve. The valve also
**opens fast and closes slowly**, as real ASV actuators are built to: surge develops in under a second, but
closing fast would upset the process.

### 3.5 One tick: the gas network

This is the heart of the model: a lumped-volume network integrated with **30 substeps per tick** (`SUB = 30`,
so h ≈ 0.56 ms). The unit cases are tiny volumes with big conductances, and a single 16 ms Euler step would
oscillate and blow up. Substepping keeps it stable.

Each substep computes every flow from the current pressures:

```js
f = { src: K_SRC * (psrc - S.pu),                       // upstream station feeding the line
      bv:  S.bv * K_BV * Math.max(0, S.pu - S.pl),      // bypass: a check valve, forward only
      sv:  S.sv * K_SV * (S.pu - S.pys),                // into the station
      dv:  S.dv * K_DV * (S.pyd - S.pl),                // out of the station
      dem: D * K_DEM * Math.max(0, S.pl - PCG),         // the customers
      bdvS/bdvD: blowdown to atmosphere, psv: relief above set }
```

Then it integrates each volume's pressure from its net flow: `P += h · (in − out) / C`. Four volumes are
station-level: upstream line `pu`, downstream line `pl`, suction yard `pys`, discharge yard `pyd`. Each unit has
two: case suction `pcs` and case discharge `pcd`.

Per unit, the flows are:

- `qusv`: suction valve, yard → case.
- `qc`: through the compressor wheel (from the map). A stopped wheel still lets gas pass forward:
  `K_PASS·(pcs−pcd)`.
- `qrc`: the recycle (anti-surge) valve, discharge → suction.
- `qudv`: the discharge valve, with a **check valve** so gas only leaves the unit.
- `vs` / `vd`: case vent to atmosphere.

The check valves matter physically:
- On the unit discharge, the line can't backflow into a stopped compressor.
- On the bypass, gas can't flow backward around the station when it's compressing above the upstream pressure.

### 3.6 The compressor map: `compressor()`

```js
hn  = (pcd/pcs - 1) / (RMAX - 1)                      // normalized head: 0 = no lift, 1 = the shut-off ratio 1.8
Q   = N * QCH * sqrt(1 - hn/N^2) * pcs/PREF            // the speed line
surge when hn > SURGE_HN * N^2                         // SURGE_HN = 0.85
```

- **Each speed line** (fixed N) is an ellipse-like curve: flow falls as head rises, reaching zero at hn = N².
  Flow scales with suction density (`pcs/PREF`), because the map is in standard volumetric flow.
- **Surge** is the region left of the curve hn = 0.85·N², where the compressor can no longer hold the head.
  In surge:
  - Flow collapses and oscillates at 1.5 Hz: `qc *= 0.35 + 0.3·sin(…)`.
  - Vibration jumps by 3.8 mils.
  - Discharge temperature rises 40°F.
  - The surge lamp flashes and the surge counter increments.
  
  Surge is detected on a 0.2 s filtered head with a 1 s hold, so it doesn't chatter.

**Why the PLC's surge line matches the plant exactly.** At the surge boundary hn = 0.85·N², so
N = √(hn/0.85), and the flow there is Q = N·400·√(1 − 0.85) = 154.9·N. Substituting N:

```
Q_surge = 154.9 * sqrt(hn / 0.85) = 168.0 * sqrt(hn)    (x pcs/615 for density)
```

That 168.0 is `KSL` in `AntiSurge` (`cuttle/unit.fb`). The PLC computes the true surge line from the same three
measurements a real anti-surge controller uses: suction pressure, discharge pressure, and flow.

### 3.7 The gas turbines

For each unit:

- **Combustion:**
  - Fuel off (or a `flameout` fault) kills the flame.
  - With fuel *and* ignitor *and* N ≥ 15%, the flame lights after 1 s, unless the fault is `failToLight`.
- **Speed:**

  | Condition | Speed behavior |
  |---|---|
  | Flame lit | approaches `max(45%, SpeedRef)`. Acceleration is 6%/s below 50% with the starter helping, 2%/s without, 4%/s above 50% |
  | Starter only | cranks toward 25% |
  | Neither | coasts down at 5%/s |

- **T5 (exhaust temperature):**
  - A 950°F light-off spike below 55% speed.
  - Then `760 + 300·(N−0.6)/0.45`, so ≈ 1,040°F at maximum speed (102%), under the 1,080 alarm and 1,150 trip.
  - The `exhaust` fault adds up to +450°F over 15 s.
- **Lube oil:** 45 psig with the pump on; the `lube` fault gives 11 psig, below the 15 psig trip.
- **Vibration:** `0.3 + 1.3·N²` mils, plus the surge term, plus the `vibration` fault ramp of 0.08 mils/s.
  At full speed (1.6 mils baseline) it crosses the 2.5 alarm about 11 s into the fault and the 4.0 trip about 30 s in; a little later at lower speed.
- **Discharge temperature:** the isentropic temperature rise for gas (k ≈ 1.4, exponent 0.2857) at 78%
  efficiency: `Td = Ts·(1 + (r^0.2857 − 1)/0.78)`.
- **Animation angles:** coupling, starter and lube pump.

### 3.8 Aftercooler and scrubber

**E-301 aftercooler:**
- Mixes the two units' discharge temperatures, weighted by flow.
- Removes a fraction of the approach to ambient: effectiveness 0.15 with natural draft, +0.40 for fan 1,
  +0.25 for fan 2.
- `fanFail = yes` stops both fans regardless of command.

**V-110 scrubber:**
- Liquid arrives in proportion to the gas through SV-101 (`liquidRate`), plus 6%/s with `slug = yes`.
- The dump valve drains 5%/s when the vessel has pressure behind it.
- LSHH is the 90% level.

### 3.9 Outputs

- **Sensors to the PLC:**
  - The `W()` and `N10()` helpers write booleans and scaled integers, skipping any tag left unbound.
  - Limit switches are true at ≥ 98% (open) or ≤ 2% (closed). In mid-stroke both are false, as on a real valve.
- **3D:**
  - Valve stems: `J[v] = VALVE_STROKE·pos`.
  - Open and closed lamps on each valve.
  - The recycle valve stem, the scrubber float (`lgFloat`), and the spinning shafts and fans.
- **Flow markers:**
  - Three markers per pipe run move at a speed proportional to the flow through it, and wrap around.
  - With no flow they stop. Reverse flow runs them backward.
- **Plumes:** three puffs rise from a stack top while it is venting or burning, and finish their rise when it
  stops.
- **Step, state and first-out names on the panel:** `oip/parts/user.step-display` is a small amber readout that
  decodes a number display into its constant name. It reads the same output the number display shows, so it adds
  no I/O. Each one's `states` param (`0=DOWN;1=PRESSURIZING;...`) is built by `build_project.py` from the
  `.fb` sources, so the panel can't drift from the controller:

  | Under | Reads | Names from |
  |---|---|---|
  | STATION | `%QW17` | the states of `Station` in `cuttle/station.fb` (DOWN ... ESD) |
  | U# STEP | `%QW23` / `%QW33` | the states of `UnitSequencer` in `cuttle/unit.fb` (STOPPED ... SHUTDOWN) |
  | U# 1ST OUT | `%QW24` / `%QW34` | the constants of `UnitProtection` in `cuttle/unit.fb` (FO_NONE ... FO_START) |

  The readouts are 0.26 m wide, wider than the 0.14 m column pitch. So each unit's row reads SPEED, ASV, MARGIN,
  STEP, a gap, 1ST OUT: the empty column keeps the STEP and 1ST OUT readouts apart. Only the positions moved; the
  Modbus addresses are unchanged. Add or renumber a state or a constant and rerun the generator, and the panel follows. A number
  with no name shows `STEP n ?`.
- **Gauges:** `ctx.display(key, text)` publishes every readout on every tick, as OIP's own Digital Display
  part does. An earlier version published only when the text changed, and the gauges flashed in OIP.
- **Inspector:** `ctx.report()` lines for the OIP Inspector panel.

---

## 4. The generators

Two Python scripts write the files that would otherwise have to be kept in sync by hand.

### 4.1 `tools/build_station_part.py`: the 3D rig

This script writes `oip/parts/user.compressor-station/manifest.json`. OIP rigs are JSON: a list of **links**
(shapes with offset, rotation, color, collision, optional lamps and text labels) and **joints** that move a
link: prismatic (slides) or revolute (rotates).

The helpers build the equipment from primitives:

| Helper | Builds |
|---|---|
| `valve()` | body, flanges, actuator, a stem on a prismatic joint, open/closed lamps, and its name plate |
| `stem()` | a stem long enough to stay inside the bonnet over the whole stroke, so it never floats when the valve opens |
| `markers()` | three small spheres on prismatic joints along a pipe run |
| `puffs()` | three translucent spheres rising from a stack top |
| `spinner()` | a revolute joint for a shaft or fan |
| `gauge()` / `readout()` | a post with a text label bound by `textFrom` to a `ctx.display()` key |
| `plate()` | a sign whose text comes from a `textParam` (the Plates params) |
| `tag()` / `leader()` | a name label on a dark board (a Labels param), and a thin bar from a label to the machine it names |

The layout:
- The mainline runs along z = −7.
- The scrubber, suction header and blowdown stack are on the left; the discharge header, aftercooler and PSV are
  on the right.
- The two units are at x = −4.0 and 1.5, with each turbine's exhaust stack behind it.

At the end the script checks that every link's parent exists before it is used and that no name repeats.
`test_part.js` then checks the rig against `behavior.js`: every joint and lamp the behavior drives exists, and
nothing in the rig is left undriven.

### 4.2 `tools/build_project.py`: the I/O map

This is the **single source of truth** for the 125 I/O points. Each is created by a call to `io()`:

```python
io("SV101_OpenCmd", "%QX0.0", "BOOL", "SV-101 station suction valve: open (fails closed)", ("station", "svOpenCmd"))
#   point name      OIP addr  type    description                                      who owns it in the scene
```

The owner is either `("station", param)`, a tag param of the station part, or `("dev", id, param)`, a panel device. Helpers
(`button()`, `estop()`, `selector()`, `pilot()`, `display()`) place a panel device and register its I/O in one call.

From that list the script writes:

1. **`oip/scene.json`**: the station part with every tag param bound, the panel and all its devices.
2. **`oip/project.json`**: the package list.
3. **`cuttle/modbus_manifest.yaml`**: `%QX1.3` becomes coil 1·8+3 = 11. Analogs get `format: int16` and, where needed, a
   `scale:`. Outputs get `rewrite: 100ms`, so OIP never loses one, even after a reconnect.
4. **`cuttle/tags/io.yaml`**: role, type, unit and description. `..._NC` points start TRUE, so a test without a panel
   isn't permanently "stop pressed".
5. **`oip/oip_io_map.csv`**: the I/O list for people.

It also reads `station.fb` and `unit.fb` for the step and first-out names on the panel (§3.9). Before writing, it checks
that no address or name is used twice and that BOOLs sit only on coils and discrete inputs.

---

## 5. Configuration and data

### `cuttle/cuttle.yaml`

```yaml
server:
  addr: "127.0.0.1:8081"
  hmi: hmi    # the operator screen, at /hmi/; the blocks running are at /
  events: [buttons.DO_START, station.STOP, buttons.DO_RESET, unit1.DO_START, unit1.DO_STOP, unit2.DO_START, unit2.DO_STOP]
devices:
  - name: STATION
    point-files: [tags/io.yaml, tags/station.yaml]
```

- **`events`** is the complete list of events a browser may send. Anything else is refused.
- **There are no tasks here.** The timing is in `app.fb`, as `E_CYCLE` blocks (§6).

### `cuttle/tags/station.yaml`

Only **setpoints**: pressure targets, controller gains, anti-surge lines, lead/lag thresholds, protection limits, fan and dump
settings. They can be changed while running. Values the controller computes aren't points; they are block outputs, which you
read by path, such as `unit1.Step` or `load.Load`.

A setpoint changed while running is not saved. To keep it, copy it into `init:` here.

### `cuttle/types.st`

The structures that travel on the wires. Each field is named after a point, so one block reads or writes the whole group:

```st
UnitIn : STRUCT   (* PREFIX U1_ or U2_ *)
    PB_Start, PB_Stop_NC, ZSO_USV, ZSO_UDV, ZSC_Vent, BE_Flame : BOOL;
    SE_Speed, FT_Flow, PT_Suction, PT_Discharge, VT_Vibration, PT_LubeOil, TT_T5, ZT_ASV : REAL;
```

`READ_UnitIn(PREFIX := 'U1_')` reads `U1_PB_Start`, `U1_SE_Speed` and so on. With `'U2_'` the same type serves the other
unit. Fields that change together arrive as **one** event, so a block never sees half of an update.

`StationTrips` and `UnitWants` never reach the field. They only bundle wires between blocks.

---

## 6. The wiring: `app.fb`

`app.fb` has no logic. It creates the blocks and connects them. Two clocks drive it:

| Rhythm | What runs |
|---|---|
| `scan`, every 100 ms | station → lead/lag → load control → unit 1 → unit 2 → panel display |
| `fast`, every 50 ms, **and whenever an input changes** | station protection and auxiliaries |

### The 100 ms chain

```st
scan.EO TO station.REQ;
scan.EO TO leadLag.REQ;
scan.EO TO load.REQ;
load.CNF TO unit1.REQ;
unit1.CNF TO unit2.REQ;
```

The order matters. Lead/lag sees the station's new state, and the units see the new speed. Chaining `CNF` to the next `REQ`
makes the order visible in the diagram, instead of depending on the order of a task list.

### Protection has its own path

```st
fast.EO TO esd.REQ;
panel.IND TO esd.REQ;
yard.IND TO esd.REQ;
station.CHG TO esd.REQ;
esd.CNF TO valves.REQ;
esd.CNF TO station.REQ;
esd.CNF TO unit1.PROT;
```

- **An E-stop doesn't wait for a scan.** `panel.IND` runs `esd`, which writes the valves and trips both units, all at the
  instant the input arrives. What is left is the 50 ms Modbus poll.
- **Why the 50 ms clock as well?** Trip delays use `TON` timers, and a `TON` only notices the time when its block runs. If
  vibration went high and then nothing changed, no event would come to finish the 1 s delay.
- **Protection doesn't run the controllers.** `PROT` is a separate event from `REQ`, so an input change can't make a PID
  integrate an extra time.

### Why the loops in the wiring end

`station.CHG` runs `esd`, and `esd.CNF` runs `station`. That is a circle, but `Station` emits `CHG` only when it changes
state, so the second time round nothing is emitted. If a circle never settled, cuttle would halt the device as an "event
storm" and return its outputs to their `init` values.

### Two details

- **RESET order.** `buttons.RESET` goes to `esd` first, then the units. A unit can't reset while the ESD is still latched, so
  the other order would need two presses.
- **`fillTmr`**, an `E_DELAY` of 60 s, limits pressurizing. `station.FILLING` starts it, `FILLED` stops it, and if it
  expires `TIMEOUT` goes to the station.

---

## 7. The station: `station.fb`

### 7.1 `Buttons`

`Edges` runs four `R_TRIG` blocks to find new presses, then the chart emits one event per press. Each state clears its own
flag and returns to `IDLE`. `DO_START` and `DO_RESET`, from the operator screen, enter the same states, so a click and a
press do the same thing.

STOP isn't here, because the panel's STN STOP is a **level**: held in, it must also block a start. `Station` reads it directly.

### 7.2 `Station`: the sequence

| `State` | Name | Asks for | Leaves when |
|---|---|---|---|
| 0 | `DOWN` | nothing | START, with STOP not pressed → 1 |
| 1 | `PRESSURIZING` | SV-101 open | SV-101 open and suction within `PressurizedDP` of the line → 2. `TIMEOUT` → 0 with `StartFail` |
| 2 | `READY` | and DV-102 open | a unit loads → 3 |
| 3 | `ONLINE` | and the bypass shut | no unit loaded → 2 |
| 4 | `STOPPING` | SV and DV stay open | both units done → 0 |
| 9 | `ESD_SHUT` | nothing | the ESD is reset → 0 |

From every running state the transitions are written in order of importance: ESD, then stop, then the normal next step.

```st
READY TO ESD_SHUT := [ESD];
READY TO STOPPING := [NOT Panel.PB_StationStop_NC];
READY TO STOPPING := STOP;
READY TO ONLINE := [Loaded1 OR Loaded2];
```

The first two have no event, so they are checked on *any* event the block gets. The stop button is **normally closed**: it
reads FALSE when pressed, and a broken wire reads FALSE too, so it stops the station.

`GAVE_UP` exists only to record `StartFail` on the way back to `DOWN`. `MayRun` stops the units when FALSE. It stays TRUE in
an ESD, because there the *trip* stops the units, not a stop request.

### 7.3 `StationProtection`: the ESD

One pass runs up to four algorithms.

**`Detect`** works out what is wrong now:

```st
gasTmr(IN := Panel.GD201_Gas, PT := T#2S);
demand := NOT Panel.ESD1_PB_NC OR NOT Panel.ESD2_PB_NC OR gasTmr.Q OR Panel.FD202_Fire
          OR (Yard.PT102_Discharge >= SP.DischargeHHSP);
```

Gas must hold for 2 s, so one spurious reading doesn't blow the station down. Fire and the ESD buttons act at once. It also
finds three conditions that shut the *units* down without an ESD: scrubber high-high for 1 s, discharge pressure high for 2 s,
and discharge temperature high for 5 s. The pressure one takes the units off before the high-high limit would trip the station.

**`Latch`** records the first cause and holds the ESD:

```st
IF FirstOut = FO_NONE THEN
  IF NOT Panel.ESD1_PB_NC THEN FirstOut := FO_ESD1;
  ...
IF demand THEN ESD := TRUE; END_IF;
```

Once `FirstOut` has a code, later causes find it taken. If two arrive together, the earlier line wins.

**`Release`** runs only in the `ACK` state, on `RESET`, after `Detect` and `Latch`. It clears the ESD only if `demand` is FALSE.
Because `RESET` is an event, holding the button does nothing more.

**`Permit`** turns requests into commands:

```st
equalized := Yard.PT103_Mainline - Yard.PT102_Discharge < SP.DVEqualizeSP;
Cmd.DV102_OpenCmd := WantDV AND NOT ESD AND (equalized OR Cmd.DV102_OpenCmd);
```

- DV-102 opens only when the line is less than 50 psi *above* the discharge header, so gas can't slam into an empty header.
  A header above the line is fine: it just flows out.
- `OR Cmd.DV102_OpenCmd` is a **seal-in**: once open, the valve stays open if the pressures move apart.
- `BDV104_CloseCmd := NOT ESD`. The blowdown valve is *held* shut, so losing the controller opens it.

### 7.4 `LeadLag`

It acts only with the panel selector in AUTO. The first lines map the two units onto "lead" and "lag", so each decision is
written once:

| Decision | Condition |
|---|---|
| Start the lead | ready, no unit running, lead available |
| Start the lag | the same, but the lead isn't available; or the lead is loaded at ≥ 95 % station load and discharge is more than 15 psi under setpoint, for 20 s |
| Stop the lag | both loaded and station load ≤ 25 % for 30 s |

The delays keep a short disturbance from starting or stopping a turbine. In MAN, `Start1` and `Start2` stay FALSE, but `Stop1`
and `Stop2` still follow `MayRun`, so a station stop always stops both units.

In AUTO, lead/lag will start a unit again after you stop it, if its start conditions still hold.

### 7.5 `Auxiliaries`, `SetpointStep`, `PanelDisplay`

- **`Auxiliaries`** runs the scrubber dump and two cooler fans. Each switches on at a high setting and off at a lower one. The
  gap stops it chattering:

  ```st
  Cmd.LV110_DumpCmd := (Yard.LT110_Scrubber >= SP.DumpOpenSP OR Cmd.LV110_DumpCmd) AND NOT (Yard.LT110_Scrubber <= SP.DumpCloseSP);
  ```

- **`SetpointStep`** moves `DischargeSP` by 10 psi a press, from 700 to 940. The top is below the 950 psig shutdown, so the
  buttons can't ask for a pressure that trips the units.
- **`PanelDisplay`** fills the lamps and readouts. The stack light adds bits: 1 green (online), 2 amber (any alarm), 4 red (ESD or
  a unit shut down). So 3 means online with an alarm.

---

## 8. Load control: `load.fb`

`LoadControl` is a composite: two controllers, a selector and a split range, run in that order.

```
 PT-102 --> pic102 (discharge) --CV--+
                                     +--> low select --> Load --> split range --> LoadSpeed
 PT-101 --> pic101 (suction)   --CV--+        |                            \--> CapacityRecycle
      ^          ^                            |
      +----------+-------- Limit <------------+
```

### 8.1 The two controllers

- **`DischargePIC`** (PIC-102) is reverse acting: pressure above setpoint lowers the load. With no unit loaded its output
  tracks 0, so the first unit loads from minimum speed.
- **`SuctionPIC`** (PIC-101) is direct acting on suction pressure. Normally suction is far above its 500 psig limit and
  the output stays high, out of the way.

Both use the `PID` function block that comes with the Structured Text compiler.

### 8.2 `LowSelect`: override without windup

```st
Load := MIN(Discharge, Suction);
Override := Suction < Discharge;
Limit := MIN(100.0, Load + SP.OverrideMargin);
```

Whichever controller asks for *less* load wins, so the suction override can protect the upstream line. The classic problem is
that the losing controller keeps integrating toward 100 % and must unwind before it can take over. `Limit` goes back to both as
their upper output limit, which keeps the loser within 10 % of the winner. The controllers run before the selector, so they use
the limit from the previous pass.

### 8.3 `SplitRange`: one load, two final elements

```
load     0 ------- CapRecycleBand (20) ------------------------- 100
speed    70 % -- flat ---+--------- rises to ----------------> 102 %
recycle  100 % - falls --+-- 0 -------------------------------------
```

Below 20 % load the units are already at minimum speed, so the recycle valves open to cut capacity. Above it, load raises speed.
`MAX(..., 0.1)` under each division means a band of 0 or 100 can't divide by zero.

---

## 9. One compressor unit: `unit.fb`

### 9.1 `CompressorUnit`: the composite

The application has two, `unit1` and `unit2`, from the same type. Inside are five blocks:

| Block | Type | Job |
|---|---|---|
| `sense` | `UnitSense` | start edge, stop request, timers |
| `seq` | `UnitSequencer` | the start and stop sequence |
| `prot` | `UnitProtection` | shutdowns, first-out, commands |
| `uic` | `AntiSurge` | the recycle valve |
| `outs` | `UnitOutputs` | speed reference, lamps, displays |

Two paths run through it:

```
 REQ  (100 ms) --> sense --> seq, then uic --> outs --> CNF
 PROT (50 ms, or an input changed) --> prot --> CMDS
                                        ^  \--> seq.TRIPPED
                     seq.CHG -----------+
```

A trip reaches the sequence at once as `TRIPPED`, and a new request reaches protection at once as `CHG`.

### 9.2 `UnitSense`

It keeps timers and edges out of the sequence chart, which then reads as plain conditions.

- `ET` is the time in the current step. The timer restarts when `Step` changes.
- `LubeHeld` and `CrankHeld` are "good for 5 s" and "held for 8 s".
- `DO_START` and `DO_STOP` set a flag that lasts for exactly one `REQ`. So a start that is refused isn't kept for later.

### 9.3 `UnitSequencer`

```
 0 STOPPED --Start--> 1 PRELUBE --lube ok 5 s--> 2 PURGE --USV open, 10 s--> 3 PRESSURIZE
   --vent shut, case = header--> 4 OPEN_DISCHARGE --UDV and DV-102 open--> 5 CRANK
   --speed >= 20 % for 8 s--> 6 IGNITE --flame--> 7 ACCELERATE --idle speed--> 8 WARMUP --20 s--> 9 LOADED_STEP
 9 --Stop--> 10 UNLOAD --at idle--> 11 COOLDOWN --20 s--> 12 RUNDOWN --speed < 5 %--> 13 POSTLUBE --20 s--> 0
 any --Trip--> 20 SHUTDOWN --stopped, 20 s, trip reset--> 0
```

Each step's transitions follow one pattern, in order of importance:

```st
PURGE TO SHUTDOWN := [Trip];
PURGE TO POSTLUBE := REQ [Stop];
PURGE TO PRESSURIZE := REQ [In.ZSO_USV AND ET >= T#10S];
PURGE TO TIMED_OUT := REQ [ET >= T#30S];
```

- **Trip** has no event, so `TRIPPED` takes it without waiting for the next `REQ`.
- **Stop** depends on how far the unit got. Before light-off (1 to 5) it goes to `POSTLUBE`; with a flame but no load (6 to 8) to
  `RUNDOWN`; loaded (9) to `UNLOAD`, a controlled stop through cooldown.
- **Every waiting start step has a time limit**, so none can hang. `TIMED_OUT` raises `SeqFault` and protection trips the unit with
  first-out 10. Ignition has 6 s, and `NO_LIGHT` gives first-out 6.

**One output table.** Every step runs a one-line algorithm that sets `Step`, then the shared `Ask`:

```st
Want.USV := (Step >= 2) AND (Step <= 11);
Want.Fuel := (Step >= 6) AND (Step <= 11);
Want.Ignitor := Step = 6;
Loaded := Step = 9;
```

All of a step's outputs are in one place, and none can be left on by a forgotten reset.

**Four states share a step number with another.** They change one output without changing what the panel shows:

| State | Step shown | Does |
|---|---|---|
| `SELF_SUSTAINING` | 7 | drops the starter at 50 % speed |
| `LOCKED_OUT` | 20 | stops the lube pump once the shaft has stopped, and waits for RESET |
| `TIMED_OUT` | the step that timed out | raises `SeqFault` |
| `NO_LIGHT` | 6 | raises `FailToLight` |

### 9.4 `UnitProtection`

The same chart as `StationProtection`. Each cause has a delay suited to its hazard:

| First-out | Cause | Condition | Delay |
|---|---|---|---|
| 1 | station ESD | `Trips.ESD` | none here |
| 2 | vibration | ≥ `VibTripSP` | 1 s |
| 3 | low lube oil | < `LubeTripSP`, and turning ≥ 10 % | 3 s |
| 4 | exhaust temperature | ≥ `T5TripSP` | 2 s |
| 5 | overspeed | ≥ `OverspeedSP` | none |
| 6 | flame failure | fired and no flame, or never lit | 1 s |
| 7, 8, 9 | scrubber, discharge pressure, discharge temperature | from the station | timed there |
| 10 | start sequence | `SeqFault` | none |

The conditions matter as much as the limits. Low lube counts only while the shaft turns, or every stopped unit would trip.

**First-out** tells the operator the *cause*. A unit that trips on vibration soon has no flame either, but the code stays 2.

**`Permit`** gives each command only without a trip, except one:

```st
Cmd.LubePumpCmd := Want.Lube;   (* never refused *)
Cmd.FuelValveCmd := Want.Fuel AND NOT Trip;
```

The bearings need oil while the shaft runs down. A station ESD needs no separate check, since it is a cause of `Trip`.

### 9.5 `AntiSurge`: the UIC

A compressor surges when flow is too low for the head it makes. The valve recycles gas so that it sees more flow.

**`OperatingPoint`** finds the distance from the surge line:

```st
psAbs := In.PT_Suction + ATM;
head := ((In.PT_Discharge + ATM) / MAX(psAbs, 1.0) - 1.0) / RMAX_1;
surgeFlow := KSL * SQRT(MAX(head, 0.001)) * psAbs / PREF;
Margin := LIMIT(-50.0, (In.FT_Flow / MAX(surgeFlow, 1.0) - 1.0) * 100.0, 200.0);
```

A margin of 0 % is on the surge line. Example: suction 600 and discharge 800 psig give a pressure ratio of 1.3254, a head of
0.4068 and a surge flow of 107.1 MMSCFD. So 117.8 MMSCFD is a margin of 10 %.

**`Recovery`** is the fast answer. If the margin of a loaded unit falls below `ASC_RecoveryMargin`, the valve goes fully open and
stays there until 3 s after it recovers. It works even with the controller in manual. An unloaded unit always has its valve open.

**`Control`** is the slow answer, a PI that holds the margin at the 10 % control line:

```st
uic(AUTO := Mode.ASC_Auto AND NOT forced, PV := LIMIT(-20.0, Margin, 40.0), SP := SP.ASC_ControlMargin,
    KP := SP.ASC_Kp, KI := SP.ASC_Ki, CV_MAN := SEL(forced, Mode.ASC_ManualPos, 100.0), CV_MIN := -5.0,
    CV_MAX := 100.0, DIRECT := FALSE, DT := DT);
Pos := MAX(MAX(uic.CV, 0.0), CapacityPos);
```

- When not in automatic, the PID follows `CV_MAN`, so changing over doesn't bump the valve.
- The clipped measurement and the −5 % minimum work around the PID's anti-windup (§13).
- The final `MAX` opens the valve to whichever is larger, anti-surge or capacity recycle. Neither can close it on the other.

### 9.6 `UnitOutputs`

```st
Out.SpeedRef := SEL(Loaded, IdleRef, LoadSpeed);
Out.ASV_CloseDemand := 100.0 - ValvePos;
```

`SEL(G, a, b)` gives `b` when `G` is TRUE: a loaded unit follows the station, any other its own idle speed. The valve is sent
how far to **close**, so a lost signal, which reads 0, opens it.

`Done` (stopped or shut down) and `Available` (stopped and not tripped) go back to the station and lead/lag.

---

## 10. The operator screen

`cuttle/hmi/index.html` is one plain file with no build step. It loads `/hmi.js`, cuttle's small screen kit.

```js
hmi.command('commands', 'Stop station', () => hmi.send('station.STOP'), () => [1, 2, 3].includes(get('station.State')));
hmi.field('load', 'DischargeSP', { label: 'Discharge setpoint', unit: 'psig', min: 700, max: 940, step: 5 });
```

- **Reading.** `get('unit1.Step')` returns a block's value and `get('PT102_Discharge')` a point's. `hmi.live(f)` runs `f` on each
  update, five times a second at most.
- **Writing.** The page can only write setpoints and send the events listed in `cuttle.yaml`. It never writes an output.
- **Buttons** are enabled only when the command makes sense. That is a convenience: the blocks check again, so a click at the
  wrong moment is refused.
- **Valves** are drawn from their limit switches, not from their commands. With neither switch made, a valve shows as moving.
- **What stays on the yard panel:** the ESD buttons, AUTO/MAN, the lead selector, gas and fire. Alarm and shutdown limits aren't
  on the screen, but they can be written from the block view.
- **Lost connections** show in a banner and in the header, and buttons are disabled while the controller is away.

---

## 11. The acceptance tests

`cuttle test cuttle` runs 39 tests in **virtual time**: a minute of sequence takes milliseconds, and timers are exact.

| File | Tests | Covers |
|---|---|---|
| `compressor_station_test.yaml` | 32 | the Nautilus project's own tests, converted |
| `events_test.yaml` | 7 | what events add, and the operator screen's commands |

**There is no plant in a test.** Each one plays the plant: it *gives* switches and pressures, and *expects* commands.

```yaml
- given: { PT100_Upstream: 700.0, PT101_Suction: 600.0, ZSO101_SV: true }
  send: [buttons.DO_START]
  expect: { station.State: 1, SV101_OpenCmd: true }
```

This step has no `advance`, so it proves the valve opens at the same instant as the command. The habits worth copying:

- **Test both sides of a timer**: at 1.9 s not yet, at 2.1 s done.
- **Test every way out**: no light-off, a step that never completes, a start refused.
- **Test the latch**: reset refused while the cause is there, then accepted.
- **Test inside the dead band**, not only at its ends.
- **`until: 25s`** runs until the expectation holds and fails if it takes longer.

---

## 12. Bench tools

| Tool | What it is |
|---|---|
| `tools/oip_mock.js` | about 50 lines that stand in for OIP's part runtime. It fails if a behavior drives a joint or lamp it didn't declare |
| `tools/oip_server.js` | a stand-in for OIP: the real `behavior.js` at 60 Hz, the panel, and a Modbus server on port 5020. Like OIP, it turns every output off after 1 s without a poll |
| `tools/test_part.js` | offline checks: scene params, rig against behavior, and five minutes of physics with no controller |
| `tools/test_hmi.mjs` | the operator screen in headless Chrome, with real clicks, on its own simulator and ports. `--full` also waits for a unit to load |

`oip_server.js` also answers on port 5021: `/state`, `/press?id=pb_station_start`, `/param?key=u1Fault&value=vibration`. It checks
the logic and the Modbus map, not how OIP draws the scene.

---

## 13. Design rules and the bugs they prevent

| Rule | Why | Where |
|---|---|---|
| **De-energize to trip**: FALSE is always the safe state | a dead controller or a cut cable gives an ESD posture | every command |
| **The anti-surge valve gets a close demand** | 0, a lost signal, means open | `UnitOutputs` |
| **Sequences ask, protection commands** | a sequence bug can't bypass a trip | `Want...` and `Permit` |
| **One writer per output** | two writers means the last one wins | one `WRITE_` block for each group of points |
| **Latch, first-out, guarded reset** | the operator sees the first cause, and can't reset a live fault | both protection blocks |
| **Trips on events, controllers on a clock** | trips are prompt, and integrals see an even time step | `PROT` and `REQ` |
| **No output jumps on a changeover** | overrides and AUTO/MAN don't bump the plant | `load.fb`, `AntiSurge` |

Three bugs found on the bench in the Nautilus original, whose fixes are kept:

1. **The PID's anti-windup parked the anti-surge valve.** It integrates only when the step keeps the output within its limits. With
   the margin at 200 % every step would have gone below 0, so the integral froze and the valve sat 8.8 % open. Now the PI sees the
   margin clipped to −20...40 %, and may go to −5 %, which counts as shut. Know how your PID handles windup; it differs by vendor.
2. **A two-sided equalizing check deadlocked the restart.** After a trip the discharge header was blocked in at 809 psig while the line
   fell to 650. The difference could never fall below 50, so the start timed out. The check now looks one way only.
3. **Divide by zero.** `CapRecycleBand` at 0 divided by zero in the split range. Both spans now have a minimum, and there is a test.

---

## 14. How to extend it

**Before you start:** `DT` on `DischargePIC`, `SuctionPIC` and `AntiSurge` is a fixed 0.1 s. If you change `scan` in `app.fb`, change
those too, or the integrals run at the wrong speed.

**Add an I/O point**

1. Add an `io(...)` line in `tools/build_project.py`, or a device helper call for a panel item.
2. For a station signal, add it to `STATION_TAGS` or `UNIT_TAGS` in `behavior.js`, and drive it.
3. Run `python3 tools/build_project.py`.
4. Add the field to a structure in `types.st`, use it in a block, and add a test.
5. Run `cuttle check cuttle`, `cuttle test cuttle` and `node tools/test_part.js`.

**Add a unit shutdown**, all in `UnitProtection` except the last two steps

1. Add a `TON` and its condition in `Detect`, and add its `.Q` to `cause`.
2. Add an `FO_` constant and a line in `Latch`, placed by priority.
3. Run `python3 tools/build_project.py`, so the panel knows the new name.
4. Add its text to `TRIP_CAUSE` in `hmi/index.html`.
5. Test both sides of its delay.

**Add an operator command**

1. Add an event input to an application-level block, and a transition that uses it.
2. List it under `events:` in `cuttle.yaml` as `instance.EVENT`.
3. Add a `hmi.command(...)` to the screen, and a test that uses `send:`.

**Add a third unit**

1. Extend the unit loops in `behavior.js`, `build_station_part.py` and `build_project.py`.
2. In `app.fb`, add `unit3`, its `READ_` and `WRITE_` blocks with `PREFIX := 'U3_'`, and its place in the chain.
3. `Station`, `LeadLag` and `PanelDisplay` have inputs for two units: add the third, and turn lead/lag into a rotation.
4. Add `U3_ASC_Auto` and `U3_ASC_ManualPos` to `tags/station.yaml`, and the unit to the screen.

**Change tuning while running** from the operator screen, or any setpoint from the block view. When you are happy with a value, copy
it into `init:` in `tags/station.yaml`.
