# Learning basis weight and moisture control on PM-1

Nine lessons, two to five minutes each. In every one you make a prediction, run it, and compare.

Start the machine and the controller as in the [README](../README.md), and open <http://127.0.0.1:8082/hmi/>. Then run each
lesson from the project folder:

```sh
node tools/lesson.js decoupler
```

It resets every setting, jumps the machine to the design line-up, does the experiment and prints the measurements. Watch
the operator screen meanwhile. You can also do everything by hand from there or the panel. The numbers below came from
running these commands against the bench machine; your run should land close to them.
(They were taken with the Nautilus original of this project. The migrated control has been checked against it; see the README.)

## Four ideas to start with

**Basis weight** is the mass of one square metre of paper, 80 g/m² here. **Moisture** is the percentage of that which is water,
5.5 % here. Tolerances are ±0.8 g/m² and ±0.30 points.

**1. There are two handles.** The thick stock valve sets how much fiber goes in. Dryer steam sets how much water comes out.

**2. Each handle moves both qualities.** The gauge weighs the water with the fiber, so drying the sheet makes it lighter. And
more fiber carries more water into the same dryers, so a heavier sheet comes out wetter.

**3. The gauge is slow.** QT-401 is one sensor head travelling back and forth across the sheet. It averages one pass, posts the
average, and says nothing more for 20 s. In the 3D scene, GAUGE is what it posted and SHEET is the paper right now.

**4. Dead time decides the tuning.** The sheet takes 1.9 s from the last dryer to the gauge, and 10.7 s from the headbox. Add
one whole pass, and the loops really face **21.9 s** for moisture and **30.7 s** for weight. The operator screen shows both.

## Lesson 1: two valves, two qualities

`node tools/lesson.js valves`, then `node tools/lesson.js steam`

All loops are in manual. The first run opens the stock valve by 2 %, the second opens the steam valve by 6 %.
**Predict**: what happens to the quality each valve is *not* responsible for?

| | Basis weight | Moisture |
|---|---|---|
| Stock valve +2 % | +4.58 g/m² | **+1.86 points** |
| Steam valve +6 % | **−1.48 g/m²** | −1.79 points |

The bold ones are the interaction. Six times the moisture tolerance, from a valve that is supposed to set weight.

*In the code*: nothing is controlling here. In `control.fbd`, find "Decoupler and manual stations".

### Lesson 1: where the numbers come from

*In these sections, "offline" means the machine and the control law run together in one process, with no controller. It lands close to
the published figures, not exactly on them. `node tools/explain.js 1` prints the offline figures for lesson 1, and so on to 9;
with no number it does all nine.*

The gauge weighs fiber and water together. Separating them explains all four numbers (offline):

| | Weight | Fiber | Water | Moisture |
|---|---|---|---|---|
| Start | 80.00 g/m² | 75.60 | 4.40 | 5.50 % |
| Stock +2 % | 84.58 | **78.35** | **6.23** | 7.36 % |
| Steam +6 % | 78.52 | **75.60** | **2.92** | 3.71 % |

**Stock valve +2 %** is 55 to 57 % open, or 3.6 % more stock. Fiber rises by the same 3.6 %, 2.75 g/m². The other 1.83 of the 4.58 is
water. The same dryers have more to dry, and what you measure is the small remainder they leave, so a slightly bigger load makes
that remainder about 40 % bigger: +1.86 points.

**Steam valve +6 %** is 60 to 66 % open, which raises the dryer pressure from 306 to about 339 kPa. The hotter dryers take out another
1.48 g/m² of water. That one change is both numbers: −1.79 points, and −1.48 g/m² with the fiber untouched.

**The interaction.** Stock moves moisture by 1.86 / 0.30 = 6.2 times its tolerance. Steam moves weight by 1.48 / 0.8 = 1.9 times. Offline,
both steps together give +2.81 g/m² and only −0.11 points: more weight at nearly the same moisture. That is the decoupler of
lesson 5, done by hand.

**Not quite the gains in lesson 5.** Per 1 % of stock these are 2.29 g/m² and 0.93 points, against 2.207 and 0.889 there. Here the steam
*valve* is fixed; there the *pressure* is. The machine is also not quite linear: closing the stock valve by 2 % gives −4.30 and
−1.74, and the gains in lesson 5 average both directions.

**On the controller**, both runs gave the published figures exactly: +4.58 and +1.86 for the stock valve, −1.48 and −1.79 for the steam.

