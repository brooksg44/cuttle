#!/usr/bin/env python3
"""The I/O map, in one place. Writes everything that has to agree on it:

  oip/scene.json, oip/project.json   the OIP scene: the paper machine and its control panel, wired to Modbus addresses
  oip/oip_io_map.csv                 every wired address
  cuttle/modbus_manifest.yaml        the Modbus map to OIP, or to tools/oip_server.js
  cuttle/tags/io.yaml                the I/O tags, in engineering units

Run from the project folder:  python3 tools/build_project.py

OIP addresses: %IXb.n = discrete input b*8+n, %QXb.n = coil b*8+n, %IWn = input register n, %QWn = holding register n.
Analogs travel as INT with a fixed scale; the driver's scale: turns them into REAL engineering units."""
import csv
import json
import os
import re

ROOT = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..")
CUTTLE = os.path.join(ROOT, "cuttle")
OIP_HOST, OIP_PORT = "127.0.0.1", 5020    # OIP runs on this computer
_mm = os.path.join(CUTTLE, "modbus_manifest.yaml")
if os.path.exists(_mm):                     # a host edited there survives a rebuild
    _h = re.search(r"id: oip, host: ([^,\s]+)", open(_mm).read())
    if _h:
        OIP_HOST = _h.group(1)

IO, DEVICES = [], []


def io(tag, addr, typ, desc, owner, scale=None, unit=""):
    IO.append(dict(tag=tag, addr=addr, type=typ, scale=scale, unit=unit, desc=desc, owner=owner))


def m(param):
    return ("machine", param)


