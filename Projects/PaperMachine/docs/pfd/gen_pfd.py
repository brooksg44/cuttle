#!/usr/bin/env python3
"""Generate the process flow diagram (PFD) of paper machine PM-1.

The drawing follows README.md, nautilus/tags/io.yaml and the process model in
oip/parts/user.paper-machine/behavior.js. Coordinates are laid out by hand.

    python3 docs/pfd/gen_pfd.py

writes, next to this script:
    paper_machine_pfd.html   page with the PFD, equipment list and stream table (light and dark themes)
    paper_machine_pfd.svg    the drawing, standalone (light)
"""
import html, math, re, pathlib

HERE = pathlib.Path(__file__).resolve().parent
E = html.escape
o = []


def add(x):
    o.append(x)


def line(*pts, cls="p", arrow=False):
    p = " ".join(f"{a},{b}" for a, b in pts)
    m = ' marker-end="url(#h)"' if arrow else ""
    add(f'<polyline class="{cls}" points="{p}"{m}/>')


def text(x, y, t, a="middle", cls="l"):
    add(f'<text class="{cls}" x="{x}" y="{y}" text-anchor="{a}">{E(t)}</text>')


def dot(x, y):
    add(f'<circle class="dot" cx="{x}" cy="{y}" r="4"/>')


def valve(x, y, vertical=False, act=True, s=14):
    """Gate/control valve: bowtie, with a diaphragm actuator if act."""
    if vertical:
        add(f'<polygon class="b" points="{x-s*.8},{y-s} {x+s*.8},{y-s} {x-s*.8},{y+s} {x+s*.8},{y+s}"/>')
        if act:
            add(f'<line class="u" x1="{x}" y1="{y}" x2="{x+22}" y2="{y}"/>')
            add(f'<path class="b" d="M{x+22},{y-12} A10,12 0 0 1 {x+22},{y+12} Z"/>')
    else:
        add(f'<polygon class="b" points="{x-s},{y-s*.8} {x+s},{y+s*.8} {x+s},{y-s*.8} {x-s},{y+s*.8}"/>')
        if act:
            add(f'<line class="u" x1="{x}" y1="{y}" x2="{x}" y2="{y-22}"/>')
            add(f'<path class="b" d="M{x-12},{y-22} A12,10 0 0 1 {x+12},{y-22} Z"/>')


def check(x, y):
    add(f'<polygon class="bk" points="{x-12},{y-10} {x+8},{y} {x-12},{y+10}"/>')
    add(f'<line class="p" x1="{x+9}" y1="{y-11}" x2="{x+9}" y2="{y+11}"/>')


def bubble(x, y, a, b, sig=False, r=20):
    add(f'<circle class="b" cx="{x}" cy="{y}" r="{r}"/>')
    add(f'<line class="u" x1="{x-r}" y1="{y}" x2="{x+r}" y2="{y}"/>' if sig else "")
    add(f'<text class="bt" x="{x}" y="{y-5}">{a}</text><text class="bt" x="{x}" y="{y+13}">{b}</text>')


def stream(x, y, n):
    add(f'<polygon class="st" points="{x},{y-12} {x+12},{y} {x},{y+12} {x-12},{y}"/>')
    add(f'<text class="sn" x="{x}" y="{y+4.5}">{n}</text>')


# ---- design point of the model: 80 g/m2, 5.5 % moisture, 1000 m/min, 8 m wide. kg/min
BD, SPEED, TRIM = 75.6, 1000, 8.0          # dry weight g/m2, m/min, m
FIBER = BD * SPEED * TRIM / 1000
FED = FIBER / 0.985                        # retention
STOCK = FED / 0.035                        # consistency
PRESS, G1, G2 = FIBER / 0.430, FIBER / 0.493, FIBER / 0.878
REEL = 80.0 * SPEED * TRIM / 1000
STEAM = 969.4

W, H = 1640, 780
Y = 430                                    # the sheet