## Lesson 2: don't chase the gauge

`node tools/lesson.js hold`

All loops in automatic, nothing disturbed. The gauge has a repeatability of 0.25 g/m² and 0.12 points per pass.
**Predict**: is the paper steadier than the readings, or less steady?

The valves keep moving although nothing is wrong. The controller can't tell noise from paper, so it passes some of the noise on:
the sheet wanders over about 0.4 g/m² and 0.4 points. It stays inside tolerance, with no off-spec paper.

**Try**: `node tools/lesson.js hold --set WIC_Kc=0.9`. With three times the gain, the stock valve travels three times as far and the
weight wanders over 1.2 g/m² instead of 0.4. Trying harder made the paper worse. With `--noise 0` nothing moves at all.

*In the code*: `EventPI` in `lib/qcs.st` acts only when `EXEC` is TRUE, once per new reading. A PI that ran continuously on a
held reading would integrate the same old error about forty times.

### Lesson 2: where the numbers come from

**The noise.** Repeatability is one standard deviation: about two thirds of the readings of a perfect sheet fall within ±0.25 g/m² and
±0.12 points of the truth. The moisture tolerance, ±0.30, is only 2.5 of those, so about one reading in 80 looks off-spec with
nothing wrong.

**What one reading does.** 0.25 g/m² light opens the stock valve by 0.32 × 0.25 = 0.08 %. 0.12 points wet asks for 18 × 0.12 ≈ 2 kPa.
Small moves, but there is a new one every 20 s.

**0.4 g/m² and 0.4 points** are the highest minus the lowest over the last 350 s. Offline:

| | Gauge readings | True sheet |
|---|---|---|
| Weight | 1.28 g/m² | **0.38** |
| Moisture | 0.54 points | **0.35** |

So the paper is steadier than the readings. It never gets further than about 0.3 g/m² or 0.22 points from setpoint. With every loop
frozen the true sheet does not move at all, so the controllers make all of the wander, the production loop included: it sets the
speed from the same noisy weight. That is the price of having loops that can correct the real upsets in lesson 7.

**Gain 0.9** is 2.8 times 0.32. Offline, over the last 350 s:

| | Gain 0.32 | Gain 0.9 |
|---|---|---|
| Stock valve travel | 1.4 % | 5.0 % |
| Weight wander | 0.38 g/m² | **1.22** |
| Moisture wander | 0.35 points | 0.57 |

The wander grows a little more than the gain, because 0.9 is also close to unstable and the loop starts chasing its own moves. With the
production loop off as well, weight swings by more than 8 g/m².

At gain 0.9 moisture also gets 0.33 points from setpoint, just outside its ±0.30 tolerance, against 0.22 at gain 0.32. So pushing the
*weight* loop too hard makes a little off-spec paper through *moisture*, with nothing disturbed. Weight itself stays inside, at most
0.66 g/m² away.

On the controller, `node tools/lesson.js hold --set WIC_Kc=0.9` makes 0.17 t of off-spec paper out of 12.15 t, all of it in one moisture
excursion of about 14 s that peaks at the same 0.33 points. At gain 0.32 it makes none.

**Forty times** is the 20 s pass divided by the 0.5 s of the fast loops.

## Lesson 3: the gauge sets the limit

`node tools/lesson.js ringing --speed 5`, then `node tools/lesson.js fastscan --speed 5`

Somebody tuned the moisture loop for the 1.9 s transport delay and forgot the scanner (gain 44, integral 60 s, instead of 18 and
90 s). The moisture setpoint then moves half a point. **Predict**: what does the second run change, if the tuning stays the same?

| | Pass | Moisture swing over the last 350 s |
|---|---|---|
| `ringing` | 20 s | 9.88 points |
| `fastscan` | 8 s | 0.13 points |

Only the scanner changed. A shorter pass took 12 s out of the dead time, and a loop that was out of control became usable.

These two are very sensitive to delay, including the network's, so your numbers will vary more here than anywhere else.
`node tools/closed_loop.js` shows the same experiment with no network at all.

**Try**: keep the 20 s pass and fix the tuning instead: `node tools/lesson.js ringing --speed 5 --set MIC_Kc=18,MIC_Ti=90`.

### Lesson 3: where the numbers come from

**The dead time** is the transport delay plus one whole pass: 1.9 + 20 = 21.9 s for `ringing`, 1.9 + 8 = 9.9 s for `fastscan`. The tuning
was made for 1.9 s.

