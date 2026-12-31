# Compressor Station 410: Open Industry Project + cuttle

A two-unit natural gas compressor station on a transmission mainline, simulated in **Open Industry Project
(OIP)** and controlled over Modbus TCP by **IEC 61499** function blocks running in cuttle. It is a migration of
the Nautilus (IEC 61131-3) project of the same name; the process, the I/O map, the setpoints and the panel are
unchanged.

| File | What it does | Was, in Nautilus |
|---|---|---|
| `cuttle/app.fb` | the application: which block is wired to which | `nautilus.yaml` tasks and global tags |
| `cuttle/station.fb` | buttons, station states, ESD with first-out, lead/lag, scrubber and coolers, panel | `sequence.st`, `protection.ld`, `panel.st` |
| `cuttle/load.fb` | PIC-102 with the PIC-101 suction override (low select), split range | `control.fbd` |
| `cuttle/unit.fb` | one compressor unit, used twice: start/stop sequence, shutdowns with first-out, anti-surge | `lib/unit_sequencer.st`, `lib/unit_protection.ld`, `lib/antisurge.fbd` |
| `cuttle/types.st` | the structures that travel on the connections | |
| `cuttle/hmi/index.html` | the operator screen | |
| `cuttle/tags/station.yaml` | the setpoints | the same file |

**What is different.** The sequences are execution control charts you can open and edit as diagrams in VS Code
(*cuttle: Open Visual Editor*). A trip is an event: the protection blocks run when a trip input changes, not on the
next scan. The Nautilus project had only the yard panel; this one also has an operator screen.

**The operator screen**, at <http://127.0.0.1:8081/hmi/>, has a live drawing of the station, trends, active alarms with
their first-out cause, both units with their start and stop buttons, the pressure setpoints and the loop tuning. Three
things stay on the yard panel: the ESD buttons, the AUTO/MAN and lead selectors, and the gas and fire inputs. Alarm and
shutdown limits are not on the screen; they are in `cuttle/tags/station.yaml` and the block view. In AUTO, lead/lag may
start again a unit you stop, as it does after the unit's own STOP button.

**[Detailed_Code_Explanation.md](Detailed_Code_Explanation.md)** walks through all of the code: the process model, the tools, every
function block, the operator screen and the tests, with the reasoning behind them.

The process follows `~/Resume/Gas_Pipeline_Control_Processes.md` (sections 2 and 10). The section numbers
cited in the block comments point there.

## The station

```text
 UPSTREAM                                                                  DOWNSTREAM
 MAINLINE ===PT-100===+========[ BV-103 bypass, check valve ]=======+===PT-103===> MAINLINE
                      |                                             |
                 [ SV-101 ]                                    [ DV-102 ]
                      |                                             |
             [ V-110 scrubber ]--[ LV-110 ]--> liquid drain   [ E-301 aftercooler ]  TT-105
                      |                                             |   (fans 1 and 2)
                      |  PT-101                                     |  PT-102
               SUCTION HEADER                               DISCHARGE HEADER
                      |                                             |
                      |                                             +--[ PSV-105 ]--> relief
                      |                                             |
                      +--[ USV ]--+--( C-1 / GT-1 )--+--[ UDV ]-----+
                      |           |                  |              |
                      |           +---[ ASV-1 ]<-----+              |
                      |                                             |
                      +--[ USV ]--+--( C-2 / GT-2 )--+--[ UDV ]-----+
                      |           |                  |
                      |           +---[ ASV-2 ]<-----+
                      |
                      +--[ BDV-104 ]--> blowdown stack   (vents both headers on ESD)
```

Gas normally takes the bypass (BV-103). When the station is online the bypass closes, so gas goes SV-101 ->
scrubber -> suction header -> the units -> discharge header -> aftercooler -> DV-102 and back to the mainline.
Each unit's anti-surge valve (ASV) recycles gas from its compressor's discharge back to its suction.

- Each unit is a gas turbine driving a centrifugal compressor. Each has a lube oil pump, starter, fuel valve,
  ignitor and flame detector, a case vent, suction and discharge valves, and an anti-surge recycle valve.
- Fail-safe outputs (de-energize to trip):
  - Fail closed: SV-101, DV-102 and fuel.
  - Fail open: BV-103, BDV-104, the unit case vents and the anti-surge valves. The ASV is commanded as a
    *close demand*, so a lost signal opens it.
- If cuttle stops, OIP de-energizes every output within 1 s. The station then takes its ESD posture on its
  own: units off, gas through the bypass, yard blown down.
