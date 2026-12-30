#!/usr/bin/env python3
"""Generate the SAMA diagrams for nautilus/control.fbd and nautilus/lib/qcs.st.

Coordinates are laid out by hand: when the control logic changes, edit the figure sections below to match.

    python3 docs/sama/gen_sama.py

writes, next to this script:
    paper_machine_sama.html    page with all three figures and the symbol key (light and dark themes)
    quality_loops_sama.svg     figure 1, standalone (light)
    production_sama.svg        figure 2, standalone (light)
    event_pi_sama.svg          figure 3, standalone (light)
"""
import html, re, pathlib

HERE = pathlib.Path(__file__).resolve().parent
OUT = HERE / "paper_machine_sama.html"
E = html.escape


class Fig:
    def __init__(s):
        s.o = []

    def add(s, x):
        s.o.append(x)

    # function block: square with SAMA symbol, optional note above (constant) and label below (signal)
    def box(s, x, y, sym, top=None, bot=None, w=52, h=52, fs=22):
        s.add(f'<rect class="b" x="{x-w/2}" y="{y-h/2}" width="{w}" height="{h}"/>')
        s.add(f'<text class="sym" x="{x}" y="{y}" font-size="{fs}">{sym}</text>')
        if top:
            s.add(f'<text class="n" x="{x}" y="{y-h/2-8}">{E(top)}</text>')
        if bot:
            s.add(f'<text class="l" x="{x}" y="{y+h/2+18}">{E(bot)}</text>')

    def pid(s, x, y, top=None, bot=None):  # proportional + integral controller block
        s.add(f'<rect class="b" x="{x-26}" y="{y-26}" width="52" height="52"/>')
        s.add(f'<text class="sym" x="{x-10}" y="{y}" font-size="20">K</text>')
        s.add(f'<text class="sym" x="{x+11}" y="{y}" font-size="22">&#8747;</text>')
        if top:
            s.add(f'<text class="n" x="{x}" y="{y-34}">{E(top)}</text>')
        if bot:
            s.add(f'<text class="l" x="{x}" y="{y+44}">{E(bot)}</text>')

    def bubble(s, x, y, a, b, r=24, lab=None):  # field instrument
        s.add(f'<circle class="b" cx="{x}" cy="{y}" r="{r}"/>')
        s.add(f'<text class="bt" x="{x}" y="{y-5}">{a}</text><text class="bt" x="{x}" y="{y+12}">{b}</text>')
        if lab:
            s.add(f'<text class="l" x="{x}" y="{y+r+17}">{E(lab)}</text>')

    def diamond(s, x, y, lab=None, side="r", t="A", r=22):  # manual / operator setpoint
        s.add(f'<polygon class="b" points="{x},{y-r} {x+r},{y} {x},{y+r} {x-r},{y}"/>')
        s.add(f'<text class="sym" x="{x}" y="{y}" font-size="16">{t}</text>')
        if lab:
            if side == "r":
                s.add(f'<text class="l" x="{x+r+6}" y="{y+5}" text-anchor="start">{E(lab)}</text>')
            elif side == "l":
                s.add(f'<text class="l" x="{x-r-6}" y="{y+5}" text-anchor="end">{E(lab)}</text>')
            elif side == "t":
                s.add(f'<text class="l" x="{x}" y="{y-r-8}">{E(lab)}</text>')
            else:
                s.add(f'<text class="l" x="{x}" y="{y+r+18}">{E(lab)}</text>')

    def wire(s, *pts, dash=False, acc=False, arrow=True):
        p = " ".join(f"{a},{b}" for a, b in pts)
        cls = "w" + (" d" if dash else "") + (" a" if acc else "")
        m = (' marker-end="url(#ha)"' if acc else ' marker-end="url(#h)"') if arrow else ""
        s.add(f'<polyline class="{cls}" points="{p}"{m}/>')

    def dot(s, x, y, acc=False):
        s.add(f'<circle class="dot{" a" if acc else ""}" cx="{x}" cy="{y}" r="3.5"/>')

    def text(s, x, y, t, a="middle", cls="l"):
        s.add(f'<text class="{cls}" x="{x}" y="{y}" text-anchor="{a}">{E(t)}</text>')

    def sign(s, x, y, t):
        s.add(f'<text class="sg" x="{x}" y="{y}">{t}</text>')

    def frame(s, x, y, w, h, title):
        s.add(f'<rect class="fr" x="{x}" y="{y}" width="{w}" height="{h}" rx="6"/>')
        s.add(f'<text class="ft" x="{x+10}" y="{y+19}" text-anchor="start">{E(title)}</text>')

    def flag(s, x, y, t, w=None):  # off-sheet connector (signal continues elsewhere on this sheet)
        w = w or 14 + 8 * len(t)
        s.add(f'<polygon class="b" points="{x-w/2},{y-12} {x+w/2-10},{y-12} {x+w/2},{y} {x+w/2-10},{y+12} {x-w/2},{y+12}"/>')
        s.add(f'<text class="fl" x="{x-5}" y="{y+5}">{E(t)}</text>')

    def valve(s, x, y, lab=None):  # final control element: control valve with diaphragm actuator
        s.add(f'<polygon class="b" points="{x-20},{y-12} {x+20},{y+12} {x+20},{y-12} {x-20},{y+12}"/>')
        s.add(f'<line class="w" x1="{x}" y1="{y}" x2="{x}" y2="{y-26}"/>')
        s.add(f'<path class="b" d="M{x-16},{y-26} A16,14 0 0 1 {x+16},{y-26} Z"/>')
        if lab:
            s.add(f'<text class="l" x="{x+28}" y="{y+5}" text-anchor="start">{E(lab)}</text>')

    def final(s, x, y, t, lab=None):  # final control element (trapezoid) for a non-valve actuator
        s.add(f'<polygon class="b" points="{x-26},{y-20} {x+26},{y-20} {x+16},{y+20} {x-16},{y+20}"/>')
        s.add(f'<text class="sym" x="{x}" y="{y}" font-size="14">{t}</text>')
        if lab:
            s.add(f'<text class="l" x="{x}" y="{y+40}">{E(lab)}</text>')

    def svg(s, w, h, label):
        defs = ('<defs>'
                '<marker id="h" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse">'
                '<path d="M0,0 L10,5 L0,10 z" fill="currentColor"/></marker>'
                '<marker id="ha" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse">'
                '<path d="M0,0 L10,5 L0,10 z" class="ah"/></marker></defs>')
        return (f'<svg text-anchor="middle" viewBox="0 0 {w} {h}" role="img" aria-label="{E(label)}">{defs}' + "".join(s.o) + "</svg>")