# ---- thick stock
line((24, 330), (100, 330), (100, 372), arrow=True)
text(24, 316, "From stock preparation", a="start", cls="tag")
add('<rect class="v" x="56" y="374" width="88" height="116" rx="6"/>')
add('<rect class="liq" x="58" y="404" width="84" height="84"/>')
text(100, 440, "Thick", cls="eq")
text(100, 460, "stock", cls="eq")
line((144, 470), (182, 470))
add('<circle class="eqp" cx="204" cy="470" r="22"/><polygon class="bk" points="196,460 196,480 216,470"/>')
text(204, 516, "P-101", cls="tag")
line((204, 448), (204, Y), (378, Y), arrow=True)
stream(238, Y, 1)
valve(300, Y)
text(300, 386, "NCV-101", cls="tag")
text(326, Y + 24, "FC", cls="n")

# ---- headbox, wire, press
add('<polygon class="eqp" points="380,396 432,396 452,424 452,436 432,446 380,446"/>')
text(414, 384, "Headbox", cls="eq")
add('<path class="u" d="M476,436 L640,436 A20,20 0 0 1 640,476 L476,476 A20,20 0 0 1 476,436 Z"/>')
for x in (476, 640):
    add(f'<circle class="b" cx="{x}" cy="456" r="16"/>')
for x in range(504, 620, 24):
    add(f'<path class="u" d="M{x},440 L{x+10},440 L{x+5},450 Z"/>')
text(558, 412, "Wire", cls="eq")
for x in (716, 772):
    add(f'<circle class="eqp" cx="{x}" cy="{Y-19}" r="17"/><circle class="eqp" cx="{x}" cy="{Y+19}" r="17"/>')
text(744, 382, "Press", cls="eq")
line((452, Y), (842, Y))
line((558, 476), (558, 560))
line((744, 452), (744, 560), (404, 560), arrow=True)
dot(558, 560)
stream(640, 560, 2)
text(396, 565, "white water", a="end", cls="n")
stream(812, Y, 3)

# ---- sixteen dryer cylinders, the sheet snaking around them
R, PITCH, X0, YT, YB = 17, 28, 876, 400, 460
xs = [X0 + PITCH * i + (24 if i >= 4 else 0) + (24 if i >= 12 else 0) for i in range(16)]
cs = [(x, YT if i % 2 == 0 else YB) for i, x in enumerate(xs)]
add('<rect class="u dsh" x="846" y="352" width="506" height="160" rx="4"/>')
for x, y in cs:
    add(f'<circle class="eqp" cx="{x}" cy="{y}" r="{R}"/>')
r = R + 2.5
path = [f"M842,{Y} L{cs[0][0]-r:.1f},{Y-14} L{cs[0][0]-r:.1f},{YT}"]
at = (cs[0][0] - r, YT)


def wrap(c, frm, to, sweep):
    """arc round cylinder c; sweep 1 goes over the top, 0 goes under the bottom"""
    t0, t1 = (math.atan2(p[1] - c[1], p[0] - c[0]) for p in (frm, to))
    turn = (t1 - t0) % (2 * math.pi) if sweep else (t0 - t1) % (2 * math.pi)
    path.append(f"A{r},{r} 0 {int(turn > math.pi)} {sweep} {to[0]:.1f},{to[1]:.1f}")


for i in range(15):                        # wrap this cylinder, then the crossing tangent to the next
    (ax, ay), (bx, by) = cs[i], cs[i + 1]
    along, off = math.atan2(by - ay, bx - ax), math.acos(2 * r / math.hypot(bx - ax, by - ay))
    n = max(along + off, along - off, key=math.cos)          # the sheet always leaves on the downstream side
    p, q = (ax + r * math.cos(n), ay + r * math.sin(n)), (bx - r * math.cos(n), by - r * math.sin(n))
    wrap(cs[i], at, p, 1 - i % 2)
    path.append(f"L{q[0]:.1f},{q[1]:.1f}")
    at = q
ex = cs[15][0] + r
wrap(cs[15], at, (ex, YB), 0)
path.append(f"L{ex:.1f},{Y} L1530,{Y}")
add(f'<path class="p" d="{" ".join(path)}"/>')
GX = [(xs[0] + xs[3]) / 2, (xs[4] + xs[11]) / 2, (xs[12] + xs[15]) / 2]
for n, (x, a, b) in enumerate(zip(GX, ("92 kPa", "306 kPa", "193 kPa"), ("113 °C", "138 °C", "125 °C"))):
    text(x, 548, f"Group {n+1}", cls="eq")
    text(x, 568, a, cls="n")
    text(x, 586, b, cls="n")