# ---- commands to the machine --------------------------------------------------------------------------------
io("M401_DriveRunCmd", "%QX0.0", "BOOL", "M-401 machine drive: run", m("driveCmd"))
io("P101_StockPumpCmd", "%QX0.1", "BOOL", "P-101 thick stock pump: run", m("pumpCmd"))
io("XV301_SteamOpenCmd", "%QX0.2", "BOOL", "XV-301 steam block valve: open (fails closed)", m("steamCmd"))
io("ThreadCmd", "%QX0.3", "BOOL", "tail threader: thread the web", m("threadCmd"))
io("Sim_BreakCmd", "%QX0.4", "BOOL", "training: part the web", m("breakCmd"))
io("Sim_LineUpCmd", "%QX0.5", "BOOL", "training: put the machine on the design line-up", m("lineUpCmd"))
io("NCV101_Cmd", "%QW0", "REAL", "NCV-101 thick stock valve demand", m("stockValve"), 0.01, "%")
io("SCV301_Cmd", "%QW1", "REAL", "SCV-301 steam valve demand", m("steamValve"), 0.01, "%")
io("SC401_SpeedRef", "%QW2", "REAL", "SC-401 machine speed reference", m("speedRef"), 0.1, "m/min")
io("QT401_ScanPeriod", "%QW3", "REAL", "QT-401 scanner: time for one pass of the head", m("scanPeriod"), 0.1, "s")
io("Sim_Speed", "%QW4", "INT", "simulation speed, times real time", m("timeScale"))
io("Sim_NoisePct", "%QW5", "INT", "gauge noise, % of the part's repeatability", m("noisePct"), None, "%")
io("Sim_dConsistency", "%QW6", "REAL", "disturbance: stock consistency change", m("dConsistency"), 0.001, "%")
io("Sim_dDryness", "%QW7", "REAL", "disturbance: press dryness change", m("dDryness"), 0.01, "points")
io("Sim_dHeader", "%QW8", "REAL", "disturbance: steam header change", m("dHeader"), 0.1, "kPa")
io("Sim_dHood", "%QW9", "REAL", "disturbance: hood humidity change", m("dHood"), 0.1, "g/kg")
# ---- signals from the machine -------------------------------------------------------------------------------
io("M401_Running", "%IX0.0", "BOOL", "M-401 drive running", m("driveRunning"))
io("P101_Running", "%IX0.1", "BOOL", "P-101 stock pump running", m("pumpRunning"))
io("ZSO301_SteamOpen", "%IX0.2", "BOOL", "XV-301 open limit", m("steamOpen"))
io("XS402_SheetAtReel", "%IX0.3", "BOOL", "XS-402 web detector at the dry end (TRUE = sheet)", m("sheetAtReel"))
io("ZS403_Threaded", "%IX0.4", "BOOL", "ZS-403 web threaded full width", m("threaded"))
# the pass counter and the two values it announces are neighbours, so one Modbus read carries all three
io("QT401_ScanCount", "%IW0", "INT", "QT-401 passes posted", m("scanCount"))
io("QT401_BasisWeight", "%IW1", "REAL", "QT-401 basis weight, average of the last pass", m("bwPosted"), 0.01, "g/m2")
io("QT401_Moisture", "%IW2", "REAL", "QT-401 moisture, average of the last pass", m("moistPosted"), 0.001, "%")
io("PT301_Dryer", "%IW3", "REAL", "PT-301 main dryer group steam pressure", m("pt301"), 0.1, "kPa")
io("PT300_Header", "%IW4", "REAL", "PT-300 mill steam header pressure", m("ptHeader"), 0.1, "kPa")
io("ST401_Speed", "%IW5", "REAL", "ST-401 machine speed", m("speed"), 0.1, "m/min")
io("ZT101_Stock", "%IW6", "REAL", "ZT-101 thick stock valve position", m("stockPos"), 0.01, "%")
io("ZT301_Steam", "%IW7", "REAL", "ZT-301 steam valve position", m("steamPos"), 0.01, "%")
io("ZT403_ThreadPct", "%IW8", "REAL", "threaded width of the web", m("threadPct"), 0.1, "%")
io("FT301_Steam", "%IW9", "REAL", "FT-301 steam condensed in the dryers", m("steamFlow"), 0.1, "kg/min")
io("TT311_Shell1", "%IW10", "REAL", "TT-311 dryer group 1 shell temperature", m("shell1"), 0.1, "C")
io("TT312_Shell2", "%IW11", "REAL", "TT-312 dryer group 2 shell temperature", m("shell2"), 0.1, "C")
io("TT313_Shell3", "%IW12", "REAL", "TT-313 dryer group 3 shell temperature", m("shell3"), 0.1, "C")
io("ZT401_Head", "%IW13", "REAL", "ZT-401 scanner head position across the sheet", m("headPos"), 0.1, "%")
io("True_BasisWeight", "%IW20", "REAL", "SIMULATION ONLY: basis weight at the frame right now; never used for control", m("trueBw"), 0.01, "g/m2")
io("True_Moisture", "%IW21", "REAL", "SIMULATION ONLY: moisture at the frame right now; never used for control", m("trueMoist"), 0.001, "%")
io("True_DryWeight", "%IW22", "REAL", "SIMULATION ONLY: dry fiber weight at the frame right now; never used for control", m("trueDry"), 0.01, "g/m2")

# ---- the control panel ---------------------------------------------------------------------------------------
PANEL_X, PANEL_Z = -6.0, 5.2
FACE = PANEL_Z + 0.075
X0, DX = PANEL_X - 0.7, 0.155


def dev(id, pkg, name, x, y, params, z_off=0.0):
    DEVICES.append(dict(id=id, pkg=pkg, name=name, pos=[round(x, 3), round(y, 3), round(FACE + z_off, 3)], params=params))


def button(id, text, color, col, row, tag, addr, desc, nc=False, estop=False):
    dev(id, "oip.push-button", desc, X0 + col * DX, [1.27, 1.12, 0.97][row],
        {"emergencyStop": estop, "text": text, "buttonColor": color, "momentary": True, "startPressed": False, "startStruck": False,
         "normallyClosed": nc, "lampSource": "press", "tag": addr, "lampTag": ""}, 0.03)
    io(tag, addr, "BOOL", desc, ("dev", id, "tag"))


def pilot(col, text, color, tag, addr, desc):
    id = "l_" + tag.lower()
    dev(id, "user.pilot-light", desc, X0 + col * DX, 1.42, {"text": text, "color": color, "tag": addr})
    io(tag, addr, "BOOL", desc, ("dev", id, "tag"))