# ---------------------------------------------------------------- figure 1: weight, moisture, decoupler, steam
f = Fig()
A, B = 190, 660                                      # the weight row and the moisture row

# measurements and errors
f.bubble(60, A - 30, "QT", "401", lab="basis weight")
f.diamond(60, A + 80, "WeightSP", side="b")
f.box(180, A, "&#916;")
f.wire((84, A - 30), (130, A - 30), (130, A - 12), (154, A - 12))
f.wire((82, A + 80), (130, A + 80), (130, A + 12), (154, A + 12))
f.bubble(60, B - 30, "QT", "401", lab="moisture")
f.diamond(60, B + 80, "MoistSP", side="b")
f.box(180, B, "&#916;")
f.wire((84, B - 30), (130, B - 30), (130, B - 12), (154, B - 12))
f.wire((82, B + 80), (130, B + 80), (130, B + 12), (154, B + 12))

# the natural pair, and the swapped pair between them
f.pid(300, A, bot="WIC-401  reverse")
f.wire((206, A), (274, A))
f.pid(300, B, bot="MIC-401  direct")
f.wire((206, B), (274, B))
f.pid(300, 350, bot="moisture, reverse")
f.pid(300, 490, bot="weight, direct")
f.text(300, 306, "Swapped pair", cls="ft")
f.dot(222, A)
f.wire((222, A), (222, 490), (274, 490))
f.dot(234, B)
f.wire((234, B), (234, 350), (274, 350))
f.box(420, A, "T")
f.wire((326, A), (394, A))
f.wire((326, 350), (420, 350), (420, A + 26))
f.box(420, B, "T")
f.wire((326, B), (394, B))
f.wire((326, 490), (420, 490), (420, B - 26))
f.flag(420, A - 72, "SwapPairing")
f.wire((420, A - 60), (420, A - 26), dash=True)
f.flag(420, B + 72, "SwapPairing")
f.wire((420, B + 60), (420, B + 26), dash=True)

