package runtime

import (
	"context"
	"reflect"
	"time"

	"github.com/brooksg44/cuttle/compile"
	"github.com/joyautomation/nautilus/io"
)

// Drive couples the engine's points to a field driver until ctx ends. The
// interface is nautilus's io.Driver, so its Modbus, EtherNet/IP and OPC UA
// drivers fit. Inputs are polled every period and raise events only on
// change; outputs are written when they change, and once more, at their init
// values, on the way out. onErr (may be nil) hears each new driver error.
func (e *Engine) Drive(ctx context.Context, d io.Driver, period time.Duration, onErr func(error)) {
	var last map[string]any
	lastErr := ""
	report := func(err error) {
		msg := ""
		if err != nil {
			msg = err.Error()
		}
		if msg != lastErr && err != nil && onErr != nil {
			onErr(err)
		}
		lastErr = msg
	}
	write := func(force bool) error {
		out := e.Outputs()
		if !force && reflect.DeepEqual(out, last) {
			return nil
		}
		if err := d.WriteOutputs(out); err != nil {
			return err // last is unchanged, so the next pass retries
		}
		last = out
		return nil
	}
	tick := time.NewTicker(period)
	defer tick.Stop()
	for {
		in, err := d.ReadInputs()
		if err == nil {
			for name, v := range in {
				e.mu.Lock()
				p := e.points[compile.Key(name)]
				e.mu.Unlock()
				if p != nil && p.Role == Input {
					if x := e.SetPoint(name, v); x != nil {
						err = x
					}
				}
			}
		}
		if werr := write(false); err == nil {
			err = werr
		}
		report(err)
		select {
		case <-ctx.Done():
			e.halt()
			report(write(true))
			return
		case <-tick.C:
		}
	}
}