**The bad tuning.** A gain of 44 is 2.4 times the default 18, and gain / integral time is 0.73 against 0.20, so the integral acts 3.7
times faster. For the half-point change the first step is 44 × 0.5 = 22 kPa, when only about 13 is needed in the end (306 to 319).
The default takes 9. The loop overshoots on its first move and keeps adding before the gauge can report the result.

**9.88 points** is the highest minus the lowest true moisture, not an error from setpoint. Offline it is 10.5: moisture runs from 0.5 to
10.9 %, one cycle about every 105 s. The swing stops growing only because the equipment runs out of range: the steam valve goes from
shut to wide open and the pressure setpoint reaches its 480 kPa limit. The controller does the same: a swing of 9.63 points, the
valve from 0 to 100 % and the setpoint up to 480 kPa.

**0.13 points** is stable, but only just. Offline swing at other gains, integral time 60 s:

| Gain | 20 s pass | 8 s pass |
|---|---|---|
| 32 | 0.01 | 0.01 |
| 40 | 2.11 | 0.02 |
| **44** | **10.5** | **0.43** |
| 50 | 14.9 | 6.8 |

The faster gauge moved the limit; it did not make this good tuning. So close to the limit, a little extra delay matters: with the 8 s
pass, `tools/closed_loop.js` gives 0.18 points with no lag, 0.95 with 0.5 s each way and 6.49 with 1 s. That is also why these runs use
`--speed 5`: at 5x, 0.1 s of real delay is 0.5 s to the process.

**Where the limit is.** Linear theory puts the highest moisture gain at about 35 with the 20 s pass and 43 with the 8 s pass, for this
integral time, no network delay and the speed held. So 44 is far past the first and right at the second. The derivation is in
"How far can the gain go?" in [paper_machine_math.wxmx](paper_machine_math.wxmx), which opens in wxMaxima.

**The better fix** is the tuning in "Try". On the controller, with the 20 s pass, the swing falls to 0.01 points and moisture is in tolerance
for good after 38 s (23 s offline). A faster scanner is worth having once the tuning suits the delay.

## Lesson 4: two good loops can fight

`node tools/lesson.js interaction`

Both loops have sensible tuning. The weight setpoint goes from 80 to 88 g/m². Nobody touches the moisture setpoint.
**Predict**: what does moisture do?

It climbs **1.82 points**, 73 s after the change, and takes 225 s to come back for good. The weight loop did its job, and the
extra fiber carried in extra water. The moisture loop could only react once the gauge had seen it.

Off-spec paper: 2.51 t.

### Lesson 4: where the numbers come from

**The stock move.** The weight controller's gain is 0.32 % of stock per g/m², so an error of 8 opens the valve by 0.32 × 8 = 2.56 % at
once. Each 1 % of stock ends up adding 0.889 points of moisture, so with the steam held still that first step alone would add
about 2.3 points.

**1.82 points** is six times the tolerance. The moisture loop limits the damage, but it starts late:

| Offline, after the change | Moisture | Pressure setpoint |
|---|---|---|
| 0 s | 5.50 % | 306 kPa |
| 20 s | 5.95 % | 306 kPa |
| 40 s | 6.97 % | 308 kPa |
| 60 s | 7.32 % | 324 kPa |
| 100 s | 6.39 % | 347 kPa |
| 200 s | 5.86 % | 344 kPa |

At 40 s moisture is 1.5 points high and the steam has barely moved, because the gauge posts the average of a whole pass.

**73 s** is when the added steam catches up with the added water (62 s offline; it depends partly on where the scanner head is).
**225 s** is the last time moisture leaves 5.2 to 5.8 %. The end is slow because MIC-401 has a 90 s integral time and corrects once
per pass. Weight is in for good after 95 s, so the loop nobody touched takes more than twice as long.

**2.51 t.** Paper is off-spec if either quality is out, so the clock runs for the whole 225 s. The heavier sheet makes about 40 t/h until
the production loop slows the machine: 225 × 40 / 3600 ≈ 2.5 t. Offline, 2.2 of 2.4 t was off on moisture and only 0.9 t on weight,
some of it on both. Most of the bad paper comes from the side effect, not from the change itself.

**On the controller**, a repeat run gave the published figures: 1.82 points at 73 s, back for good after 225 s, 2.51 t.

## Lesson 5: the decoupler

