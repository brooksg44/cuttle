#!/usr/bin/env python3
"""Write oip/scene.json, oip/project.json and oip/oip_io_map.csv for the sawmill lumber sorter.

The plant is one part, user.lumber-sorter (tools/build_sorter_part.py): saw house, cross transport M0, length
scanner B0..B3, pre-storage, entry station B4 with the 8 ft lane M2, main transport M1, the 10 / 12 / 16 ft lanes
M3..M5 with their entry eyes B5..B7, lane-end eyes B8..B11 and storage racks. In front of the saw house stands the
control panel of the PLC-Lab scene: E-stop S0 with its lamp P2 and Clear S5, Control On S1 / Off S2 with lamp P0,
Start S3 / Pause S4 with lamp P1. The PLC-Lab addresses are kept (I0.0 = %IX0.0, Q0.0 = %QX0.0).

Run from the project folder:  python3 tools/build_scene.py"""
import csv
import json
import os

HERE = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "oip")
io = []  # (address, part name, param)


def tag(addr, part, param):
    io.append((addr, part, param))
    return addr


parts = []
sorter = {"id": "sorter", "name": "Lumber sorter", "type": "part", "packageId": "user.lumber-sorter",
          "position": [0, 0, 0], "rotationY": 0, "params": {}}
p = sorter["params"]
for i, a in enumerate(["%QX0.3", "%QX0.4", "%QX0.5", "%QX0.6", "%QX0.7", "%QX1.0"]):
    p[f"m{i}Tag"] = tag(a, "Lumber sorter", f"m{i}Tag")
p["eStopTag"] = tag("%QX0.2", "Lumber sorter", "eStopTag")
for i, a in enumerate(["%IX3.0", "%IX3.1", "%IX3.2", "%IX3.3",                       # B0..B3 length scanner
                       "%IX1.0", "%IX1.1", "%IX1.2", "%IX1.3",                       # B4..B7 entries
                       "%IX1.4", "%IX1.5", "%IX1.6", "%IX1.7"]):                     # B8..B11 storage
    p[f"b{i}Tag"] = tag(a, "Lumber sorter", f"b{i}Tag")
parts.append(sorter)

# ---- control panel, in front of the cross transport, facing the default camera (+Z) ----------------------------
PX, PZ = 2.6, 4.2
FACE = PZ + 0.06
parts.append({"id": "panel", "name": "Control panel", "type": "part", "packageId": "oip.shape",
              "position": [PX, 0, PZ], "rotationY": 0, "params": {
                  "shape": "box", "length": 1.5, "width": 0.12, "height": 1.65, "sides": 20, "color": "#5b6770",
                  "solid": True}})
COLS = {"estop": -0.48, "control": 0.0, "run": 0.48}


def button(pid, name, col, y, text, color, addr, nc=False, estop=False):
    parts.append({"id": pid, "name": name, "type": "part", "packageId": "oip.push-button",
                  "position": [PX + COLS[col], y, FACE + 0.03], "rotationY": 0, "params": {
                      "emergencyStop": estop, "text": text, "buttonColor": color, "momentary": True,
                      "startPressed": False, "startStruck": False, "normallyClosed": nc, "lampSource": "press",
                      "tag": tag(addr, name, "tag"), "lampTag": ""}})


def lamp(pid, name, col, text, color, addr):
    parts.append({"id": pid, "name": name, "type": "part", "packageId": "user.pilot-light",
                  "position": [PX + COLS[col], 1.45, FACE], "rotationY": 0,
                  "params": {"text": text, "color": color, "tag": tag(addr, name, "tag")}})


lamp("p2", "P2 E-stop lamp", "estop", "E-STOP", "red", "%QX0.2")
lamp("p0", "P0 Control on lamp", "control", "CONTROL", "white", "%QX0.0")
lamp("p1", "P1 Running lamp", "run", "RUNNING", "green", "%QX0.1")
button("s5", "S5 Clear e-stop", "estop", 1.22, "CLEAR E-STOP", "#1f5fbf", "%IX0.5")
button("s0", "S0 Emergency stop", "estop", 0.98, "E-STOP", "#c62828", "%IX0.0", estop=True)
button("s1", "S1 Control on", "control", 1.22, "CONTROL ON", "#1f9d3a", "%IX0.1")
button("s2", "S2 Control off (NC)", "control", 0.98, "CONTROL OFF", "#c62828", "%IX0.2", nc=True)
button("s3", "S3 Start", "run", 1.22, "START", "#1f9d3a", "%IX0.3")
button("s4", "S4 Pause", "run", 0.98, "PAUSE", "#e0a000", "%IX0.4")

scene = {"version": 4, "units": "metric",
         "plcs": [{"name": "PLC1", "runsOn": "plc", "protocol": "serve", "connect": True}], "parts": parts}
packages = sorted({q["packageId"] for q in parts})
for pk in packages:
    for f in ("manifest.json", "behavior.js"):
        assert os.path.isfile(f"{HERE}/parts/{pk}/{f}"), f"missing parts/{pk}/{f} (run tools/build_sorter_part.py)"
project = {"version": 7, "name": "Sawmill Lumber Sorter (cuttle)",
           "packages": [f"parts/{q}" for q in packages], "scene": "scene.json"}
addrs = [a for a, _, _ in io if a != "%QX0.2"]
assert len(addrs) == len(set(addrs)), "an address is bound twice"
with open(f"{HERE}/scene.json", "w") as f:
    json.dump(scene, f, indent=2)
    f.write("\n")
with open(f"{HERE}/project.json", "w") as f:
    json.dump(project, f, indent=2)
    f.write("\n")


def modbus(a):
    kind, rest = a[1:3], a[3:]
    b, n = rest.split(".")
    return ("discrete " if kind == "IX" else "coil ") + str(int(b) * 8 + int(n))


with open(f"{HERE}/oip_io_map.csv", "w", newline="") as f:
    w = csv.writer(f)
    w.writerow(["Address", "Modbus", "Direction", "Part", "Parameter"])
    for a, part, param in sorted(io, key=lambda r: (r[0][1], [int(x) for x in r[0][3:].split(".")], r[1])):
        w.writerow([a, modbus(a), "PLC reads" if a[1] == "I" else "PLC writes", part, param])
print(f"wrote {len(parts)} parts, {len(io)} bindings, packages: {', '.join(packages)}")