- In the 3D scene, gas flow shows as markers moving along the pipes. Plumes show at the blowdown stack, PSV,
  vents and turbine exhausts. Valve stems stroke, with open/closed lamps on each valve. Shafts, fans and the
  scrubber float move. Gauges are on posts in the yard. Every valve and machine carries a name label: the
  drive-train labels (compressor, coupling, gas producer, combustor/ignitor, power turbine) sit on the right side
  of each unit with leader bars, so the exhaust stack doesn't hide them from the front.

## Quick start

1. **OIP:** open the `oip/` folder (its `project.json`) in the OIP desktop app. In Simulation > PLC
   Controllers, PLC1 is the Modbus TCP server on port **5020**, unit 1. Press Play.
2. **cuttle:**
   ```
   cd cuttle
   cuttle check .    # 0 errors
   cuttle test .     # 39 acceptance tests in virtual time
   cuttle run .      # operator screen on http://127.0.0.1:8081/hmi/, the blocks running on http://127.0.0.1:8081
   ```
   If OIP runs on another computer, change `host:` in `modbus_manifest.yaml` (better: in the map in
   `tools/build_project.py`, then rebuild).
3. **On the panel** (in front of the yard):
   - Press **STN START**. With **AUTO** selected (the default), the lead unit starts by itself.
   - In **MAN**, press **U1 START** or **U2 START**.

**No OIP to hand?** `node tools/oip_server.js --log 10` runs the same station behavior and panel on port
5020, and `cuttle run .` controls it. Operate the panel over HTTP:
- `curl 127.0.0.1:5021/press?id=pb_station_start`
- `curl 127.0.0.1:5021/param?key=demand&value=30`
- `curl 127.0.0.1:5021/state`

Device ids are in `oip/scene.json`.

## What you'll see

1. **Station start:** SV-101 opens and the yard pressurizes from the upstream line (STATION display shows 1,
   then 2; the amber readout under it names the state: PRESSURIZING, READY).
2. **Unit start** (U1 STEP display; the amber readout under it names the step, e.g. `OPEN_DISCHARGE`):
   - 1 prelube, 2 purge, 3 pressurize the case, 4 open discharge.
   - DV-102 opens once the discharge header is no more than 50 psi below the line.
   - 5 crank (starter spins), 6 ignite (exhaust plume and flame lamp).
   - 7 accelerate, 8 warm up at idle.
   - 9 **loaded**: the station goes ONLINE (green), the bypass closes, and the ASV closes from 100%.
3. **Load control:** PIC-102 raises speed until discharge reaches the 850 psig setpoint (SP +10 / SP −10
   buttons). The default `swing` demand cycles the downstream draw 40 → 115 MMSCFD over 8 minutes.
4. **Lead/lag:**
   - Lead at full load and discharge still 15 psi short for 20 s: the lag unit starts.
   - Both units at low load for 30 s: the lag unit unloads, cools down 20 s, runs down, postlubes and stops.
5. **Anti-surge:** as demand falls, each unit's margin drops toward the 10% control line. The UIC opens the
   recycle valve and holds it there (U1 MARGIN display, RECYCLE lamp). Below 20% station load the split range
   opens the recycle valves for capacity too.

## Demos

| Try | How | Expect |
|---|---|---|
| **ESD** | press **ESD 1** (panel) or **ESD 2** (yard gate post) | SV/DV close, bypass and BDV-104 open, the yard blows down through the stack, both units shut down; first-out 1 or 2; red stack light. Release, then RESET |
| **Gas / fire** | turn the GAS selector (2 s confirm) or FIRE | ESD with first-out 3 or 4 |
| **Vibration trip** | station part param `u1Fault` = `vibration` | amber alarm at 2.5 mils, shutdown at 4.0, U1 1ST OUT = 2. Set the fault back to `none`, RESET |
| **Other unit faults** | `lube`, `exhaust`, `flameout`, `failToLight` | first-outs 3, 4, 6, 6 |
| **Liquid slug** | `slug` = `yes` | scrubber fills, LV-110 dumps at 60%; if it can't keep up, LSHH shuts both units down (first-out 7) |
| **Hot day, fan failure** | `fanFail` = `yes`, `ambientF` = 105 | TAH-105 at 125°F, TSH at 135°F (first-out 9) |
| **Demand step** | `demandMode` = `fixed`, `demand` 90 → 20 | PIC-102 unloads, the ASVs and the capacity recycle open, the lag unit stops |
| **Surge recovery** | at low demand, dashboard: `U1_ASC_Auto` = false, `CapRecycleBand` = 0 | with the PI off the margin falls to the surge line. The recovery response still steps the valve fully open for 3 s, so it cycles around the line. Set `ASC_RecoveryMargin` = −100 to remove that too and see the unit surge (vibration, surge lamp) |
| **Suction override** | lower `upstreamPsig` to 560 | PIC-101 takes the load (`SuctionOverride`) to keep suction above 500 psig |