`node tools/lesson.js decoupler`

The same change, with each controller telling the other handle what it is about to do:

```text
stock    = weight controller   + 0.023 × (moisture controller − 306 kPa)
pressure = moisture controller + 14.5  × (weight controller   − 55 %)
```

The second line says: for each 1 % you open the stock valve, add 14.5 kPa of steam now, without waiting for the gauge.
**Predict**: how big is the moisture bump?

| | Two loops | Decoupled |
|---|---|---|
| Worst moisture error | 1.82 points | **0.23 points** |
| Weight inside ±0.8 for good | 95 s | 496 s |
| Off-spec paper | 2.51 t | **4.71 t** |

Moisture never leaves its tolerance. But look at the last row: **the decoupled run made more bad paper**. Without
the decoupler, the extra water also added weight, which carried the sheet to its new weight sooner. With that gone, the weight
loop needs its own, slower time. A decoupler removes interaction, and here the interaction was helping one of the two. Once
it's on, the weight loop can be retuned faster, because it no longer upsets moisture.

**Try**: `node tools/lesson.js decoupler --set WIC_Kc=0.5` makes only 2.05 t, but moisture now peaks at 0.42 points. At 0.7 both are
worse. Can you find settings that beat 2.51 t *and* keep moisture inside 0.30? The integral times count too.

*In the code*: `QualityOutputs` in `lib/qcs.st`. Press DECOUPLE while it runs: nothing jumps, because `TRACK_B` and `TRACK_M`
work out what the controllers must hold for the valves to stay where they are.

### Lesson 5: where the numbers come from

**55 % and 306 kPa** are the design stock valve position and dryer pressure. The decoupler acts only on the deviation from
them, so at design conditions it adds nothing. **14.5 and 0.023** come from four process gains:

| | Weight | Moisture |
|---|---|---|
| Stock +1 % | +2.207 g/m² | +0.889 points |
| Steam +1 kPa | −0.0514 g/m² | −0.0607 points |

- 0.889 / 0.0607 ≈ 14.6, used as 14.5: the kPa that dry out the water brought in by 1 % of stock.
- 0.0514 / 2.207 = 0.023: the stock that replaces the weight dried off by 1 kPa.

[wic_mic_decoupler_math.wxmx](wic_mic_decoupler_math.wxmx), a wxMaxima worksheet, derives both numbers step by step, along with the
WIC-401 and MIC-401 gains.

Example: 80 to 88 g/m² is an error of 8, so the first stock move is 0.32 × 8 = 2.56 %. The decoupler adds 14.5 × 2.56 ≈ 37 kPa
at once, 306 to 343.

**Why the weight loop slows down.** The added steam takes off water weight, so 1 % of stock is now worth
2.207 − 14.5 × 0.0514 ≈ 1.46 g/m². The same tuning is a third weaker, and `WIC_Kc=0.5` (about 0.32 × 1.5) makes up for it.

**Why 496 s and 4.71 t.** "For good" is the *last* time weight leaves the 87.2 to 88.8 band. Offline, the decoupled run first gets
there after 111 s, then drifts out again from 180 to 486 s, peaking near 88.96. That is only 0.16 over the limit, but every tonne
counts as off-spec. The controller confirms it: in at 122 s, out again from 192 to 502 s, peak 88.96, 4.78 t. Offline, the two-loop
run peaks near 88.63 and just stays inside; its off-spec paper is mostly moisture.
At 38.4 t/h the machine makes 0.64 t a minute, so 2.51 and 4.71 t are about 4 and 7½ minutes.

## Lesson 6: the wrong pairing

`node tools/lesson.js swapped`, then `node tools/lesson.js natural`

Steam changes weight and stock changes moisture, so why not pair them that way? In both runs the stock gets 0.15 % thinner.
**Predict**: does the swapped machine hold its setpoints?

| After 1500 s | Basis weight | Moisture |
|---|---|---|
| Right pairing | 80.0 g/m² | 5.50 % |
| Swapped | **72.9 g/m²** | **13.1 %** |

The swapped machine drifts away slowly and never comes back. Each loop, tested alone, works. With both closed, each one's
correction upsets the other by more than it fixes. The relative gain says so in advance: it is 1.5 for the right pairing and
therefore −0.5 for the swapped one, and a negative relative gain means closing the other loop reverses the direction of yours.
No tuning can fix that.

### Lesson 6: where the numbers come from

