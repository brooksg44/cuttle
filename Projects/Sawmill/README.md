# Sawmill lumber sorter: Open Industry Project + cuttle

Boards of 8, 10, 12 and 16 ft leave a saw, are measured, and are sent to the rack for their length. The line is simulated in
**Open Industry Project (OIP)** and controlled over Modbus TCP by **IEC 61499** function blocks running in cuttle. It is a
migration of the Nautilus (IEC 61131-3) project of the same name; the scene, the I/O map and the way the line behaves are unchanged.

## The line

```text
                 B0..B3 scanner        B4 entry      B5            B6            B7
 SAW ==> M0 cross transport ==> rolls ==> [ ] ==> M1 main transport =============================>
                                         |          |             |             |
                                       M2 8 ft    M3 10 ft      M4 12 ft      M5 16 ft
                                         v          v             v             v
                                      B8 rack    B9 rack      B10 rack      B11 rack
```

The scanner stands five boards before the entry, so the controller has to remember lengths: a queue of five, whose oldest entry is
the board to sort next. One board is sorted at a time. An 8 ft board leaves at the entry; a longer one rides the main transport to
its lane. The cross transport stops feeding when five boards are between the scanner and the entry.

| Button | What it does |
|---|---|
| CONTROL ON, CONTROL OFF | Switch control. Off also stops the run, but a board being sorted is finished |
| START, PAUSE | Feed boards, or stop feeding. The board being sorted is finished |
| E-STOP | Stops everything and forgets the queue; the simulated line scraps its boards |
| CLEAR E-STOP | Works once the E-stop is released. Then CONTROL ON and START |

## Run it

**With OIP**:

1. Open the `oip` folder as a project in OIP. In *Simulation > PLC Controllers*, PLC1 should be the Modbus TCP server on port 5020.
   Press Play.
2. `cuttle run cuttle`
3. Press **CLEAR E-STOP**, **CONTROL ON** and **START** on the panel. The clear is needed if the E-stop latched before the first
   reading arrived; it does no harm otherwise.
4. The function blocks, running live, are at <http://127.0.0.1:8083>.

If OIP is on another computer, change `host:` in `cuttle/modbus_manifest.yaml`.

**Without OIP**, a stand-in runs the same line on this computer:

```sh
node tools/oip_server.js --log 5 &
cuttle run cuttle
curl "http://127.0.0.1:5021/press?id=s5"     # clear e-stop
curl "http://127.0.0.1:5021/press?id=s1"     # control on
curl "http://127.0.0.1:5021/press?id=s3"     # start
```

## The program

Nothing runs on a cycle. A block runs when a switch, a sensor or another block has news, so an idle line does no work.

| Block | What it does | Was, in Nautilus (`sorter_ld.ld`, `sorter_st.st`) |
|---|---|---|
| `Buttons` in `panel.fb` | one event per press | the pulse rungs |
| `ControlPower` | control on/off and the e-stop latch | `controlon`, `estopset`, `estopclear`; steps 1 to 4 |
| `RunControl` | start and pause | `running`, `runready`; steps 50 to 52 |
| `BoardSensors` in `sorter.fb` | a board measured, arrived, at its lane, stored | the pulse rungs, `stored` |
| `LengthQueue` | the last five lengths | `lib/length_queue.st` |
| `Sorter` | the sorting chart | `sortidle` to `sortdecide`; steps 100 to 109 |
| `CrossTransport` | the board count and M0 | `leftcross`, `crosscount`, `cross` |

`app.fb` says which block is wired to which, and `types.st` holds the structures on the wires. The original had the controller
twice, in ladder and in Structured Text, with a selector. There is one here, so `LanguageSelect` is gone.

### What differs from the original

- **It decides at once.** The original needed one 20 ms scan between a board arriving and its motor starting.
- **Coincidences within one 20 ms poll.** The sensors are handled before the panel. A board measured in the same poll as CONTROL ON
  or CONTROL OFF, or one that arrives in the same poll as CLEAR E-STOP, is treated as if it came first. If a board is stored and the
  next arrives in the same poll, the next is sorted; the original missed it.
- **START with control off** does nothing. In the original, the RUNNING lamp could light for one scan.

### Known problem, kept from the original: PAUSE can missort

While paused, the feed stops but boards already past the scanner go on being sorted. The queue only moves when a board is
measured, so its oldest entry then names a board that is already gone, and the next ones go to the wrong racks. In simulation,
pausing cost one to three boards each time. The *missorted* count in the sorter's Inspector shows it.

The cure would be to pick the entry by the number of boards waiting, not always the fifth. That changes how the line behaves, so it
is left as it was. An e-stop doesn't have this problem, because the line is scrapped with the queue.

The scanner's *Easy* mode in the Inspector does not work with this controller, nor with the original: the queue is always read five
boards back, so the first board waits for ever.

## Checks

```sh
cuttle test cuttle                       # the acceptance tests, in virtual time
node tools/test_line.mjs                 # closed loop: the real controller and the scene's own line, over Modbus
node tools/test_line.mjs --estop 25      # the same, with an e-stop on the way
node tools/test_line.mjs --pause 25      # shows the problem above, so it reports FAIL
```

`cuttle/sawmill_test.yaml` holds the original's 16 tests, `cuttle/events_test.yaml` what is particular to events. `test_line.mjs`
uses its own ports and a copy of the controller, so it can run beside a live line.

`tools/build_scene.py` and `tools/build_sorter_part.py` write the OIP scene and the sorter part's manifest.

MIT, see [LICENSE](LICENSE) and [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