Step-by-step recipes for surge and for every first-out code are in
[Surge_and_First_Out_Guide.md](Surge_and_First_Out_Guide.md).

## Panel and I/O

The complete map is in `oip/oip_io_map.csv`: 125 points, with point name, OIP address, Modbus table and
offset, scaling and description. It is generated, together with `oip/scene.json`,
`cuttle/modbus_manifest.yaml` and `cuttle/tags/io.yaml`, by **`tools/build_project.py`**, the one place
the map is edited.

| OIP address | Modbus | Contents |
|---|---|---|
| `%IX0.0–1.0` | discrete 0–8 | station valve limits, LSHH-110, PSV lifting |
| `%IX2.x` / `%IX3.x` | discrete 16–21 / 24–29 | unit 1 / 2 valve limits, vent closed, flame |
| `%IX4.0–6.3` | discrete 32–51 | panel: STN START, STN STOP (NC), ESD 1/2 (NC), RESET, SP±, GAS, FIRE, LEAD, AUTO, unit START/STOP (NC) |
| `%IW0–7` | input 0–7 | PT-100…103, FT-104, TT-105, LT-110, FT-106 (×10) |
| `%IW10–18` / `%IW20–28` | input | unit speed, flow, Ps, Pd, Td, vibration (×100), lube, T5 (×1), ASV position |
| `%QX0.0–0.6` | coil 0–6 | SV open, DV open, BV close, BDV hold closed, LV dump, fans 1 and 2 |
| `%QX1.x` / `%QX2.x` | coil 8–14 / 16–22 | unit lube, USV, UDV, vent hold closed, starter, fuel, ignitor |
| `%QX4.x–6.x` | coil 32–52 | panel lamps |
| `%QW0–3` | holding 0–3 | unit speed refs, ASV close demands (×10) |
| `%QW10–34`, `%QW40` | holding | panel displays, stack light |

## Files

```
README.md                    this file
Detailed_Code_Explanation.md how every file works, and the design rules behind it
oip/                         the OIP project: project.json, scene.json, parts/ (the station part and the panel parts)
  parts/user.compressor-station/behavior.js   the process model: pressures, flows, compressor map, turbines, faults
  oip_io_map.csv
cuttle/                      the control: cuttle.yaml, *.fb, types.st, tags/, tests
tools/
  build_project.py           the I/O map → scene, Modbus manifest, I/O tags, CSV
  build_station_part.py      the station's 3D rig → parts/user.compressor-station/manifest.json
  oip_server.js              bench stand-in for OIP (Modbus TCP + HTTP) running the real behavior.js
  oip_mock.js                the part runtime the two scripts above use
  test_hmi.mjs               the operator screen in headless Chrome, on its own simulator and ports (--full loads a unit)
  test_part.js               offline checks: scene params, rig vs behavior, open-loop physics
```

## What has been verified, and what hasn't

- `cuttle check`: 0 errors. `cuttle test`: 39/39. 32 of them are the Nautilus project's own tests, converted; the
  rest cover what events add and the operator screen's commands.
- **Side by side with the Nautilus original**, each controlling its own copy of `tools/oip_server.js` (the real
  `behavior.js` over real Modbus TCP) through the same 150 s: station start, unit 1 to loaded, a manual start of
  unit 2, two setpoint steps, a unit 2 stop, an ESD and a reset. Every output went through the same states in the
  same order, except that the original's stack light showed another state for a moment as the ESD hit. Times differ
  by up to 1.3 s over the run, and analog values by what that shift explains.
- `tools/build_project.py` still writes the same scene, Modbus manifest, I/O tags and CSV as the original.
- **On the bench since the migration**, with `tools/oip_server.js`: the surge recipes and every unit first-out code in
  [Surge_and_First_Out_Guide.md](Surge_and_First_Out_Guide.md), each with a RESET, and the restart after it.
- Not repeated on the bench since the migration: the automatic lag start on high load and the lag stop on low load. The
  acceptance tests don't cover these two either.
- **Not verified in the OIP desktop app itself.** The 3D layout, the panel's look and reach, and the OIP
  app's own Modbus server are untested. Open it once, check the scene renders and that PLC1 shows connected,
  and adjust positions in `tools/build_project.py` / `build_station_part.py` if anything overlaps.
- Two things found and fixed on the bench, before the migration, and kept:
  - **The PID builtin's anti-windup.** It integrates only when the step keeps the output inside its limits, so
    with a large error it parked the ASV at 9% open. The anti-surge PI now sees the margin clipped to −20…40%
    and may run to −5% (read as shut).
  - **The DV-102 permissive.** It was two-sided, so it deadlocked when the discharge header was blocked in
    above the line after a stop. It now only stops the line from rushing back into a header that is below it.