**The dip.** 3.5 to 3.35 % is 4.3 % less fiber. The cure is about 4.5 % more stock flow, 55 to 57.5 % on the valve, with the steam
back at 306 kPa. It happens 150 s into the 1500 s run. Offline, the right pairing ends at 57.5 % and 306 kPa, the swapped one at
47.6 % and 118 kPa: both handles went the wrong way.

**The spiral.** The sheet is light, so the weight loop cuts steam to leave water in it. Now it is wet, so the moisture loop cuts
stock, which makes it lighter still. 72.9 g/m² and 13.1 % are not a resting place; a longer run would be worse.

**The relative gain**, from the gains in lesson 5:

```text
interaction   = (0.0514 × 0.889) / (2.207 × 0.0607) = 0.341
right pairing = 1 / (1 − 0.341) = 1.52
swapped       = 1 − 1.52        = −0.52
```

- **1.5**: closing the other loop cuts your handle's effect to about two thirds, in the same direction.
- **−0.5**: the direction reverses. Alone, 1 % more stock makes the sheet 0.889 points wetter. With weight held by steam, the
  extra 2.207 g/m² calls for 43 kPa, which takes out 2.61 points: 1.72 *drier*. And 0.889 / −1.72 = −0.52.

**What the 1.52 is made of.** Of the 2.207 g/m² that 1 % of stock adds, 1.455 is fiber and 0.752 is the water that comes with it. With
moisture held, only the fiber is left, so the relative gain is 2.207 / 1.455 = 1.52. That is also the 1.46 g/m² the decoupler leaves
the weight loop in lesson 5. [paper_machine_math.wxmx](paper_machine_math.wxmx) derives it.

Tuning changes how hard a loop pushes, not which way, so slower tuning only slows the drift.

**On the controller**, a repeat run gave the published figures: 80.00 g/m² and 5.50 % with the right pairing, 72.85 g/m² and 13.09 %
swapped. The valve and pressure ended at 57.5 % and 306 kPa, and at 47.4 % and 117 kPa.

## Lesson 7: where you measure decides how fast you recover

`node tools/lesson.js header`, `felt`, `dilution`

Three upsets, with the decoupler on. **Predict** which is worst for moisture, and which is over soonest.

| Upset | Who sees it first | Worst moisture | Worst weight | Off-spec |
|---|---|---|---|---|
| Steam header sags 170 kPa | PIC-301, at once | 1.30 points | 1.17 g/m² | 0.75 t |
| Press felt plugs, −2 points of dryness | only the gauge | 2.90 points | 2.65 g/m² | 3.15 t |
| Stock diluted 3.5 to 3.3 % | only the gauge | 1.86 points | 6.76 g/m² | 3.72 t |

The header sag is a big upset, but a fast pressure loop with its own transmitter catches it. That is why MIC-401 moves a pressure
*setpoint* and not the steam valve: a cascade. The other two travel all the way to the gauge before anyone knows. Notice the
steam valve after the header sag, though: it went from 60 to about 87 %. A bit more sag and there would be nothing left to give.

**Try**: `node tools/lesson.js header --set Dist_Hood=40`. With a humid hood as well, the steam valve reaches 99 %, the STEAM LIMIT
lamp comes on, and off-spec paper triples to 2.5 t.

### Lesson 7: where the numbers come from

**The upsets.** Two points less dryness, 43 to 41 %, is 1.33 to 1.44 kg of water per kg of fiber: 8.5 % more to dry. Stock at 3.3
instead of 3.5 % is 5.7 % less fiber.

**What control is worth.** The same upsets with the valves held (`tools/test_model.js`):

| Upset | Moisture, valves held | With control |
|---|---|---|
| Header | 8.06 points | 1.30 |
| Felt | 3.43 | 2.90 |
| Dilution | −2.7 | 1.86, too dry |

The header sag would be the worst by far. PIC-301 looks every 0.5 s and, offline, has the valve at 82 % within 10 s. The felt's peak is
nearly over before the first correction from the gauge takes hold.

**Weight.** For header and felt the error is water: weight = fiber / (1 − moisture), and 75.6 / (1 − 0.084) ≈ 82.5. Dilution is
missing fiber, and its 6.76 is slightly *worse* than the 6.6 with valves held, because the production loop speeds the machine up
to make its tonnes and stretches the sheet thinner.

