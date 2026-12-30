#!/usr/bin/env python3
"""Write oip/parts/user.paper-machine/manifest.json, the rig for the paper machine.

Run from the project folder:  python3 tools/build_machine_part.py

Part-local metres, origin on the floor under the dryers, +Y up, front = +Z (toward the control panel). Paper runs
toward +X: stock chest, P-101, NCV-101, headbox, wire, press, sixteen dryer cylinders in three steam groups under a
glass hood, the QT-401 scanner frame, the reel. The steam header and SCV-301 are above the hood.

Constants marked "behavior" must match oip/parts/user.paper-machine/behavior.js. tools/test_part.js checks that every
joint and lamp the behavior drives exists here."""
import json
import os

H = 1.5708
# ---- shared with behavior.js -------------------------------------------------------------------------------------
HEAD_SPAN, VALVE_STROKE, WEB_DROP, PLUME_RISE = 3.0, 0.12, 4.0, 2.0      # behavior
RUN = dict(wire=5.6, press=3.0, dryA=3.3, dryB=6.7, dryC=3.3, reel=3.2)  # behavior STRIPE_RUNS
# ---- layout ------------------------------------------------------------------------------------------------------
X_WIRE = -12.2
X_PRESS = X_WIRE + RUN["wire"]
X_DRY = X_PRESS + RUN["press"]
X_DRYB = X_DRY + RUN["dryA"]
X_DRYC = X_DRYB + RUN["dryB"]
X_REEL = X_DRYC + RUN["dryC"]
X_END = X_REEL + RUN["reel"]
WEB_W, FACE = 2.6, 2.8                    # sheet and roll widths
Y_WEB, Y_TOP, Y_BOT, Y_REEL = 1.6, 2.7, 1.4, 1.9
CYL_R, PITCH = 0.5, (X_REEL - X_DRY) / 16
Y_HOOD, Z_HDR, Y_HDR = 3.75, -1.0, 5.15
SCAN_X = 11.4

PIPE = [0.62, 0.64, 0.66]
STEAM = [0.80, 0.42, 0.22]
STOCK = [0.55, 0.62, 0.50]
DARK = [0.12, 0.13, 0.15]
STEEL = [0.72, 0.74, 0.78]
CONCRETE = [0.55, 0.55, 0.53]
FLOOR = [0.40, 0.42, 0.44]
VALVE = [0.12, 0.42, 0.75]
ACTUATOR = [0.85, 0.85, 0.82]
MACHINE = [0.24, 0.42, 0.40]
IRON = [0.50, 0.52, 0.55]
PAPER = [0.96, 0.95, 0.90]
WET = [0.80, 0.84, 0.84]
STRIPE = [0.55, 0.65, 0.72]
YELLOW = [0.98, 0.80, 0.10]
AMBER_TXT = (1, 0.75, 0.2)

links, joints = [], []
LABELS = {}   # Labels param -> its default text; written into behavior.js between the LABELS markers


def add(*ls):
    for l in ls:
        links.append(l)


def box(name, size, off, color, parent=None, **kw):
    l = {"name": name, "shape": {"kind": "box", "size": [round(v, 4) for v in size]}, "offset": [round(v, 4) for v in off],
         "color": color, "collision": "none"}
    if parent:
        l["parent"] = parent
    l.update(kw)
    return l


def cyl(name, r, h, off, color, parent=None, rot=None, **kw):
    l = {"name": name, "shape": {"kind": "cylinder", "radius": r, "height": round(h, 4)}, "offset": [round(v, 4) for v in off],
         "color": color, "collision": "none", "metalness": 0.4, "roughness": 0.5}
    if parent:
        l["parent"] = parent
    if rot:
        l["rotation"] = rot
    l.update(kw)
    return l


def frame(name, off, parent=None, **kw):
    l = {"name": name, "shape": {"kind": "frame"}, "offset": [round(v, 4) for v in off]}
    if parent:
        l["parent"] = parent
    l.update(kw)
    return l