# decoupler
f.frame(500, 232, 316, 392, "")
f.text(700, 254, "Decoupler", a="start", cls="ft")
f.text(478, A - 8, "cB")
f.text(478, B - 8, "cM")
f.dot(490, A)
f.wire((490, A), (490, 330), (524, 330))
f.box(550, 330, "&#916;")
f.diamond(550, 268, "RefStock", side="r", r=18)
f.wire((550, 286), (550, 304))
f.box(640, 330, "K", bot="D21")
f.wire((576, 330), (614, 330))
f.box(740, 330, "T")
f.wire((666, 330), (714, 330))
f.dot(490, B)
f.wire((490, B), (490, 520), (524, 520))
f.box(550, 520, "&#916;")
f.diamond(550, 586, "RefPress", side="r", r=18)
f.wire((550, 568), (550, 546))
f.box(640, 520, "K", top="D12")
f.wire((576, 520), (614, 520))
f.box(740, 520, "T")
f.wire((666, 520), (714, 520))
f.flag(650, 425, "Decouple")
f.wire((690, 425), (740, 425), (740, 356), dash=True)
f.wire((740, 425), (740, 494), dash=True)
f.dot(740, 425)
f.text(740, 296, "else 0", cls="n")
f.text(740, 566, "else 0", cls="n")
f.box(880, A, "&#931;")
f.wire((446, A), (854, A))
f.box(880, B, "&#931;")
f.wire((446, B), (854, B))
f.wire((766, 330), (880, 330), (880, B - 26))
f.wire((766, 520), (840, 520), (840, 260), (868, 260), (868, A + 26))

# limits and manual stations
for y, lim, sw, man in ((A, "15 … 95 %", "StockAuto", "StockManual"), (B, "60 … 480 kPa", "PressAuto", "PressManual")):
    f.box(980, y, "&#8815;&#8814;", bot=lim, fs=18)
    f.wire((906, y), (954, y))
    f.box(1090, y, "T")
    f.wire((1006, y), (1064, y))
    f.flag(1090, y - 72, sw)
    f.wire((1090, y - 60), (1090, y - 26), dash=True)
    f.diamond(1090, y + 72, man, side="b")
    f.wire((1090, y + 50), (1090, y + 26))
# stock valve
f.text(1210, A - 8, "StockCmd")
f.wire((1116, A), (1284, A))
f.box(1310, A, "T")
f.flag(1310, A - 72, "P-101 run")
f.wire((1310, A - 60), (1310, A - 26), dash=True)
f.text(1310, A + 76, "0 %")
f.wire((1310, A + 60), (1310, A + 26))
f.wire((1336, A), (1478, A))
f.valve(1500, A, "NCV-101 stock")
# steam pressure cascade
f.text(1186, B - 8, "PressSP")
f.wire((1116, B), (1244, B))
f.box(1270, B, "&#916;")
f.bubble(1270, B + 78, "PT", "301", lab="dryer group 2")
f.wire((1270, B + 54), (1270, B + 26))
f.pid(1366, B, bot="PIC-301  reverse")
f.wire((1296, B), (1340, B))
f.box(1462, B, "T")
f.wire((1392, B), (1436, B))
f.flag(1462, B - 72, "PIC on")
f.wire((1462, B - 60), (1462, B - 26), dash=True)
f.diamond(1462, B + 72, "SteamManual", side="b")
f.wire((1462, B + 50), (1462, B + 26))
f.wire((1488, B), (1538, B))
f.valve(1560, B)
f.text(1560, B + 34, "SCV-301")
f.text(1560, B + 52, "steam")