**The steam valve.** Pressure is roughly header × opening, less 24 kPa lost to condensing steam. Before: 550 × 60 % − 24 = 306.
After: 380 × 87 % − 24 ≈ 306. Fully open it needs a header of 330 kPa, so the largest sag it can absorb is about 220 kPa.

**The humid hood.** `--set` applies it from the start of the run, 150 s before the sag, and off-spec paper is counted from there.
Offline, 1.57 of 2.44 t is made before the header moves. The sag itself costs 0.86 t, against 0.66 t with a normal hood.
On the controller it is 1.61 of 2.46 t before the sag, and 0.85 t after it against 0.75 t.

## Lesson 8: a sheet break

`node tools/lesson.js break`

The web parts and is threaded again five minutes later. The gauge sees nothing meanwhile. **Predict**: what should the two
quality loops do while there is no sheet?

They hold, because no pass is posted, and without one `EventPI` doesn't act. But the dryers keep their steam pressure with nothing
to dry, so they take hardly any steam and the cylinders heat up. The first readings after THREAD are 15.4 %, then 6.9, 3.6 and
2.7 %: first the wet paper that was sitting in the dryers, then paper dried too much. The hot cylinders do a little of that. Most of
it is the moisture loop, which answers the 15.4 % with a lot more steam when that paper has already gone. It takes 412 s
until moisture is back in tolerance for good, and it costs 4.4 t.

*In the code*: `sequence.sfc` for the steps, and `PASS_DT` in `ScanClock`. After five minutes without a reading, an unlimited
integral step would throw the valve to its stop, so the time is capped at two passes.

### Lesson 8: where the numbers come from

**The empty dryers.** The middle cylinders go from 138 to about 144 °C. With nothing to dry, the steam condensed falls from 969 kg/min to
almost none, so in this model the dryers hold their pressure but take hardly any steam. The valve settles near 55 %, because
the 24 kPa lost to condensing steam is gone: 306 / 550 = 55.6 %.

**The readings.** Each is a 20 s average, so it describes paper that has already gone. The target is 5.5 %.

**The hot cylinders are the smaller part of the over-drying.** You can see it on the controller by all but freezing the quality
loops: `node tools/lesson.js break --set MIC_Kc=0.001,WIC_Kc=0.001`. The cylinders are just as hot at THREAD, about 144 °C:

| Measured on the controller | Normal loops | Loops all but frozen |
|---|---|---|
| First readings | 16.3, 7.1, 3.6, 2.7 % | 16.2, 7.3, 6.1, 5.4 % |
| Lowest true moisture | **2.68 %** | **5.35 %** |
| Highest pressure setpoint | 429 kPa | 306 kPa |
| Highest steam valve | 100 % | 60 % |
| Moisture back for good | 411 s | 80 s |
| Off-spec paper | 4.31 t | 6.82 t |

Most of the over-drying is MIC-401 reacting to the first reading: 18 kPa per point × about 10 points ≈ 180 kPa more. The decoupler
takes some of that back, but the setpoint still jumps from about 302 to 429 kPa. Freezing the loops is no cure, as the last row
shows: nothing corrects the weight, and it ends at 76.9 g/m².

**412 s and 4.4 t** are the same fact: 412 s × 38.4 t/h / 3600 ≈ 4.4 t. Nearly everything made in that time is off-spec. Both depend on
where the scanner head is when the web returns: offline, 345 to 410 s and 4.1 to 6.6 t.

**The two-pass cap.** The first reading comes about 340 s after the one before. The integral step is gain × error × time / integral
time: 173 × 340 / 90 ≈ 650 kPa uncapped, more than the whole 60 to 480 range, and 173 × 40 / 90 ≈ 77 kPa capped. The cap does not limit
the proportional kick.

## Lesson 9: a grade change

`node tools/lesson.js grade`

Everything at once: 80 to 64 g/m², 5.5 to 6.0 % moisture, 38.4 to 34 t/h. **Predict**: which of the three is slowest?

Production is: the speed is still climbing half an hour later, because SIC-401 works through the weight loop and has to be much slower
than it. Weight is back in tolerance for good after 920 s. It costs 5.8 t. Every mill has this problem, and "how
fast can we change grade" is where the money is.

**Now it's yours.** Beat 5.8 t with `--set`. Two steps to start from:

| `node tools/lesson.js grade` with | Off-spec |
|---|---|
| nothing | 5.8 t |
| `--set ScanPeriodSP=10` | 3.7 t |
| `--set ScanPeriodSP=10,WIC_Kc=0.6,WIC_Ti=60` | 1.5 t, but moisture misses by 2.8 points on the way |