def plate(name, param, size, off, color=(1, 1, 1)):
    """static text from a string param"""
    return {"name": name, "shape": {"kind": "label", "textParam": param, "size": size}, "offset": [round(v, 4) for v in off],
            "color": list(color), "collision": "none"}


def readout(name, key, size, off, color=(0.3, 1, 0.45)):
    """live text the behavior publishes with ctx.display(key, text)"""
    return {"name": name, "shape": {"kind": "label", "textFrom": key, "size": size}, "offset": [round(v, 4) for v in off],
            "color": list(color), "collision": "none"}


def lamp(name, lamp_name, r, off, on, off_color, rot=(H, 0, 0)):
    return {"name": name, "shape": {"kind": "cylinder", "radius": r, "height": 0.02}, "offset": [round(v, 4) for v in off],
            "rotation": list(rot), "collision": "none", "lamps": [{"name": lamp_name, "emissive": on, "offColor": off_color}]}


def xpipe(name, x0, x1, y, z, r, color=PIPE):
    return cyl(name, r, abs(x1 - x0), [(x0 + x1) / 2, y, z], color, rot=[0, 0, H])


def zpipe(name, z0, z1, x, y, r, color=PIPE):
    return cyl(name, r, abs(z1 - z0), [x, y, (z0 + z1) / 2], color, rot=[H, 0, 0])


def ypipe(name, y0, y1, x, z, r, color=PIPE):
    return cyl(name, r, abs(y1 - y0), [x, (y0 + y1) / 2, z], color)


def tag(name, key, text, off, h=0.13, w=None):
    """a dark board with a static name label; the text is a 'Labels' param of the part (written into behavior.js)"""
    w = w or max(0.45, 0.075 * len(text))
    LABELS[key] = text
    return [box(f"{name}_tb", [w + 0.05, h + 0.05, 0.03], off, DARK),
            plate(f"{name}_tl", key, [w, h], [off[0], off[1], off[2] + 0.02])]


def leader(name, a, b, t=0.025):
    """a thin bar between two points that differ along one axis, from a label to what it names"""
    size = [abs(b[i] - a[i]) or t for i in range(3)]
    return box(name, size, [(a[i] + b[i]) / 2 for i in range(3)], STEEL)


def stem(name, s, stroke, out_end, parent, axis):
    """a stem long enough to stay in the bonnet/body over the whole stroke: in its joint frame it runs from
    -(stroke + 0.03) (inside the valve when closed) to out_end (inside the actuator); axis 'y' or '-x'"""
    lo, hi = -(stroke + 0.03), out_end
    c, h = (lo + hi) / 2, hi - lo
    if axis == "y":
        return cyl(name, 0.02 * s, h, [0, c, 0], STEEL, parent=parent)
    sign = -1 if axis == "-x" else 1
    return cyl(name, 0.02 * s, h, [sign * c, 0, 0], STEEL, parent=parent, rot=[0, 0, H])


