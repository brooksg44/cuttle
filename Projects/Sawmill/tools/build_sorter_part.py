#!/usr/bin/env python3
"""Write oip/parts/user.lumber-sorter/manifest.json: the sawmill lumber sorter (PLC-Lab Sawmill.plclabV4) as one rig.

Constants marked "behavior" must match oip/parts/user.lumber-sorter/behavior.js. Run from the project folder:
    python3 tools/build_sorter_part.py

Part-local metres, origin on the floor at the saw house's outfeed wall, +Y up, front = +Z. Boards lie across the
line (their length along Z) and move along +X:

  saw house -> cross transport (M0, lug chains) -> length scanner B0..B3 -> pre-storage (live rolls, always on)
  -> gate -> entry rail -> entry station (B4, 8 ft lane M2) -> main transport (M1, lug chains)
  -> lane entries B5 / B6 / B7 (10 / 12 / 16 ft lanes M3 / M4 / M5)

A lane carries its board lengthwise (-Z) to the lane end (B8..B11), where a kicker pushes it sideways (+X) onto
the storage rack beside the lane. Boards are a fixed pool of links, each on two prismatic joints (bx along X, bz
along Z); a board not in use is parked inside the saw house. Every link is visual only: the sorter is deterministic
and carries no physics cargo."""
import json
import os

H = 1.5708
DECK = 0.90                       # top of chains, rolls and racks; boards lie on it
BT, BW = 0.05, 0.15               # board thickness (y) and width (x)
LENGTHS_FT = [8, 10, 12, 16]
LENGTHS_M = [round(f * 0.3048, 3) for f in LENGTHS_FT]   # behavior: LEN
POOL = 12                         # behavior: POOL (boards per length)
PARK_X = -1.2                     # behavior: PARK_X (inside the saw house)
HOUSE_X0, HOUSE_X1, HOUSE_Z, HOUSE_H = -2.2, 0.3, 2.9, 2.6
X0 = 0.6                          # behavior: X0 (a new board appears here)
XC = 5.8                          # behavior: XC (end of the cross transport)
XS = 8.6                          # behavior: XS (pre-storage gate)
XB4 = 9.4                         # behavior: XB4 (entry station; the 8 ft lane)
XL = [XB4, 11.4, 13.4, 15.4]      # behavior: XL (lane centrelines)
XEND = 16.4                       # behavior: XEND (end of the main transport)
ZR = -5.6                         # behavior: ZR (board centre at a lane end)
RACK_X0, RACK_PITCH, RACK_SLOTS = 0.42, 0.17, 5   # behavior: rack slot k at XL + RACK_X0 + k * RACK_PITCH
SCAN_NORMAL = XC - 0.15           # behavior: SCAN_NORMAL
SCAN_EASY = (XS + XB4) / 2        # behavior: SCAN_EASY
LUG_PITCH = 1.0                   # behavior: LUG_PITCH
SLAT_PITCH = 0.5                  # behavior: SLAT_PITCH
CHAIN_Z = [-2.0, 0.0, 2.0]
LANE_Z0, LANE_Z1 = -2.65, -8.5    # lane roll case
BOARD_Y = DECK + BT / 2

STEEL = [0.55, 0.58, 0.62]; DARK = [0.16, 0.17, 0.19]; CHAIN = [0.1, 0.1, 0.11]; FRAME = [0.2, 0.33, 0.55]
YELLOW = [0.95, 0.75, 0.1]; HOUSE = [0.42, 0.3, 0.2]; ROOF = [0.25, 0.25, 0.28]; MOTOR = [0.15, 0.4, 0.25]
WOOD = [[0.87, 0.72, 0.48], [0.84, 0.66, 0.42], [0.8, 0.6, 0.37], [0.76, 0.55, 0.33]]
PAINT = [[0.1, 0.65, 0.2], [0.15, 0.35, 0.85], [0.95, 0.8, 0.1], [0.85, 0.15, 0.1]]   # end paint: 8 10 12 16 ft


def box(name, size, off, color, parent=None, **kw):
    l = {"name": name, "shape": {"kind": "box", "size": [round(v, 4) for v in size]},
         "offset": [round(v, 4) for v in off], "color": color, "collision": "none"}
    if parent:
        l["parent"] = parent
    l.update(kw)
    return l