stream((xs[3] + xs[4]) / 2, 334, 4)
stream((xs[11] + xs[12]) / 2, 334, 5)
for k in (3, 11):
    xm = (xs[k] + xs[k + 1]) / 2
    line((xm, 346), (xm, 418), cls="u dsh")

# ---- steam and condensate
line((600, 190), (GX[2], 190))
text(600, 172, "Mill steam header", a="start", cls="tag")
text(600, 216, "550 kPa", a="start", cls="n")
stream(740, 190, 7)
line((690, 190), (690, 230), cls="u")
bubble(690, 250, "PT", "300")
valve(790, 190)
text(790, 150, "XV-301", cls="tag")
text(790, 218, "FC", cls="n")
valve(868, 190)
text(888, 164, "SCV-301", a="start", cls="tag")
text(868, 218, "FC", cls="n")
for i, x in enumerate(GX):
    if i < 2:
        dot(x, 190)
    line((x, 190), (x, 378), cls="u", arrow=True)
line((GX[1], 270), (GX[1] + 40, 270), cls="u")
bubble(GX[1] + 60, 270, "PT", "301")
for x in GX:
    line((x, 596), (x, 640), cls="u")
line((GX[0], 640), (GX[2], 640), cls="u")
line((GX[0], 640), (760, 640), cls="u", arrow=True)
stream(830, 640, 8)
text(752, 645, "condensate return", a="end", cls="n")
line((1038, 352), (1038, 262), cls="p", arrow=True)
stream(1038, 312, 9)
text(1038, 252, "hood exhaust", cls="n")

# ---- scanner, reel, drive
add('<path class="u" d="M1398,372 L1434,372 L1434,488 L1398,488 Z"/>')
add('<rect class="b" x="1405" y="402" width="22" height="18"/><rect class="b" x="1405" y="440" width="22" height="18"/>')
stream(1484, Y, 6)
add(f'<circle class="eqp" cx="1530" cy="{Y+36}" r="36"/><circle class="b" cx="1530" cy="{Y+36}" r="8"/>')
text(1586, Y + 42, "Reel", a="start", cls="eq")
add('<circle class="b" cx="1530" cy="590" r="24"/>')
text(1530, 596, "M", cls="eq")
line((1530, 502), (1530, 566), cls="shaft")
text(1562, 578, "M-401", a="start", cls="tag")
line((1518, 502), (1482, 540), cls="u")
bubble(1466, 552, "ST", "401")

# ---- the four loops
bubble(1416, 336, "QT", "401")
line((1416, 356), (1416, 372), cls="u")
bubble(1416, 230, "MIC", "401", sig=True)
line((1416, 316), (1416, 252), cls="sig", arrow=True)
text(1424, 288, "moisture", a="start", cls="n")
line((1416, 210), (1416, 60), (1060, 60), (1060, 78), cls="sig", arrow=True)
text(1240, 50, "pressure setpoint", cls="n")
bubble(1060, 100, "PIC", "301", sig=True)
line((GX[1] + 60, 250), (GX[1] + 60, 100), (1082, 100), cls="sig", arrow=True)
line((1040, 100), (868, 100), (868, 156), cls="sig", arrow=True)
bubble(1416, 700, "WIC", "401", sig=True)
line((1436, 336), (1452, 336), (1452, 510), (1416, 510), (1416, 678), cls="sig", arrow=True)
text(1408, 610, "basis weight", a="end", cls="n")
line((1396, 700), (300, 700), (300, 444), cls="sig", arrow=True)
text(800, 690, "stock valve", cls="n")
bubble(1530, 700, "SIC", "401", sig=True)
dot(1416, 660)
line((1416, 660), (1518, 660), (1518, 681), cls="sig", arrow=True)
line((1466, 572), (1466, 634), (1542, 634), (1542, 681), cls="sig", arrow=True)
line((1550, 700), (1610, 700), (1610, 590), (1555, 590), cls="sig", arrow=True)
text(1604, 724, "speed", a="end", cls="n")