def valve(name, x, y, z, r, axis="x", plate_param=None, scale=1.0, stem_dir="y", text=None, plate_at=None,
          pct_dy=None):
    """a gate valve with a rising stem and actuator on joint <name>, and an open (green) / closed (red) indicator.
    axis: the pipe direction ('x', 'z' or 'y'); stem_dir: 'y' rises, '-x' slides out sideways (for a vertical pipe).
    plate_param names an existing plate param; text makes a new Labels param <name>Lbl. plate_at = (dx, dy) moves
    the plate off the valve, where the valve body or something in front would hide it. pct_dy adds a live
    '% open' readout (display key <name>, like the ASV's) that far above (+) or below (-) the plate."""
    s = scale
    bw = max(2.2 * r, 0.22) * s
    out = [box(f"{name}_body", [bw if axis != "x" else bw * 1.3, bw, bw if axis != "z" else bw * 1.3], [x, y, z], VALVE,
               metalness=0.5, roughness=0.4)]
    if stem_dir == "y":
        out += [cyl(f"{name}_bonnet", 0.05 * s, 0.25 * s, [x, y + bw / 2 + 0.12 * s, z], DARK),
                frame(name, [x, y + bw / 2 + 0.25 * s, z]),
                stem(f"{name}_stem", s, VALVE_STROKE, 0.2 * s, name, "y"),
                cyl(f"{name}_act", 0.14 * s, 0.3 * s, [0, 0.3 * s, 0], ACTUATOR, parent=name)]
        ind = [x + bw / 2 + 0.1 * s, y + 0.05, z]
    else:  # sideways stem along -X
        out += [cyl(f"{name}_bonnet", 0.05 * s, 0.25 * s, [x - bw / 2 - 0.12 * s, y, z], DARK, rot=[0, 0, H]),
                frame(name, [x - bw / 2 - 0.25 * s, y, z]),
                stem(f"{name}_stem", s, VALVE_STROKE, 0.2 * s, name, "-x"),
                cyl(f"{name}_act", 0.14 * s, 0.3 * s, [-0.3 * s, 0, 0], ACTUATOR, parent=name, rot=[0, 0, H])]
        ind = [x, y + bw / 2 + 0.12 * s, z]
    out += [box(f"{name}_ind", [0.14, 0.24, 0.1], ind, DARK),
            lamp(f"{name}_lo", name + "_o", 0.035, [ind[0], ind[1] + 0.055, ind[2] + 0.055], [0.1, 1, 0.2], [0.02, 0.18, 0.04]),
            lamp(f"{name}_lc", name + "_c", 0.035, [ind[0], ind[1] - 0.055, ind[2] + 0.055], [1, 0.12, 0.08], [0.2, 0.03, 0.02])]
    zf = z + (bw / 2 + 0.05 if axis != "z" else bw * 0.65 + 0.05)
    px, py = (x + plate_at[0], y + plate_at[1]) if plate_at else (x, y - bw / 2 - 0.2)
    if plate_param:
        out += [box(f"{name}_pb", [0.9, 0.17, 0.03], [px, py, zf], DARK),
                plate(f"{name}_pl", plate_param, [0.85, 0.13], [px, py, zf + 0.02])]
    elif text:
        out += tag(name, name + "Lbl", text, [px, py, zf])
    if pct_dy is not None:
        out += [box(f"{name}_pctb", [0.9, 0.2, 0.03], [px, py + pct_dy, zf], DARK),
                readout(f"{name}_pct", name, [0.85, 0.14], [px, py + pct_dy, zf + 0.02], color=(1, 0.75, 0.2))]
    joints.append({"name": name, "link": name, "type": "prismatic", "axis": [0, 1, 0] if stem_dir == "y" else [-1, 0, 0],
                   "min": 0, "max": VALVE_STROKE})
    return out


def gauge(name, key, x, y, z, w=1.6):
    """a readout board on a post"""
    return [box(f"{name}_post", [0.06, y - 0.12, 0.06], [x, (y - 0.12) / 2, z - 0.05], STEEL),
            box(f"{name}_board", [w, 0.22, 0.04], [x, y, z], DARK),
            readout(f"{name}_txt", key, [w - 0.06, 0.15], [x, y, z + 0.025])]


def prismatic(name, axis, lo, hi):
    joints.append({"name": name, "link": name, "type": "prismatic", "axis": axis, "min": lo, "max": hi})


def roll(name, x, y, r, color, face=FACE, mark=YELLOW):
    """a roll across the machine on its own joint, with a bar on its front end so its turning shows"""
    joints.append({"name": name, "link": name, "type": "revolute", "axis": [0, 0, 1], "min": -3.1416, "max": 3.1416})
    return [frame(name, [x, y, 0]),
            cyl(f"{name}_b", r, face, [0, 0, 0], color, parent=name, rot=[H, 0, 0]),
            box(f"{name}_m", [1.7 * r, 0.16 * r, 0.02], [0, 0, face / 2 + 0.012], mark, parent=name)]


