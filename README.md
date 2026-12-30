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
plant on two devices. `-template minimal` gives you a blinking lamp.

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
`READ_x`/`WRITE_x` for points of type `BOOL INT DINT UINT REAL LREAL TIME STRING`.
Most are written in cuttle itself: [stdlib/events.fb](stdlib/events.fb).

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

Also `send: [inst.EVENT]`, `fault: "text"`, and the matchers `gt ge lt le near`.

## Other commands

| | |
|---|---|
| `cuttle build` | a self-contained controller: this binary with the project inside |
| `cuttle graph [-type T]` | Mermaid: a network, or a block's execution control chart |
| `cuttle export` / `import` | IEC 61499-2 `.fbt` XML for basic and composite types |

## VS Code

[editors/vscode](editors/vscode) adds errors as you type, navigation,
completion, live diagrams of networks and execution control charts, live values
beside the source, and your tests in the Testing view. It isn't on the
Marketplace; build and install it with:

```sh
cd editors/vscode && npm install && npm run package
code --install-extension cuttle-iec61499.vsix
```

It claims `.fb` files only, so it sits alongside nautilus's extension. Other
editors can use the same language server, `cuttle lsp`.

## API and safety

`GET /api/state`, `/api/network`, `/api/stream` (SSE), `/healthz`.
`POST /api/point {"name","value"}` writes setpoints only, and `POST /api/event
{"name"}` sends only events listed under `server.events`. Set `CUTTLE_TOKEN` to
require a bearer token on writes. Reads are open.

An algorithm error, an event storm or a chart that never settles halts the
device and returns its outputs to their `init` values; so does a clean shutdown.
A crash or power loss can't. This is not a safety system.

## Extending it in Go

- **Field I/O:** `Engine.Drive` takes nautilus's `io.Driver` interface. The
  manifest can't select a driver yet, so this needs a small Go program.
- **Service blocks:** declare a type with `SERVICE END_SERVICE` and bind it with
  `runtime.Register`.

```
lang/ parser   compile/ checks, ST   runtime/ engine, services, drivers
stdlib/ blocks   project/ manifest   link/ device links   acceptance/ tests
server/ API, dashboard   fbt/ XML   cmd/cuttle/ CLI   examples/ templates
lsp/ language server   editors/vscode/ extension
```

## Not here yet

Adapters, subapplications, simple function blocks, in-out variables, online
reconfiguration, retained setpoints, and field drivers from the manifest. `.fbt` files round-trip through cuttle but haven't been tried
in 4diac. No conformance to the standard is claimed.

Apache-2.0.