def cyl(name, r, h, off, color, rot=None, parent=None, **kw):
    l = {"name": name, "shape": {"kind": "cylinder", "radius": r, "height": h}, "offset": [round(v, 4) for v in off],
         "color": color, "collision": "none", "metalness": 0.5, "roughness": 0.4}
    if rot:
        l["rotation"] = rot
    if parent:
        l["parent"] = parent
    l.update(kw)
    return l


def frame(name, off, parent=None):
    l = {"name": name, "shape": {"kind": "frame"}, "offset": [round(v, 4) for v in off]}
    if parent:
        l["parent"] = parent
    return l


def led(name, lamp, off, on, parent=None, r=0.035, rot=None):
    off_color = [round(c * 0.22, 3) for c in on]
    l = {"name": name, "shape": {"kind": "cylinder", "radius": r, "height": 0.03}, "offset": [round(v, 4) for v in off],
         "rotation": rot or [H, 0, 0], "collision": "none", "lamps": [{"name": lamp, "emissive": on, "offColor": off_color}]}
    if parent:
        l["parent"] = parent
    return l


def label(name, param, size, off, rot=None, parent=None):
    l = {"name": name, "shape": {"kind": "label", "textParam": param, "size": size}, "offset": [round(v, 4) for v in off],
         "color": [1, 1, 1], "collision": "none"}
    if rot:
        l["rotation"] = rot
    if parent:
        l["parent"] = parent
    return l


def legs(prefix, x0, x1, zs, top, step=2.0):
    out, n, x = [], 0, x0
    while x <= x1 + 1e-6:
        for j, z in enumerate(zs):
            out.append(box(f"{prefix}_leg{n}_{j}", [0.08, top, 0.08], [x, top / 2, z], FRAME))
        n += 1
        x += step
    return out


GREEN = [0.1, 1, 0.25]; AMBER = [1, 0.6, 0.05]
links, joints = [], []

# ---- saw house: a board not in use waits in here ------------------------------------------------------------
hx, hw = (HOUSE_X0 + HOUSE_X1) / 2, HOUSE_X1 - HOUSE_X0
links += [
    box("house", [hw, HOUSE_H, 2 * HOUSE_Z], [hx, HOUSE_H / 2, 0], HOUSE),
    box("house_roof", [hw + 0.3, 0.12, 2 * HOUSE_Z + 0.3], [hx, HOUSE_H + 0.06, 0], ROOF),
    box("house_slot", [0.02, 0.16, 2 * HOUSE_Z - 0.3], [HOUSE_X1 + 0.005, BOARD_Y, 0], DARK),
    label("title", "title", [2.2, 0.32], [hx, HOUSE_H - 0.45, HOUSE_Z + 0.006]),
    cyl("saw_blade", 0.7, 0.02, [hx, HOUSE_H + 0.15, HOUSE_Z - 0.4], STEEL, rot=[H, 0, 0]),
]