def slab(name, x0, y0, x1, y1, color, parent):
    """a stretch of web between two points"""
    import math
    dx, dy = x1 - x0, y1 - y0
    return box(name, [math.hypot(dx, dy), 0.012, WEB_W], [(x0 + x1) / 2, (y0 + y1) / 2, 0], color, parent=parent,
               rotation=[0, 0, round(math.atan2(dy, dx), 4)], roughness=0.9, metalness=0.0)


def web(i):
    """web panel i, on a joint that drops it through the floor when the web parts"""
    prismatic(f"web{i}", [0, 1, 0], -WEB_DROP, 0)
    return frame(f"web{i}", [0, 0, 0])


def stripes(run, x, y, z, size, parent=None, color=STRIPE):
    """two marks that travel along a run, so the web's speed shows"""
    out = []
    for i in (1, 2):
        n = f"st_{run}{i}"
        prismatic(n, [1, 0, 0], 0, RUN[run])
        out += [frame(n, [x, y, z], parent=parent), box(f"{n}_m", size, [0, 0, 0], color, parent=n)]
    return out


def light(name, lamp_name, x, y, z, text, on, off):
    """a lamp with its name beside it"""
    return [lamp(f"{name}_lp", lamp_name, 0.07, [x, y, z + 0.02], on, off)] + tag(name, name + "Lbl", text, [x + 0.2 + 0.0375 * len(text) + 0.05, y, z])


GREEN = ([0.1, 1, 0.2], [0.02, 0.18, 0.04])
RED = ([1, 0.12, 0.08], [0.2, 0.03, 0.02])
AMBER = ([1, 0.55, 0.05], [0.22, 0.12, 0.02])
BLUE = ([0.2, 0.6, 1], [0.03, 0.08, 0.2])

add(box("floor", [34.5, 0.1, 6.0], [-2.2, -0.02, 0], FLOOR, roughness=1.0, metalness=0.0))

# =========================== stock: chest, P-101, NCV-101, headbox ==============================================
add(cyl("chest", 1.0, 2.6, [-17.9, 1.3, 0], STOCK), cyl("chest_rim", 1.04, 0.08, [-17.9, 2.6, 0], STEEL))
add(*tag("chest", "chestLbl", "THICK STOCK CHEST", [-17.9, 1.7, 1.03]))
add(xpipe("p_suc", -17.0, -16.2, 0.5, 0, 0.12, STOCK))
joints.append({"name": "roPump", "link": "roPump", "type": "revolute", "axis": [0, 0, 1], "min": -3.1416, "max": 3.1416})
add(cyl("p_case", 0.32, 0.35, [-16.1, 0.5, 0], VALVE, rot=[H, 0, 0]), box("p_base", [0.8, 0.18, 0.8], [-16.1, 0.09, 0], CONCRETE),
    frame("roPump", [-16.1, 0.5, 0.2]), cyl("roPump_b", 0.14, 0.12, [0, 0, 0], DARK, parent="roPump", rot=[H, 0, 0]),
    box("roPump_m", [0.24, 0.05, 0.02], [0, 0, 0.07], YELLOW, parent="roPump"))
add(*light("p101", "pump", -16.5, 1.05, 0.35, "P-101", *GREEN))
add(ypipe("p_up", 0.7, 2.0, -15.6, 0, 0.1, STOCK), xpipe("p_out", -15.85, -15.5, 0.75, 0, 0.1, STOCK), xpipe("p_run", -15.7, -13.3, 2.0, 0, 0.1, STOCK))
add(*valve("ncv", -14.5, 2.0, 0, 0.1, "x", scale=1.3, text="NCV-101 STOCK", pct_dy=-0.24))
add(box("hbox", [1.0, 1.0, FACE], [-12.85, 2.0, 0], MACHINE, metalness=0.4, roughness=0.5),
    box("hbox_lip", [0.35, 0.18, WEB_W], [-12.25, 1.72, 0], STEEL), box("hbox_leg", [0.8, 1.5, FACE], [-12.85, 0.75, 0], CONCRETE))
add(*tag("hbox", "hboxLbl", "HEADBOX", [-12.85, 2.1, FACE / 2 + 0.02]))