# bumpless transfer: the controllers track what the handles are really doing
f.dot(1150, A, acc=True)
f.wire((1150, A), (1150, 56), (300, 56), (300, A - 26), acc=True)
f.text(730, 46, "TRACK_B", cls="l acc")
f.dot(1150, B, acc=True)
f.wire((1150, B), (1150, 830), (330, 830), (330, 722), (312, 722), (312, B + 50), acc=True)
f.text(730, 820, "TRACK_M", cls="l acc")
FIG1 = f.svg(1640, 860, "SAMA diagram of the quality loops: basis weight and moisture controllers with a swapped alternative pair, "
             "a two-way static decoupler, limits, manual stations, and a cascade to the dryer steam pressure controller.")

# ---------------------------------------------------------------- figure 2: production and which loops run
g = Fig()
g.text(40, 30, "SIC-401: production sets the speed", a="start", cls="ft")
g.bubble(60, 90, "QT", "401", lab="basis weight")
g.bubble(60, 200, "ST", "401", lab="speed")
g.box(180, 140, "&#215;")
g.wire((84, 90), (130, 90), (130, 128), (154, 128))
g.wire((84, 200), (130, 200), (130, 152), (154, 152))
g.box(280, 140, "K", top="8 m × 60 / 10⁶")
g.wire((206, 140), (254, 140))
g.box(380, 140, "&#215;")
g.wire((306, 140), (354, 140))
g.bubble(380, 236, "ZT", "403", lab="threaded width, 0 … 1")
g.wire((380, 212), (380, 166))
g.text(462, 132, "Production")
g.wire((406, 140), (534, 140))
g.box(560, 140, "&#916;")
g.diamond(560, 236, "ProdSP", side="b")
g.wire((560, 214), (560, 166))
g.pid(670, 140, bot="reverse")
g.wire((586, 140), (644, 140))
g.box(780, 140, "&#8815;&#8814;", top="400 … 1250", fs=18)
g.wire((696, 140), (754, 140))
g.box(900, 140, "T")
g.wire((806, 140), (874, 140))
g.flag(900, 68, "SIC_Active")
g.wire((900, 80), (900, 114), dash=True)
g.box(900, 260, "T")
g.wire((900, 234), (900, 166))
g.diamond(780, 260, "SpeedManual", side="b")
g.wire((802, 260), (874, 260))
g.flag(900, 336, "no ProdAuto, no permissive, or line-up", w=270)
g.wire((900, 324), (900, 286), dash=True)
g.text(1010, 132, "SpeedCmd")
g.wire((926, 140), (1074, 140))
g.dot(1050, 140, acc=True)
g.wire((1050, 140), (1050, 260), (926, 260), acc=True)
g.text(990, 280, "hold last speed", cls="l acc")
g.box(1100, 140, "T")
g.flag(1100, 68, "M-401 run")
g.wire((1100, 80), (1100, 114), dash=True)
g.text(1100, 216, "0")
g.wire((1100, 200), (1100, 166))
g.wire((1126, 140), (1192, 140))
g.final(1220, 140, "SC", lab="M-401 drive")

g.text(40, 410, "Which loops run", a="start", cls="ft")


def gate(x, y, ins, out):
    h = 24 * len(ins) + 8
    g.box(x, y, "A", w=52, h=h, fs=18)
    for i, t in enumerate(ins):
        yy = y - 12 * (len(ins) - 1) + 24 * i
        g.text(x - 74, yy + 5, t, a="end")
        g.wire((x - 68, yy), (x - 26, yy), dash=True)
    g.wire((x + 26, y), (x + 70, y), dash=True)
    g.flag(x + 72 + 7 + 4 * len(out), y, out)