The tighter weight loop brings most of the improvement, and would even with the 20 s pass. The faster scanner shortens the dead
time, which cuts the off-spec paper further and keeps the moisture miss smaller. Can you get under 1.5 t? Use `--noise 0` to judge
the tuning, then put the noise back to see if it survives.

### Lesson 9: where the numbers come from

**The speed.** Production = weight × speed × 8 m × 60 / 1,000,000. Making 34 t/h at 64 g/m² takes about 1107 m/min: fewer tonnes, but a
*faster* machine. SIC-401 first goes the wrong way. It sees 4.4 t/h too much and takes off 16 × 4.4 ≈ 70 m/min, then has to climb
back past 1000 with a 240 s integral time.

**920 s** is again the last time weight leaves its band, 63.2 to 64.8. Offline it first gets there after about 265 s. The rising speed
keeps thinning the sheet, so it then sits on the lower limit (lowest about 62.95) and noise tips it in and out. Without noise it is
in for good after 700 to 735 s.

**5.8 t** is about 10½ minutes at 33 t/h, nearly all of it off on weight. Moisture is back after about 3 minutes.

**The tuning table**, offline with noise, for several positions of the scanner head:

| Settings | Off-spec |
|---|---|
| Default | 5.3 to 6.1 t |
| 10 s pass | 3.6 to 3.7 t |
| 10 s pass, gain 0.6, integral 60 s | 1.3 to 1.6 t |
| 20 s pass, gain 0.6, integral 60 s | 2.1 to 2.8 t |

The same four on the controller, one run each. The last row is `node tools/lesson.js grade --set WIC_Kc=0.6,WIC_Ti=60`:

| Settings | Off-spec | Weight in for good | Moisture misses by |
|---|---|---|---|
| Default | 5.95 t | 919 s | 1.12 points |
| 10 s pass | 3.60 t | 796 s | 1.11 |
| 10 s pass, gain 0.6, integral 60 s | 1.41 t | 191 s | 2.94 |
| 20 s pass, gain 0.6, integral 60 s | 2.60 t | 401 s | 3.96 |

The last row of each table shows that the tighter tuning gives most of the improvement even at 20 s; the faster scanner adds the rest and makes the
moisture miss smaller. That miss comes from the size of the move: 0.6 × 16 ≈ 10 % of stock takes 14.5 × 9.6 ≈ 140 kPa of steam with
it, and the two do not reach the sheet together. Even with the 10 s pass it peaks near 9 % moisture (8.94 % on the
controller) and stays past the 8 % too-wet limit for about 30 s, so 1.5 t may not be a safe answer on a real machine. Most of what is left is moisture, so look at the steam side next: `D21`, `MIC_Kc` and `MIC_Ti`.

## Where to go next

- Tune by hand: set `Decouple` on, step the setpoints from the screen, and adjust gain and integral until you like it.
- Chapter 3 has the derivations: the model in 3.2, the scanner's dead time in (3.23), the decoupler in (3.26) and (3.27), and
  a model predictive controller, which this project doesn't have.
- <https://apmonitor.com/apps/paper-machine/> is the interactive version of the same machine.

## How close this is to the chapter

| | Chapter | Here |
|---|---|---|
| Lesson 1, stock +2 % | +4.58 g/m², +1.86 | +4.58, +1.86 |
| Lesson 4, moisture peak | +1.80 points | +1.82 |
| Lesson 4, off-spec | 2.38 t | 2.51 t |
| Lesson 5, moisture peak | 0.23 points | 0.23 |
| Lesson 5, off-spec | 4.54 t | 4.71 t |
| Lesson 6, swapped, after 1500 s | 72.8 g/m², 13.12 % | 72.9, 13.1 |
| Lesson 3, 20 s pass | 8.72 points | 9.88 (8.79 with no network) |
| Lesson 3, 8 s pass | 0.12 points | 0.13 (0.18 with no network) |
| Lesson 8, first readings after THREAD | 9.70 %, then 4.49 % | 15.4, 6.9, 3.6, 2.7 % |
| Lesson 9, off-spec | 4.32 t (3.05 to 5.08 with other noise) | 5.8 t |

The last two differ most. Both depend on the gauge noise and on where the scanner head is when the change happens: with the network
taken out, this model makes 4.2 to 6.1 t in lesson 9.