# ---- cross transport (M0): three lug chains ------------------------------------------------------------------
cx0, cx1 = HOUSE_X1, XC + 0.1
links += [box(f"cross_chain{j}", [cx1 - cx0, 0.06, 0.09], [(cx0 + cx1) / 2, DECK - 0.03, z], CHAIN) for j, z in enumerate(CHAIN_Z)]
links += [box(f"cross_beam{j}", [cx1 - cx0, 0.14, 0.12], [(cx0 + cx1) / 2, DECK - 0.13, z], FRAME) for j, z in enumerate(CHAIN_Z)]
links += legs("cross", cx0 + 0.6, cx1 - 0.2, CHAIN_Z, DECK - 0.2)
links.append(frame("cross_lugs", [cx0 + 0.15, DECK, 0]))
nlug = int((cx1 - cx0 - 0.3) // LUG_PITCH)
links += [box(f"cross_lug{i}_{j}", [0.04, 0.05, 0.1], [i * LUG_PITCH, 0.025, z], YELLOW, parent="cross_lugs")
          for i in range(nlug) for j, z in enumerate(CHAIN_Z)]
joints.append({"name": "crossLugs", "link": "cross_lugs", "type": "prismatic", "axis": [1, 0, 0], "min": 0, "max": LUG_PITCH})
links += [box("m0_motor", [0.35, 0.3, 0.3], [cx0 + 0.4, DECK - 0.2, HOUSE_Z + 0.05], MOTOR),
          led("m0_led", "m0", [cx0 + 0.4, DECK - 0.1, HOUSE_Z + 0.21], GREEN),
          label("m0_plate", "m0Label", [0.6, 0.14], [cx0 + 0.4, DECK - 0.27, HOUSE_Z + 0.206])]

# ---- length scanner (B0..B3): an arch with four eyes; slides to the entry rail in easy mode --------------------
links.append(frame("scanner", [SCAN_NORMAL, 0, 0]))
arch_h = DECK + 0.6
links += [box("scan_post_f", [0.1, arch_h, 0.1], [0, arch_h / 2, 2.75], YELLOW, parent="scanner"),
          box("scan_post_b", [0.1, arch_h, 0.1], [0, arch_h / 2, -2.75], YELLOW, parent="scanner"),
          box("scan_beam", [0.14, 0.14, 5.6], [0, arch_h + 0.07, 0], YELLOW, parent="scanner"),
          label("scan_plate", "scanLabel", [1.2, 0.18], [0, arch_h + 0.07, 0.071], parent="scanner")]
for k in range(4):
    z = -0.6 + 0.4 * k
    links += [box(f"scan_eye{k}", [0.08, 0.06, 0.08], [0, arch_h - 0.03, z], DARK, parent="scanner"),
              led(f"b{k}_led", f"b{k}", [0, arch_h + 0.145, z], PAINT[k], parent="scanner", rot=[0, 0, 0]),
              label(f"b{k}_plate", f"b{k}Label", [0.32, 0.12], [0.072, arch_h + 0.07, z], rot=[0, H, 0], parent="scanner")]
joints.append({"name": "scanX", "link": "scanner", "type": "prismatic", "axis": [1, 0, 0], "min": 0,
               "max": round(SCAN_EASY - SCAN_NORMAL, 3)})

# ---- pre-storage (always-on live rolls), gate and entry rail -------------------------------------------------
px0, px1 = XC + 0.1, XB4 + 0.3
links += [box(f"pre_beam{j}", [px1 - px0, 0.14, 0.12], [(px0 + px1) / 2, DECK - 0.13, z], FRAME) for j, z in enumerate(CHAIN_Z)]
links += legs("pre", px0 + 0.4, px1 - 0.2, CHAIN_Z, DECK - 0.2)
x, n = px0 + 0.12, 0
while x < px1 - 0.05:
    links.append(cyl(f"pre_roll{n}", 0.04, 5.0, [x, DECK - 0.04, 0], STEEL, rot=[H, 0, 0]))
    x += 0.25
    n += 1
links += [box("gate", [0.06, 0.2, 0.08], [XS + BW / 2 + 0.04, DECK + 0.05, 2.35], YELLOW),
          box("gate2", [0.06, 0.2, 0.08], [XS + BW / 2 + 0.04, DECK + 0.05, -2.35], YELLOW)]

# ---- main transport (M1): three lug chains from the entry station to the end --------------------------------
mx0, mx1 = XB4 - 0.3, XEND + 0.3
links += [box(f"main_chain{j}", [mx1 - mx0, 0.06, 0.09], [(mx0 + mx1) / 2, DECK - 0.03, z], CHAIN) for j, z in enumerate(CHAIN_Z)]
links += [box(f"main_beam{j}", [mx1 - mx0, 0.14, 0.12], [(mx0 + mx1) / 2, DECK - 0.13, z], FRAME) for j, z in enumerate(CHAIN_Z)]
links += legs("main", mx0 + 1.0, mx1 - 0.2, CHAIN_Z, DECK - 0.2)
links.append(frame("main_lugs", [mx0 + 0.2, DECK, 0]))
nlug = int((mx1 - mx0 - 0.4) // LUG_PITCH)
links += [box(f"main_lug{i}_{j}", [0.04, 0.05, 0.1], [i * LUG_PITCH, 0.025, z], YELLOW, parent="main_lugs")
          for i in range(nlug) for j, z in enumerate(CHAIN_Z)]
joints.append({"name": "mainLugs", "link": "main_lugs", "type": "prismatic", "axis": [1, 0, 0], "min": 0, "max": LUG_PITCH})
links += [box("m1_motor", [0.35, 0.3, 0.3], [mx1 - 0.3, DECK - 0.2, HOUSE_Z + 0.05], MOTOR),
          led("m1_led", "m1", [mx1 - 0.3, DECK - 0.1, HOUSE_Z + 0.21], GREEN),
          label("m1_plate", "m1Label", [0.6, 0.14], [mx1 - 0.3, DECK - 0.27, HOUSE_Z + 0.206]),
          box("end_bumper", [0.15, 0.4, 5.4], [mx1 + 0.1, DECK + 0.1, 0], YELLOW)]

# ---- sensors at the entry station (B4) and the lane entries (B5..B7): posts beside the chain -----------------
for k, xl in enumerate(XL):
    s = 4 + k
    links += [box(f"b{s}_post", [0.06, DECK + 0.35, 0.06], [xl, (DECK + 0.35) / 2, 2.75], DARK),
              box(f"b{s}_eye", [0.1, 0.08, 0.1], [xl, DECK + 0.1, 2.7], YELLOW),
              led(f"b{s}_led", f"b{s}", [xl, DECK + 0.37, 2.75], AMBER, rot=[0, 0, 0]),
              label(f"b{s}_plate", f"b{s}Label", [0.36, 0.14], [xl, DECK + 0.22, 2.786])]

# ---- lanes (M2..M5): roll case out to -Z, a storage rack beside each, a lane-end eye (B8..B11) ----------------
for k, xl in enumerate(XL):
    lz = (LANE_Z0 + LANE_Z1) / 2
    links += [box(f"lane{k}_rail_a", [0.06, 0.12, LANE_Z0 - LANE_Z1], [xl - 0.2, DECK - 0.1, lz], FRAME),
              box(f"lane{k}_rail_b", [0.06, 0.12, LANE_Z0 - LANE_Z1], [xl + 0.2, DECK - 0.1, lz], FRAME),
              box(f"lane{k}_belt", [0.34, 0.02, LANE_Z0 - LANE_Z1], [xl, DECK - 0.012, lz], CHAIN)]
    links += [box(f"lane{k}_leg{i}", [0.07, DECK - 0.16, 0.07], [xl + sx, (DECK - 0.16) / 2, z], FRAME)
              for i, (sx, z) in enumerate([(-0.2, LANE_Z0 - 0.3), (0.2, LANE_Z0 - 0.3), (-0.2, LANE_Z1 + 0.3), (0.2, LANE_Z1 + 0.3)])]
    links.append(frame(f"lane{k}_slats", [xl, DECK, LANE_Z0 - 0.1]))
    nsl = int((LANE_Z0 - LANE_Z1 - 0.3) // SLAT_PITCH)
    links += [box(f"lane{k}_slat{i}", [0.32, 0.008, 0.04], [0, 0.002, -i * SLAT_PITCH], [0.3, 0.3, 0.32], parent=f"lane{k}_slats")
              for i in range(nsl)]
    joints.append({"name": f"lane{k}", "link": f"lane{k}_slats", "type": "prismatic", "axis": [0, 0, -1], "min": 0, "max": SLAT_PITCH})
    # pop-up transfer rolls under the chains, between the strands
    links += [cyl(f"lane{k}_pop{i}", 0.035, 0.3, [xl, DECK - 0.04, z], STEEL, rot=[0, 0, H]) for i, z in enumerate([-1.0, 1.0])]
    # rack: three arms at deck height beside the lane, legs, an end plate
    ra0, ra1 = xl + RACK_X0 - 0.15, xl + RACK_X0 + (RACK_SLOTS - 1) * RACK_PITCH + 0.15
    for j, dz in enumerate([-1.0, 0.0, 1.0]):
        links += [box(f"rack{k}_arm{j}", [ra1 - ra0, 0.08, 0.1], [(ra0 + ra1) / 2, DECK - 0.04, ZR + dz], STEEL),
                  box(f"rack{k}_leg{j}", [0.07, DECK - 0.08, 0.07], [ra1 - 0.04, (DECK - 0.08) / 2, ZR + dz], FRAME),
                  box(f"rack{k}_stop{j}", [0.05, 0.25, 0.1], [ra1 + 0.02, DECK + 0.08, ZR + dz], YELLOW)]
    links += [box(f"lane{k}_sign", [0.9, 0.35, 0.04], [(ra0 + ra1) / 2, DECK + 0.65, LANE_Z1 - 0.7], PAINT[k]),
              box(f"lane{k}_signpost", [0.06, DECK + 0.5, 0.06], [(ra0 + ra1) / 2, (DECK + 0.5) / 2, LANE_Z1 - 0.74], DARK),
              label(f"lane{k}_plate", f"lane{k}Label", [0.85, 0.28], [(ra0 + ra1) / 2, DECK + 0.65, LANE_Z1 - 0.679])]
    # kicker at the lane end (pushes the board onto the rack); the lane's motor past the end of the roll case
    mz = LANE_Z1 - 0.35
    links += [box(f"kick{k}", [0.08, 0.14, 0.5], [xl - 0.3, DECK + 0.07, ZR], YELLOW),
              box(f"m{2 + k}_motor", [0.3, 0.26, 0.26], [xl, DECK - 0.25, mz], MOTOR),
              led(f"m{2 + k}_led", f"m{2 + k}", [xl, DECK - 0.105, mz], GREEN, rot=[0, 0, 0]),
              label(f"m{2 + k}_plate", f"m{2 + k}Label", [0.28, 0.1], [xl, DECK - 0.28, mz + 0.131])]
    s = 8 + k
    links += [box(f"b{s}_post", [0.06, DECK + 0.35, 0.06], [xl - 0.32, (DECK + 0.35) / 2, ZR - 0.9], DARK),
              box(f"b{s}_eye", [0.1, 0.08, 0.1], [xl - 0.27, DECK + 0.1, ZR - 0.9], YELLOW),
              led(f"b{s}_led", f"b{s}", [xl - 0.32, DECK + 0.37, ZR - 0.9], AMBER, rot=[0, 0, 0]),
              label(f"b{s}_plate", f"b{s}Label", [0.36, 0.14], [xl - 0.32, DECK + 0.22, ZR - 0.9 + 0.036])]

# ---- the boards: POOL per length, each on bx (along X) and bz (along Z), with both ends painted -------------
for li, (ft, L) in enumerate(zip(LENGTHS_FT, LENGTHS_M)):
    for i in range(POOL):
        n = li * POOL + i
        links += [frame(f"bx{n}", [0, BOARD_Y, 0]),
                  box(f"board{n}", [BW, BT, L], [0, 0, 0], WOOD[li], parent=f"bx{n}", roughness=0.9),
                  box(f"paint{n}", [BW + 0.004, BT + 0.004, 0.03], [0, 0, -L / 2 + 0.014], PAINT[li], parent=f"board{n}"),
                  box(f"paintb{n}", [BW + 0.004, BT + 0.004, 0.03], [0, 0, L / 2 - 0.014], PAINT[li], parent=f"board{n}")]
        joints += [{"name": f"bx{n}", "link": f"bx{n}", "type": "prismatic", "axis": [1, 0, 0], "min": -2.0, "max": 18.0},
                   {"name": f"bz{n}", "link": f"board{n}", "type": "prismatic", "axis": [0, 0, 1], "min": -7.0, "max": 1.0}]

names = set()
for l in links:
    assert l["name"] not in names, l["name"]
    assert l.get("parent") is None or l["parent"] in names, l["name"]
    names.add(l["name"])
for j in joints:
    assert j["link"] in names, j
# the 16 ft board stays hidden in the saw house; a board at a lane end lies on its rack arms
assert LENGTHS_M[-1] / 2 < HOUSE_Z and abs(PARK_X - hx) + BW / 2 < hw / 2
assert ZR - LENGTHS_M[-1] / 2 > LANE_Z1 and ZR + LENGTHS_M[-1] / 2 < LANE_Z0 - 0.4
assert XS - XC >= 5 * 0.5, "pre-storage must hold five boards between the scanner and the gate"

m = {"id": "user.lumber-sorter", "name": "Lumber Sorter (sawmill)", "category": "Equipment",
     "geometry": {"kind": "rig", "links": links, "joints": joints,
                  "bounds": {"length": round(mx1 - HOUSE_X0 + 0.4, 2), "width": round(HOUSE_Z - LANE_Z1 + 0.4, 2),
                             "top": HOUSE_H + 0.8, "centerX": round((mx1 + HOUSE_X0) / 2, 2),
                             "centerZ": round((HOUSE_Z + LANE_Z1) / 2, 2)}},
     "sdk": {"level": 15, "of": "v2:24220:1an25iuxhmt"}}
out = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "oip", "parts", "user.lumber-sorter")
os.makedirs(out, exist_ok=True)
with open(os.path.join(out, "manifest.json"), "w") as f:
    json.dump(m, f, indent=1)
    f.write("\n")
print(f"wrote manifest: {len(links)} links, {len(joints)} joints, boards {LENGTHS_M} m, "
      f"scanner {SCAN_NORMAL} / {SCAN_EASY}")