def display(col, row, text, tag, addr, desc, decimals, scale, unit):
    id = "d_" + tag.lower()
    dev(id, "user.process-display", desc, X0 + col * DX, [1.72, 1.58][row], {"text": text, "decimals": decimals, "scale": scale, "tag": addr})
    io(tag, addr, "REAL", desc, ("dev", id, "tag"), scale, unit)


def chart_steps():
    """step number -> name from MachineSequence's states, so the panel can't disagree with the chart: the algorithm of a
    state sets Step to its number"""
    src = open(os.path.join(CUTTLE, "machine.fb")).read()
    src = src[src.index("FUNCTION_BLOCK MachineSequence"):]
    src = src[:src.index("END_FUNCTION_BLOCK")]
    num = dict(re.findall(r"ALGORITHM (\w+) IN ST: Step := (\d+);", src))
    ec = src[src.index("EC_STATES"):src.index("END_STATES")]
    return ";".join(f"{num[a]}={s.replace('_', ' ')}" for s, a in re.findall(r"(\w+) : (\w+)", ec))


for i, (text, tag, desc, dec, sc, unit) in enumerate([
        ("WEIGHT SP", "D_WeightSP", "panel display: basis weight setpoint", 1, 0.1, "g/m2"),
        ("WEIGHT GAUGE", "D_Weight", "panel display: posted basis weight", 1, 0.1, "g/m2"),
        ("MOIST SP %", "D_MoistSP", "panel display: moisture setpoint", 2, 0.01, "%"),
        ("MOIST GAUGE", "D_Moist", "panel display: posted moisture", 2, 0.01, "%"),
        ("OFF SPEC t", "D_OffSpec", "panel display: off-specification paper since the last reset", 2, 0.01, "t")]):
    display(i * 1.0, 0, text, tag, f"%QW{20 + i}", desc, dec, sc, unit)
for i, (text, tag, desc, dec, sc, unit) in enumerate([
        ("STOCK %", "D_Stock", "panel display: thick stock valve demand", 1, 0.1, "%"),
        ("DRYER SP kPa", "D_PressSP", "panel display: dryer pressure setpoint", 0, 1.0, "kPa"),
        ("DRYER kPa", "D_Press", "panel display: dryer pressure", 0, 1.0, "kPa"),
        ("SPEED m/min", "D_Speed", "panel display: machine speed", 0, 1.0, "m/min"),
        ("TONNES/H", "D_Production", "panel display: production rate", 1, 0.1, "t/h")]):
    display(i, 1, text, tag, f"%QW{25 + i}", desc, dec, sc, unit)
# the step name, big enough to read, to the right of the numbers
dev("d_step", "user.step-display", "panel display: sequence step name", X0 + 6.8 * DX, 1.74, {"states": chart_steps(), "tag": "%QW30"})
io("D_Step", "%QW30", "INT", "panel display: sequence step number", ("dev", "d_step", "tag"))
for i, (text, color, tag, desc) in enumerate([
        ("RUNNING", "green", "L_Running", "lamp: machine making paper"),
        ("BREAK", "red", "L_Break", "lamp: sheet break"),
        ("LOOPS AUTO", "blue", "L_QcsAuto", "lamp: quality loops in automatic"),
        ("DECOUPLED", "blue", "L_Decoupled", "lamp: decoupler in service"),
        ("WT OFF SPEC", "yellow", "L_WeightOff", "lamp: posted basis weight outside its tolerance"),
        ("MO OFF SPEC", "yellow", "L_MoistOff", "lamp: posted moisture outside its tolerance"),
        ("STEAM LIMIT", "yellow", "L_SteamLimit", "lamp: steam valve near fully open"),
        ("TRIP", "red", "L_Trip", "lamp: machine tripped, press RESET")]):
    pilot(i, text, color, tag, f"%QX4.{i}", desc)