gate(250, 500, ["QcsPermissive", "QcsAuto", "WIC_Auto", "not SwapPairing", "not LineUpActive"], "WIC_Active")
gate(250, 660, ["QcsPermissive", "QcsAuto", "MIC_Auto", "PIC_Auto", "not SwapPairing", "not LineUpActive"], "MIC_Active")
gate(720, 500, ["ProdAuto", "WIC_Active", "ZS-403 threaded"], "SIC_Active")
gate(720, 660, ["PIC_Auto", "XV-301 open command", "not LineUpActive"], "PIC on")
g.box(1230, 500, "OR", fs=15)
g.box(1230, 660, "OR", fs=15)
for y, a, b, out in ((500, "WIC_Active", "swapped moisture active", "StockAuto"), (660, "MIC_Active", "swapped weight active", "PressAuto")):
    for dy, t in ((-12, a), (12, b)):
        g.text(1156, y + dy + 5, t, a="end")
        g.wire((1162, y + dy), (1204, y + dy), dash=True)
    g.wire((1256, y), (1300, y), dash=True)
    g.flag(1345, y, out)
FIG2 = g.svg(1440, 760, "SAMA diagram of the production loop, from basis weight, speed and threaded width to the drive speed, and the "
             "logic that decides which loops are in service.")

# ---------------------------------------------------------------- figure 3: inside EventPI and ScanClock
q = Fig()
q.text(40, 30, "EventPI: every block runs only when EXEC is true, and holds in between", a="start", cls="ft")
q.flag(70, 100, "PV")
q.flag(70, 190, "SP")
q.box(180, 140, "&#916;", top="sign by DIRECT")
q.wire((92, 100), (108, 100), (108, 128), (154, 128))
q.wire((92, 190), (108, 190), (108, 152), (154, 152))
q.box(290, 140, "K", top="KC")
q.wire((206, 140), (264, 140))
q.box(420, 140, "&#916;", top="− p at the first run")
q.wire((316, 140), (394, 140))
q.box(560, 140, "&#931;", top="+ starting CV")
q.wire((446, 140), (534, 140))
q.box(700, 140, "&#8815;&#8814;", top="CV_MIN … CV_MAX", fs=18)
q.wire((586, 140), (674, 140))
q.box(830, 140, "T")
q.wire((726, 140), (804, 140))
q.flag(830, 68, "AUTO", w=64)
q.wire((830, 80), (830, 114), dash=True)
q.flag(830, 230, "TRACK", w=72)
q.wire((830, 218), (830, 166))
q.wire((856, 140), (916, 140))
q.flag(940, 140, "CV")
# integral with back-calculation
q.dot(350, 140)
q.wire((350, 140), (350, 300), (394, 300))
q.text(342, 230, "p", a="end")
q.box(420, 300, "&#931;")
q.box(420, 400, "K", w=52)
q.text(384, 405, "DT / TI", a="end", cls="n")
q.wire((420, 326), (420, 374))
q.box(560, 400, "&#8747;", bot="integral")
q.wire((446, 400), (534, 400))
q.wire((560, 374), (560, 166))
q.dot(640, 140, acc=True)
q.dot(760, 140, acc=True)
q.box(700, 300, "&#916;")
q.wire((640, 140), (640, 230), (692, 230), (692, 274), acc=True)
q.wire((760, 140), (760, 300), (726, 300), acc=True)
q.sign(680, 266, "&#8722;")
q.sign(738, 292, "+")
q.wire((674, 300), (446, 300), acc=True)
q.text(700, 348, "CV − raw: zero until a limit is hit", cls="l acc")

q.text(1060, 30, "ScanClock: when to run, and for how long", a="start", cls="ft")
q.bubble(1080, 120, "QT", "401", lab="ScanCount")
q.box(1220, 120, "&#8800;", bot="last count")
q.wire((1104, 120), (1194, 120))
q.wire((1246, 120), (1398, 120), dash=True)
q.flag(1430, 120, "EXEC", w=62)
q.dot(1310, 120)
q.box(1220, 280, "&#8747;", bot="time since the last pass")
q.text(1130, 285, "1 s per s", a="end")
q.wire((1136, 280), (1194, 280))
q.wire((1310, 120), (1310, 210), (1220, 210), (1220, 254), dash=True)
q.text(1264, 202, "reset", cls="n")
q.box(1340, 280, "&lt;", top="2 × ScanPeriod")
q.wire((1246, 280), (1314, 280))
q.wire((1366, 280), (1406, 280))
q.flag(1430, 280, "DT")
FIG3 = q.svg(1520, 470, "SAMA diagram of the EventPI block, a PI controller that runs once per gauge reading with back-calculation "
             "anti-windup, and the ScanClock block that triggers it.")