# =========================== the wire and the press ================================================================
add(*roll("roWire1", X_WIRE + 0.1, Y_WEB - 0.36, 0.34, IRON), *roll("roWire2", X_PRESS - 0.25, Y_WEB - 0.36, 0.34, IRON))
add(box("wire_top", [RUN["wire"] - 0.35, 0.015, FACE], [X_WIRE + RUN["wire"] / 2 - 0.07, Y_WEB - 0.012, 0], [0.45, 0.50, 0.40]),
    box("wire_bot", [RUN["wire"] - 0.35, 0.015, FACE], [X_WIRE + RUN["wire"] / 2 - 0.07, Y_WEB - 0.71, 0], [0.45, 0.50, 0.40]))
for i in range(5):
    add(box(f"foil{i}", [0.35, 0.22, FACE - 0.1], [X_WIRE + 1.0 + 0.85 * i, Y_WEB - 0.14, 0], [0.34, 0.38, 0.42]))
add(box("wire_beam", [RUN["wire"], 0.16, 0.12], [X_WIRE + RUN["wire"] / 2, 0.55, FACE / 2 - 0.1], MACHINE))
for i, x in enumerate((X_WIRE + 0.4, X_WIRE + 2.8, X_WIRE + 5.1)):
    add(box(f"wire_leg{i}", [0.16, 0.5, FACE], [x, 0.25, 0], MACHINE))
add(web(1), slab("web1_s", X_WIRE, Y_WEB + 0.004, X_PRESS, Y_WEB + 0.004, WET, "web1"))
add(*stripes("wire", X_WIRE, Y_WEB + 0.016, 0, [0.08, 0.008, WEB_W - 0.1], "web1"))
add(*tag("wire", "wireLbl", "WIRE: WATER DRAINS", [X_WIRE + 2.8, 0.85, FACE / 2 + 0.06]))
for k in (0, 1):
    x = X_PRESS + 0.8 + 1.35 * k
    add(*roll(f"roPress{2 * k + 1}", x, Y_WEB - 0.385, 0.38, IRON), *roll(f"roPress{2 * k + 2}", x, Y_WEB + 0.40, 0.38, IRON))
    for z in (-1, 1):
        add(box(f"press_fr{k}{'f' if z > 0 else 'b'}", [0.28, 2.3, 0.14], [x, 1.15, z * (FACE / 2 + 0.16)], MACHINE))
add(web(2), slab("web2_s", X_PRESS, Y_WEB + 0.004, X_DRY - 0.2, Y_WEB + 0.004, WET, "web2"))
add(*stripes("press", X_PRESS, Y_WEB + 0.014, 0, [0.08, 0.006, WEB_W - 0.1], "web2"))
add(*tag("press", "pressLbl", "PRESS", [X_PRESS + 1.475, 2.62, FACE / 2 + 0.24]))
add(box("press_rb", [1.3, 0.22, 0.04], [X_PRESS + 1.475, 2.36, FACE / 2 + 0.24], DARK),
    readout("press_rd", "drPress", [1.2, 0.16], [X_PRESS + 1.475, 2.36, FACE / 2 + 0.265], AMBER_TXT))

# =========================== dryers: sixteen cylinders, three steam groups =========================================
CX = [X_DRY + PITCH * (i + 0.5) for i in range(16)]
CY = [Y_TOP if i % 2 == 0 else Y_BOT for i in range(16)]
GROUP = [0] * 4 + [1] * 8 + [2] * 4
SHELL = [[0.66, 0.58, 0.50], [0.72, 0.54, 0.42], [0.69, 0.56, 0.46]]
for i in range(16):
    add(*roll(f"roDry{i + 1}", CX[i], CY[i], CYL_R, SHELL[GROUP[i]]))