button("pb_start", "START", "#1f9d3a", 0, 0, "PB_Start", "%IX4.0", "START pushbutton: start and thread the machine")
button("pb_stop", "STOP", "#cc2222", 1, 0, "PB_Stop_NC", "%IX4.1", "STOP pushbutton (normally closed: FALSE while pressed)", nc=True)
button("pb_thread", "THREAD", "#1f9d3a", 2, 0, "PB_Thread", "%IX4.2", "THREAD pushbutton: thread the web after a break")
button("pb_reset", "RESET", "#2255cc", 3, 0, "PB_Reset", "%IX4.3", "RESET pushbutton: clear a trip and the off-spec total")
button("pb_auto", "AUTO/MAN", "#2255cc", 4, 0, "PB_QcsAuto", "%IX4.4", "quality loops AUTO/MAN pushbutton (each press changes over)")
button("pb_decouple", "DECOUPLE", "#2255cc", 5, 0, "PB_Decouple", "%IX4.5", "decoupler ON/OFF pushbutton (each press changes over)")
button("pb_wt_up", "WT +1", "#e8e8e8", 0, 1, "PB_WeightUp", "%IX5.0", "basis weight setpoint +1 g/m2")
button("pb_wt_dn", "WT -1", "#e8e8e8", 1, 1, "PB_WeightDown", "%IX5.1", "basis weight setpoint -1 g/m2")
button("pb_mo_up", "MO +0.1", "#e8e8e8", 2, 1, "PB_MoistUp", "%IX5.2", "moisture setpoint +0.1 %")
button("pb_mo_dn", "MO -0.1", "#e8e8e8", 3, 1, "PB_MoistDown", "%IX5.3", "moisture setpoint -0.1 %")
button("pb_lineup", "LINE-UP", "#e3b20f", 4, 1, "PB_LineUp", "%IX5.4", "training: jump to the design line-up, making paper")
button("pb_break", "BREAK WEB", "#e3b20f", 5, 1, "PB_Break", "%IX5.5", "training: part the web")
button("pb_speed", "SIM SPEED", "#e3b20f", 6, 1, "PB_SimSpeed", "%IX5.6", "training: simulation speed, 1x then 5x then 10x")
button("estop", "E-STOP", "#b3140f", 7, 0, "PB_EStop_NC", "%IX4.6", "machine emergency stop (TRUE while released)", estop=True)
DEVICES.append(dict(id="stack", pkg="oip.stack-light", name="stack light (green making paper, amber alarm, red break or trip)",
                    pos=[PANEL_X + 0.75, 1.9, PANEL_Z], params={"segments": 3, "value": 0, "tag": "%QW31"}))
io("StackLight", "%QW31", "INT", "stack light bitmask: 1 green making paper, 2 amber alarm, 4 red break or trip", ("dev", "stack", "tag"))

# ---- the scene -------------------------------------------------------------------------------------------------
mp = {r["owner"][1]: r["addr"] for r in IO if r["owner"][0] == "machine"}
parts = [
    {"id": "machine", "name": "Paper machine PM-1", "type": "part", "packageId": "user.paper-machine", "position": [0, 0, 0], "rotationY": 0, "params": mp},
    {"id": "panel", "name": "Machine control panel", "type": "part", "packageId": "oip.shape", "position": [PANEL_X, 0, PANEL_Z], "rotationY": 0,
     "params": {"shape": "box", "length": 1.75, "width": 0.15, "height": 1.9, "sides": 20, "color": "#4f5b66", "solid": True}}]
for d in DEVICES:
    parts.append({"id": d["id"], "name": d["name"], "type": "part", "packageId": d["pkg"], "position": d["pos"], "rotationY": 0, "params": d["params"]})
json.dump({"version": 4, "units": "metric", "plcs": [{"name": "PLC1", "runsOn": "plc", "protocol": "serve", "connect": True}], "parts": parts},
          open(os.path.join(ROOT, "oip", "scene.json"), "w"), indent=1)
json.dump({"version": 7, "name": "Paper Machine (Nautilus)",
           "packages": ["parts/" + p for p in ("user.paper-machine", "oip.shape", "oip.push-button", "oip.stack-light", "user.pilot-light",
                                               "user.process-display", "user.step-display")], "scene": "scene.json"},
          open(os.path.join(ROOT, "oip", "project.json"), "w"), indent=2)