# ---------------------------------------------------------------- key
KEY = [
    ('<circle class="b" cx="30" cy="30" r="20"/><text class="bt" x="30" y="26">PT</text><text class="bt" x="30" y="42">101</text>', "Field transmitter"),
    ('<polygon class="b" points="30,10 50,30 30,50 10,30"/><text class="sym" x="30" y="30" font-size="15">A</text>', "Operator setpoint (tag)"),
    ('<rect class="b" x="6" y="6" width="48" height="48"/><text class="sym" x="17" y="30" font-size="18">K</text><text class="sym" x="39" y="30" font-size="20">&#8747;</text>', "PI controller"),
    ('<rect class="b" x="6" y="6" width="48" height="48"/><text class="sym" x="30" y="30" font-size="20">&#916;</text>', "Difference / error"),
    ('<rect class="b" x="6" y="6" width="48" height="48"/><text class="sym" x="30" y="30" font-size="20">&#931;</text>', "Sum (bias)"),
    ('<rect class="b" x="6" y="6" width="48" height="48"/><text class="sym" x="30" y="30" font-size="20">&lt;</text>', "Low select"),
    ('<rect class="b" x="6" y="6" width="48" height="48"/><text class="sym" x="30" y="30" font-size="18">&#8815;&#8814;</text>', "High / low limiter"),
    ('<rect class="b" x="6" y="6" width="48" height="48"/><text class="sym" x="30" y="30" font-size="20">T</text>', "Transfer (switched by logic)"),
('<rect class="b" x="6" y="6" width="48" height="48"/><text class="sym" x="30" y="30" font-size="18">A</text>', "Logic AND"),
    ('<polygon class="b" points="4,18 46,18 56,30 46,42 4,42"/>', "Connector to the same signal"),
    ('<polygon class="b" points="10,20 50,40 50,20 10,40"/><line class="w" x1="30" y1="30" x2="30" y2="8"/><path class="b" d="M16,10 A14,10 0 0 1 44,10 Z"/>', "Control valve"),
    ('<line class="w" x1="6" y1="22" x2="54" y2="22"/><line class="w d" x1="6" y1="40" x2="54" y2="40"/>', "Analog / logic signal"),
]
KEYHTML = "".join(f'<li><svg viewBox="0 0 60 60" aria-hidden="true">{s}</svg><span>{E(t)}</span></li>' for s, t in KEY)

page = (HERE / "sama_page_template.html").read_text()
page = page.replace("{{FIG1}}", FIG1).replace("{{FIG2}}", FIG2).replace("{{FIG3}}", FIG3).replace("{{KEY}}", KEYHTML)
OUT.write_text(page)
print("wrote", OUT.name)

# standalone SVGs: the page's drawing CSS, resolved to the light theme
css = re.search(r"<style>(.*?)</style>", page, re.S).group(1)
css = re.sub(r"light-dark\((#[0-9a-f]+),#[0-9a-f]+\)", r"\1", css)
for k, v in {"--sheet": "#fbfbf9", "--rule": "#d5d9dd", "--mute": "#5b636b", "--acc": "#d2361f"}.items():
    css = css.replace(f"var({k})", v)
css = "svg text" + css.split("svg text", 1)[1].split(".key")[0]
for name, svg in (("quality_loops_sama.svg", FIG1), ("production_sama.svg", FIG2), ("event_pi_sama.svg", FIG3)):
    svg = svg.replace("<svg ", '<svg xmlns="http://www.w3.org/2000/svg" style="color:#121417;background:#fbfbf9" ', 1)
    svg = svg.replace("</defs>", "</defs><style>" + css + "</style>", 1)
    (HERE / name).write_text('<?xml version="1.0" encoding="UTF-8"?>\n' + svg)
    print("wrote", name)