svg = (f'<svg text-anchor="middle" viewBox="0 0 {W} {H}" role="img" aria-label="Process flow diagram of a paper machine: '
       'thick stock pump and valve, headbox, wire, press, sixteen steam-heated dryer cylinders in three groups under a hood, '
       'a scanning gauge and a reel, with the basis weight, moisture, steam pressure and production loops.">'
       '<defs><marker id="h" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse">'
       '<path d="M0,0 L10,5 L0,10 z" fill="currentColor"/></marker></defs>' + "".join(o) + "</svg>")

EQUIP = [
    ("P-101, NCV-101", "Thick stock pump and valve", "Sets the fiber going into the sheet. 55 % open at design; fails closed."),
    ("Headbox and wire", "Forming section", "Spreads the stock and drains most of the water. 98.5 % of the fiber stays in the sheet."),
    ("Press", "Two nips", "Squeezes the sheet to 43 % dry. A plugged felt shows up here, and nothing here measures it."),
    ("Dryer groups 1 to 3", "4, 8 and 4 steam-heated cylinders", "Evaporate the rest. Groups 1 and 3 follow the pressure of group 2."),
    ("XV-301, SCV-301", "Steam block and control valves", "Both close if the controller stops. SCV-301 is 60 % open at design."),
    ("QT-401", "Scanning gauge", "One head crosses the sheet every 20 s and posts the average of the pass."),
    ("M-401", "Machine drive", "Sets the speed of the whole machine, 1,000 m/min at design."),
]
STREAMS = [
    (1, "Thick stock", "3.5 % fiber", STOCK, FED),
    (2, "White water, wire and press", "by difference; the model does not split it", STOCK - PRESS, FED - FIBER),
    (3, "Sheet off the press", "43.0 % dry", PRESS, FIBER),
    (4, "Sheet off group 1", "49.3 % dry", G1, FIBER),
    (5, "Sheet off group 2", "87.8 % dry", G2, FIBER),
    (6, "Paper to the reel", "80 g/m², 5.5 % moisture, 38.4 t/h", REEL, FIBER),
    (7, "Steam", "550 kPa header", STEAM, 0),
    (8, "Condensate", "equals the steam", STEAM, 0),
    (9, "Water evaporated", "leaves with the hood air", PRESS - REEL, 0),
]
eq = "".join(f"<tr><td><b>{E(a)}</b></td><td>{E(b)}</td><td>{E(c)}</td></tr>" for a, b, c in EQUIP)
st = "<tr><th></th><th>Stream</th><th>Total</th><th>Fiber</th><th>Water</th></tr>" + "".join(
    f"<tr><td><b>{n}</b></td><td>{E(a)}<br><span>{E(note)}</span></td><td>{t:,.0f}</td><td>{fb:,.0f}</td><td>{t - fb:,.0f}</td></tr>"
    for n, a, note, t, fb in STREAMS)

page = (HERE / "pfd_page_template.html").read_text()
page = page.replace("{{SVG}}", svg).replace("{{EQUIP}}", eq).replace("{{STREAMS}}", st)
(HERE / "paper_machine_pfd.html").write_text(page)
print("wrote paper_machine_pfd.html")

css = re.search(r"<style>(.*?)</style>", page, re.S).group(1)
css = re.sub(r"light-dark\((#[0-9a-f]+),#[0-9a-f]+\)", r"\1", css)
for k, v in re.findall(r"(--[a-z]+):(#[0-9a-f]+)", css):
    css = css.replace(f"var({k})", v)
css = "svg text" + css.split("svg text", 1)[1].split("/*end svg*/")[0]
alone = svg.replace("<svg ", '<svg xmlns="http://www.w3.org/2000/svg" style="color:#121417;background:#ffffff" ', 1)
alone = alone.replace("</defs>", "</defs><style>" + css + "</style>", 1)
(HERE / "paper_machine_pfd.svg").write_text('<?xml version="1.0" encoding="UTF-8"?>\n' + alone)
print("wrote paper_machine_pfd.svg")