add(web(3), web(4), web(5))
add(slab("web3_in", X_DRY - 0.2, Y_WEB, CX[0] - CYL_R - 0.02, Y_TOP, PAPER, "web3"))
import math
for i in range(16):
    w = f"web{3 + GROUP[i]}"
    # the paper wraps each cylinder a little outside it, a touch narrower than its face
    add(cyl(f"wrap{i + 1}", CYL_R + 0.012, WEB_W, [CX[i], CY[i], 0], PAPER, parent=w, rot=[H, 0, 0], opacity=0.92, roughness=0.9))
    if i < 15:                    # the crossing tangent from one cylinder to the next
        dx, dy = CX[i + 1] - CX[i], CY[i + 1] - CY[i]
        d, r = math.hypot(dx, dy), CYL_R + 0.012
        turn = math.asin(2 * r / d) * (-1 if dy < 0 else 1)
        a = math.atan2(dy, dx) + turn
        nx, ny = (-math.sin(a), math.cos(a)) if dy < 0 else (math.sin(a), -math.cos(a))
        add(slab(f"draw{i + 1}", CX[i] + r * nx, CY[i] + r * ny, CX[i + 1] - r * nx, CY[i + 1] - r * ny, PAPER, w))
add(slab("web5_out", CX[15] + CYL_R + 0.012, Y_BOT, CX[15] + CYL_R + 0.012, Y_REEL, PAPER, "web5"))
for run, x in (("dryA", X_DRY), ("dryB", X_DRYB), ("dryC", X_DRYC)):     # marks on the tail rope along the front edge
    add(xpipe(f"rope_{run}", x, x + RUN[run], Y_TOP + CYL_R + 0.1, FACE / 2 - 0.05, 0.015, STEEL))
    add(*stripes(run, x, Y_TOP + CYL_R + 0.1, FACE / 2 - 0.05, [0.22, 0.06, 0.06], None, YELLOW))
for i, x in enumerate((X_DRY - 0.02, X_DRYB, X_DRYC, X_REEL + 0.12)):
    for z in (-1, 1):
        add(box(f"dry_col{i}{'f' if z > 0 else 'b'}", [0.14, Y_HOOD, 0.14], [x, Y_HOOD / 2, z * (FACE / 2 + 0.2)], MACHINE))
add(box("dry_rail", [X_REEL - X_DRY, 0.14, 0.1], [(X_DRY + X_REEL) / 2, 0.62, FACE / 2 + 0.2], MACHINE))
add(box("hood", [X_REEL - X_DRY + 0.4, 0.5, FACE + 0.7], [(X_DRY + X_REEL) / 2, Y_HOOD + 0.25, 0], [0.75, 0.85, 0.92], opacity=0.3))
for i, x in enumerate((X_DRY + 2.0, 3.2, X_REEL - 2.0)):
    add(ypipe(f"stack{i}", Y_HOOD + 0.4, Y_HOOD + 1.9, x, 0.6, 0.3, STEEL))
    n = f"plume{i + 1}"
    prismatic(n, [0, 1, 0], 0, PLUME_RISE)
    add(frame(n, [x, Y_HOOD + 1.6, 0.6]), cyl(f"{n}_p", 0.25, 0.4, [0, 0, 0], [0.92, 0.93, 0.95], parent=n, opacity=0.35, metalness=0.0, roughness=1.0))
for g, (x, rd, dr) in enumerate((((X_DRY + X_DRYB) / 2, "p1Txt", "drG1"), ((X_DRYB + X_DRYC) / 2, "p2Txt", "drG2"), ((X_DRYC + X_REEL) / 2, "p3Txt", "drG3"))):
    n, z = f"grp{g + 1}", FACE / 2 + 0.42
    add(box(f"{n}_bd", [2.2, 0.8, 0.05], [x, Y_HOOD + 0.12, z], DARK))
    LABELS[f"{n}Lbl"] = f"DRYER GROUP {g + 1}"
    add(plate(f"{n}_nm", f"{n}Lbl", [1.6, 0.18], [x - 0.15, Y_HOOD + 0.37, z + 0.03]),
        readout(f"{n}_p", rd, [2.05, 0.18], [x, Y_HOOD + 0.12, z + 0.03], AMBER_TXT),
        readout(f"{n}_d", dr, [1.6, 0.18], [x, Y_HOOD - 0.13, z + 0.03]),
        lamp(f"{n}_hot", f"hot{g + 1}", 0.07, [x + 0.92, Y_HOOD + 0.37, z + 0.03], *AMBER))

