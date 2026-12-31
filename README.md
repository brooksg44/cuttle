# cuttle

**IEC 61499, built like software.** Event-driven, distributed function blocks as
plain text: diffable, tested on a virtual clock, shipped as one binary.

cuttle is a companion to [nautilus](https://github.com/joyautomation/nautilus),
which does this for IEC 61131-3. It keeps the same workflow and uses nautilus's
Structured Text compiler for algorithms, so the ST dialect is the same. It is an
independent project, not affiliated with Joy Automation.

![The dashboard running the tank example](docs/dashboard.png)

| | nautilus (61131-3) | cuttle (61499) |
|---|---|---|
| A block runs | every scan | when an event reaches it |
| Shared state | a tag store | none; data travels on connections, with events |
| Unit of deployment | a controller and its tasks | an application, mapped onto devices |
| Sources | `.st` `.ld` `.fbd` `.sfc` | `.fb` (algorithms in ST) |
| Manifest | `nautilus.yaml` | `cuttle.yaml` |
| Commands | `naut new check test run build` | `cuttle new check test run build` |

## Start

```sh
go install ./cmd/cuttle      # from this repo; needs Go 1.24+
cuttle new my-tank
cd my-tank
cuttle test
cuttle run                   # http://localhost:8499
```

`cuttle new` gives you a tank with a pump controller, an alarm and a simulated
plant on two devices. `-template minimal` gives you a blinking lamp, and
`-template modbus` a pump on a Modbus TCP device.

## The language

The IEC 61499-1 textual syntax, any number of declarations per `.fb` file:

```
FUNCTION_BLOCK PumpCtl
EVENT_INPUT  START; STOP; REQ WITH LEVEL, HI, LO; END_EVENT
EVENT_OUTPUT CNF WITH RUN; END_EVENT
VAR_INPUT    LEVEL, HI, LO : REAL; END_VAR
VAR_OUTPUT   RUN : BOOL; END_VAR
EC_STATES
  OFF;
  READY   : Halt -> CNF;              // run an algorithm, then emit
  PUMPING : Go -> CNF;
END_STATES
EC_TRANSITIONS
  OFF     TO READY   := START;        // on an event
  READY   TO PUMPING := REQ [LEVEL >= HI];   // on an event, if
  PUMPING TO READY   := [LEVEL <= LO];       // on any event, if
END_TRANSITIONS
ALGORITHM Go IN ST:   RUN := TRUE;  END_ALGORITHM
ALGORITHM Halt IN ST: RUN := FALSE; END_ALGORITHM
END_FUNCTION_BLOCK
```

Composite blocks and the `APPLICATION` use `FBS`, `EVENT_CONNECTIONS` and
`DATA_CONNECTIONS`; see [examples/tank/app.fb](examples/tank/app.fb). `.st` files
in the project hold `TYPE`s, `FUNCTION`s and 61131-3 `FUNCTION_BLOCK`s that
algorithms may use.

How it executes:

- Each resource has one first-in, first-out event queue. A block finishes
  reacting to an event before the next is delivered.
- `WITH` governs data. An input is sampled only by an event that lists it; an
  output reaches its connections only when an event listing it is emitted.
- Transitions are tried in source order. An event is spent by the first one
  taken; only transitions without an event can follow.

**Built in:** `E_RESTART E_CYCLE E_DELAY E_SPLIT E_MERGE E_REND E_PERMIT E_SELECT
E_SWITCH E_DEMUX E_SR E_RS E_D_FF E_R_TRIG E_F_TRIG E_CTU`, and
`READ_x`/`WRITE_x` for points of type `BOOL INT DINT UINT UDINT REAL LREAL TIME
STRING`.
A structure in a `.st` file gives you `READ_Name` and `WRITE_Name` as well: with
`PREFIX := 'U1_'`, field `Speed` is the point `U1_Speed`, and fields that change
together arrive as one event. Most blocks are written in cuttle itself: [stdlib/events.fb](stdlib/events.fb).

## Distribution

`mapping:` in `cuttle.yaml` says which device runs each block. The application
doesn't change:

```sh
cuttle run                   # every device in one process
cuttle run -device PLANT     # or one process each, on one machine or several
cuttle run -device CTRL
```

A connection that crosses devices becomes a TCP link. An event and the data
published with it travel in one message, so an event never arrives ahead of its
data. Know these before relying on it:

- **At most once.** While a link is down, events are dropped and counted, never
  queued: replaying old commands into a plant is worse than losing them.
- **On connecting, a device sends current values but no events.** A block on a
  restarted device doesn't react until its next event. If it must resynchronise,
  send it one periodically with an `E_CYCLE`.
- Both ends must have identical sources, or the link is refused.
- Links have **no authentication or encryption**. Keep them on a trusted network.

## Modbus TCP

Give a device a `driver:` in `cuttle.yaml`:

```yaml
devices:
  - name: PLC
    driver:
      type: modbus
      manifest: modbus_manifest.yaml
      scan-rate: 100ms
```

The register map is in nautilus's format, and nautilus's driver does the
talking, so a nautilus project's `modbus_manifest.yaml` works as it is:

```yaml
sources:
  - { id: rtu, host: 192.168.1.2, port: 502, unitid: 1, timeout: 1s }
tags:
  - { name: Level,   source: rtu, table: input, address: 0, format: uint16, scale: 0.1 }
  - { name: PumpRun, source: rtu, table: coil,  address: 0, format: bool, writable: true }
```

Every tag is then a point: use it with `READ_x(POINT := 'Level')`. List it under
`points:` only to add a unit, description or init value. Long lists can go in
files of their own: `point-files: [tags/io.yaml]`. Addresses are 0-based:
40001 on a datasheet is holding 0. `cuttle check` validates it all offline.

- **An input raises an event only when it changes.** A noisy analog value changes
  on nearly every poll, so filter it if that is too often.
- **`<id>__Online`** (BOOL) and **`<id>__Outages`** (DINT) are points too. While a
  device is unreachable its inputs hold their last value, marked stale on the
  dashboard. Logic must watch `__Online` itself; the template shows how.
- **On a clean stop or a fault, outputs are written to their `init` values.** On a
  stop, cuttle waits up to 2 s for the device to accept them and says so if it
  didn't. If cuttle crashes or the network fails, it can't: use the device's own
  watchdog, with `rewrite: 1s` on a tag to keep it fed.
- **`cuttle run` connects for real**, from your laptop too. `cuttle run -no-io`
  doesn't, and tests never do.

Without hardware, `naut modbus serve --manifest modbus_manifest.yaml` stands in
for the device.

## Tests

```yaml
tests:
  - name: the alarm needs three unbroken seconds
    steps:
      - given: { AlarmSP: 40.0 }       # write points
        advance: 2999ms                # virtual time
        expect: { HighAlarm: false }
      - advance: 1ms
        expect: { HighAlarm: true, tank.LEVEL: { near: 50.0, tol: 1.0 } }
        states: { ctl: "OFF" }         # execution control state
        events: { alarm.CHG: 1 }       # occurrences during this step
```

Also `send: [inst.EVENT]`, `until: 60s` (advance until `expect` holds, or fail),
`always: {…}` (must hold throughout the step), `fault: "text"`, and the matchers
`gt ge lt le near`.

## Other commands

| | |
|---|---|
| `cuttle build` | a self-contained controller: this binary with the project inside |
| `cuttle graph [-type T]` | Mermaid: a network, or a block's execution control chart |
| `cuttle export` / `import` | IEC 61499-2 `.fbt` XML for basic and composite types |

## VS Code

[editors/vscode](editors/vscode) adds errors as you type, navigation,
completion, live values beside the source, and your tests in the Testing view.

**Edit visually** with *cuttle: Open Visual Editor*, the diagram button above a
`.fb` file: drag blocks and states, wire pin to pin, set parameters, and change
charts, algorithms and interfaces. Each change is a small edit to the text, so
diffs stay readable and comments stay put. Positions are kept in an `(* @layout *)`
comment, written only once you move something.

 It isn't on the
Marketplace; build and install it with:

```sh
cd editors/vscode && npm install && npm run package
code --install-extension cuttle-iec61499.vsix
```

It claims `.fb` files only, so it sits alongside nautilus's extension. Other
editors can use the same language server, `cuttle lsp`.

## Operator screens

`/` always shows the blocks running. For an operator's page, name a folder of
plain web files, and it is served at `/hmi/`, with a link from the block view:

```yaml
server:
  hmi: hmi        # needs hmi/index.html
```

A page can load `/hmi.css` and `/hmi.js`, which give it live values, writes,
trends and number entries with no build step; [server/hmi.js](server/hmi.js)
starts with how to use it, and the [compressor station](Projects/Compressor-Station/cuttle/hmi/index.html)
and [paper machine](Projects/PaperMachine/cuttle/hmi/index.html) are full examples. `cuttle build` takes the folder along.

## API and safety

`GET /api/state`, `/api/network`, `/api/stream` (SSE), `/healthz`.
`POST /api/point {"name","value"}` writes setpoints only, and `POST /api/event
{"name"}` sends only events listed under `server.events`. Set `CUTTLE_TOKEN` to
require a bearer token on writes. Reads are open.

An algorithm error, an event storm or a chart that never settles halts the
device and returns its outputs to their `init` values; so does a clean shutdown.
A crash or power loss can't. This is not a safety system.

## Extending it in Go

- **Field I/O:** `Engine.Drive` takes nautilus's `io.Driver` interface, so its
  other drivers fit too, with a small Go program. The manifest offers only Modbus.
- **Service blocks:** declare a type with `SERVICE END_SERVICE` and bind it with
  `runtime.Register`.

```
lang/ parser   compile/ checks, ST   runtime/ engine, services, drivers
stdlib/ blocks   project/ manifest   link/ device links   acceptance/ tests
server/ API, dashboard   fbt/ XML   cmd/cuttle/ CLI   examples/ templates
lsp/ language server   editors/vscode/ extension
```

## Migrated projects

[Projects](Projects) holds three complete nautilus projects moved to IEC 61499: a
two-unit gas [compressor station](Projects/Compressor-Station), a
[paper machine](Projects/PaperMachine) and a [sawmill lumber
sorter](Projects/Sawmill). Each README has a map from the old programs to the
new blocks.

## Not here yet

Adapters, subapplications, simple function blocks, in-out variables, online
reconfiguration, retained setpoints, and field drivers other than Modbus in the manifest. `.fbt` files round-trip through cuttle but haven't been tried
in 4diac. No conformance to the standard is claimed.

Apache-2.0.