# ---- check the map ----------------------------------------------------------------------------------------------
def modbus(addr):
    g = re.fullmatch(r"%([IQ])([XW])(\d+)(?:\.([0-7]))?", addr)
    assert g, addr
    io_, kind, a, bit = g.groups()
    if kind == "X":
        assert bit is not None, addr
        return ("discrete" if io_ == "I" else "coil"), int(a) * 8 + int(bit)
    return ("input" if io_ == "I" else "holding"), int(a)


seen = {}
for r in IO:
    key = modbus(r["addr"])
    assert key not in seen, f"{r['addr']} used by {seen[key]} and {r['tag']}"
    seen[key] = r["tag"]
    assert (key[0] in ("coil", "discrete")) == (r["type"] == "BOOL"), r["tag"]
assert len({r["tag"] for r in IO}) == len(IO), "duplicate tag"

# ---- cuttle ------------------------------------------------------------------------------------------------------
order = {"discrete": 0, "input": 1, "coil": 2, "holding": 3}
rows = sorted(IO, key=lambda r: (order[modbus(r["addr"])[0]], modbus(r["addr"])[1]))
GEN = "# GENERATED by tools/build_project.py from its I/O map. Edit the map there, not this file."


def manifest(host, note):
    out = [GEN, note, "# %IXb.n = discrete b*8+n, %QXb.n = coil b*8+n, %IWn = input register n, %QWn = holding register n.", "sources:",
           f"  - {{ id: oip, host: {host}, port: {OIP_PORT}, unitid: 1, wordorder: little, timeout: 200ms, retrymin: 100ms, retrymax: 1s }}", "tags:"]
    for r in rows:
        table, a = modbus(r["addr"])
        sc = f", scale: {r['scale']}" if r["scale"] is not None else ""
        w = ", writable: true, writeonly: true, rewrite: 100ms" if table in ("coil", "holding") else ""
        out.append(f"  - {{ name: {r['tag']}, source: oip, table: {table}, address: {a}, format: {'bool' if r['type'] == 'BOOL' else 'int16'}{sc}{w} }}   # {r['addr']}")
    return "\n".join(out) + "\n"


open(_mm, "w").write(manifest(OIP_HOST, "# OIP is the Modbus TCP server (Simulation > PLC Controllers, PLC1, port 5020). host: is the computer running OIP."))
tl = [GEN, "# Every Modbus-bound tag. Analogs are REAL in engineering units."]
for r in rows:
    table, _ = modbus(r["addr"])
    init = {"BOOL": "false", "INT": "0", "REAL": "0.0"}[r["type"]]
    if r["tag"].endswith("_NC"):
        init = "true"      # at rest a normally-closed contact reads TRUE
    unit = f', unit: "{r["unit"]}"' if r["unit"] else ""
    tl.append(f'- {{ name: {r["tag"]}, role: {"input" if table in ("discrete", "input") else "output"}, type: {r["type"]}, init: {init}{unit}, desc: "{r["addr"]} {r["desc"]}" }}')
open(os.path.join(CUTTLE, "tags", "io.yaml"), "w").write("\n".join(tl) + "\n")
with open(os.path.join(ROOT, "oip", "oip_io_map.csv"), "w", newline="") as f:
    w = csv.writer(f)
    w.writerow(["address", "modbus table", "modbus address", "direction", "nautilus tag", "type", "scale", "unit", "part", "parameter", "description"])
    for r in rows:
        table, a = modbus(r["addr"])
        part, param = r["owner"] if len(r["owner"]) == 2 else r["owner"][1:]
        w.writerow([r["addr"], table, a, "PLC reads" if table in ("discrete", "input") else "PLC writes", r["tag"], r["type"], r["scale"] or "", r["unit"], part, param, r["desc"]])
print(f"wrote scene ({len(parts)} parts) and {len(IO)} I/O tags; OIP at {OIP_HOST}:{OIP_PORT}")