# =========================== steam =================================================================================
add(xpipe("hdr", -5.6, 8.6, Y_HDR, Z_HDR, 0.14, STEAM), box("xv301", [0.4, 0.4, 0.4], [-4.7, Y_HDR, Z_HDR], VALVE))
add(ypipe("hdr_up", 0, Y_HDR, -5.6, Z_HDR - 0.8, 0.14, STEAM), zpipe("hdr_el", Z_HDR - 0.8, Z_HDR, -5.6, Y_HDR, 0.14, STEAM))
for i, x in enumerate((X_DRY + 0.9, (X_DRYB + X_DRYC) / 2, X_DRYC + 1.2)):
    add(ypipe(f"drop{i}", 2.0, Y_HDR, x, Z_HDR - 0.75, 0.08, STEAM), zpipe(f"drop_el{i}", Z_HDR - 0.75, Z_HDR, x, Y_HDR, 0.08, STEAM))
add(*valve("scv", -3.1, Y_HDR, Z_HDR, 0.14, "x", scale=1.3, text="SCV-301 STEAM", pct_dy=-0.24))
add(*light("xv", "steam", -5.35, Y_HDR + 0.42, Z_HDR + 0.25, "XV-301", *GREEN))
add(box("hdr_bd", [2.0, 0.24, 0.04], [-6.7, Y_HDR, Z_HDR + 0.2], DARK), readout("hdr_rd", "hdrTxt", [1.9, 0.17], [-6.7, Y_HDR, Z_HDR + 0.225], AMBER_TXT))

# =========================== QT-401, the scanning gauge ===========================================================
add(web(6), slab("web6_s", X_REEL + 0.1, Y_REEL, X_END, Y_REEL, PAPER, "web6"))
add(*stripes("reel", X_REEL, Y_REEL + 0.011, 0, [0.08, 0.006, WEB_W - 0.1], "web6"))
add(box("fr_top", [0.36, 0.3, 4.2], [SCAN_X, 2.6, 0], VALVE), box("fr_bot", [0.36, 0.3, 4.2], [SCAN_X, 1.2, 0], VALVE),
    box("fr_f", [0.36, 2.75, 0.3], [SCAN_X, 1.375, 2.1], VALVE), box("fr_b", [0.36, 2.75, 0.3], [SCAN_X, 1.375, -2.1], VALVE))
prismatic("head", [0, 0, -1], 0, HEAD_SPAN)
add(frame("head", [SCAN_X, 0, HEAD_SPAN / 2]), box("head_up", [0.5, 0.36, 0.4], [0, 2.2, 0], YELLOW, parent="head"),
    box("head_lo", [0.5, 0.3, 0.4], [0, 1.6, 0], YELLOW, parent="head"), box("head_beam", [0.05, 0.3, 0.05], [0, 1.88, 0], [1, 0.2, 0.15], parent="head"))
SX, SY, SZ = SCAN_X, 3.62, 2.1
add(box("qt_l", [0.08, 1.0, 0.08], [SX - 0.1, 3.1, SZ - 0.05], STEEL), box("qt_bd", [3.1, 1.5, 0.06], [SX, SY + 0.25, SZ], DARK))
LABELS.update(qtLbl="QT-401 SCANNING GAUGE", bwLbl="BASIS WEIGHT", moLbl="MOISTURE")
add(plate("qt_nm", "qtLbl", [2.4, 0.2], [SX - 0.15, SY + 0.85, SZ + 0.04]), lamp("qt_new", "posted", 0.08, [SX + 1.35, SY + 0.85, SZ + 0.04], *BLUE),
    plate("qt_bw", "bwLbl", [1.3, 0.15], [SX - 0.77, SY + 0.58, SZ + 0.04], (0.7, 0.8, 0.9)), plate("qt_mo", "moLbl", [1.3, 0.15], [SX + 0.77, SY + 0.58, SZ + 0.04], (0.7, 0.8, 0.9)),
    readout("qt_gb", "gBw", [1.45, 0.17], [SX - 0.77, SY + 0.3, SZ + 0.04], AMBER_TXT), readout("qt_gm", "gMo", [1.45, 0.17], [SX + 0.77, SY + 0.3, SZ + 0.04], AMBER_TXT),
    readout("qt_tb", "tBw", [1.45, 0.17], [SX - 0.77, SY + 0.03, SZ + 0.04]), readout("qt_tm", "tMo", [1.45, 0.17], [SX + 0.77, SY + 0.03, SZ + 0.04]),
    readout("qt_sim", "simTxt", [2.2, 0.15], [SX, SY - 0.27, SZ + 0.04], (0.7, 0.8, 0.9)))
add(*light("sheet", "sheet", 10.2, 1.1, FACE / 2 + 0.1, "SHEET", *GREEN), *light("brk", "brk", 10.2, 0.8, FACE / 2 + 0.1, "BREAK", *RED))

# =========================== the reel and the drive =================================================================
add(*roll("roReel", X_END, Y_REEL - 0.6, 0.6, PAPER, face=WEB_W, mark=[0.35, 0.25, 0.15]))
for z in (-1, 1):
    add(box(f"reel_st{'f' if z > 0 else 'b'}", [0.5, 1.25, 0.14], [X_END, 0.625, z * (WEB_W / 2 + 0.22)], MACHINE))
add(*tag("reel", "reelLbl", "REEL", [X_END + 0.1, 0.3, WEB_W / 2 + 0.32]))
add(box("drv", [1.0, 1.7, 0.6], [14.4, 0.85, -1.0], [0.35, 0.36, 0.38]))
add(*light("m401", "drive", 14.1, 1.5, -0.69, "M-401", *GREEN))
add(box("spd_bd", [1.3, 0.24, 0.04], [14.4, 1.9, -0.9], DARK), readout("spd_rd", "spdTxt", [1.2, 0.17], [14.4, 1.9, -0.875], AMBER_TXT))

# =========================== the machine sign ========================================================================
add(box("sign_l", [0.1, 3.0, 0.1], [-11.6, 1.5, -2.3], STEEL), box("sign_r", [0.1, 3.0, 0.1], [-7.0, 1.5, -2.3], STEEL),
    box("sign", [6.0, 0.55, 0.06], [-9.3, 3.2, -2.3], [0.08, 0.25, 0.45]), plate("sign_pl", "title", [5.8, 0.28], [-9.3, 3.2, -2.26]))

# =========================== checks ==============================================================================
names = set()
for l in links:  # a parent must come before its children, and names are unique
    assert l["name"] not in names, "duplicate link " + l["name"]
    assert l.get("parent") is None or l["parent"] in names, l["name"]
    names.add(l["name"])
for j in joints:
    assert j["link"] in names, j
m = {"id": "user.paper-machine", "name": "Paper Machine", "category": "Equipment",
     "geometry": {"kind": "rig", "links": links, "joints": joints,
                  "bounds": {"length": 34.5, "width": 6.0, "top": 7.6, "centerX": -2.2}},
     "sdk": {"level": 15, "of": "v2:24220:1an25iuxhmt"}}
out = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "oip", "parts", "user.paper-machine", "manifest.json")
json.dump(m, open(out, "w"), indent=1)
beh = os.path.join(os.path.dirname(out), "behavior.js")
src = open(beh).read()
a, b = src.index("// <labels>"), src.index("// </labels>")
block = "// <labels> written by tools/build_machine_part.py\n" + "".join(f"  {k}: {json.dumps(v)},\n" for k, v in LABELS.items()) + "  "
open(beh, "w").write(src[:a] + block + src[b:])
lamps = [lp["name"] for l in links for lp in l.get("lamps", [])]
print(f"wrote {os.path.relpath(out)}: {len(links)} links, {len(joints)} joints, {len(lamps)} lamps")
