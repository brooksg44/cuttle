package runtime

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/joyautomation/nautilus/io"
)

// Prime waits for d's first inputs, up to wait, and puts them in the point
// table before the application starts, so that its first reactions are to the
// plant and not to init values. Call it before Run.
func (e *Engine) Prime(ctx context.Context, d io.Driver, device string, wait time.Duration) error {
	if r, ok := d.(io.InputsReadier); ok {
		for end := time.Now().Add(wait); !r.InputsReady() && time.Now().Before(end) && ctx.Err() == nil; {
			time.Sleep(10 * time.Millisecond)
		}
	}
	in, err := d.ReadInputs()
	if err != nil {
		return err
	}
	return e.setInputs(device, in)
}

// Drive couples device's points to a field driver until ctx ends. The
// interface is nautilus's io.Driver, so its drivers fit. Inputs raise events
// only on change. On the way out the engine halts, and the outputs' init
// values are written; with a driver that can confirm delivery, Drive waits up
// to two seconds for it. onErr (may be nil) hears each new error.
func (e *Engine) Drive(ctx context.Context, d io.Driver, device string, period time.Duration, onErr func(error)) {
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
	if g, ok := d.(io.PlainGated); ok {
		g.PlainWriteGate()
		g.SetWriteGate(e.Alive)
	}
	begin, _ := d.(io.ScanBeginner)
	asks, _ := d.(io.OutputsRequester)
	tick := time.NewTicker(period)
	defer tick.Stop()
	for {
		if begin != nil {
			begin.BeginScan()
		}
		in, err := d.ReadInputs()
		if err == nil {
			err = e.setInputs(device, in)
		}
		out := e.Outputs(device)
		if asks != nil && asks.OutputsWanted() || !reflect.DeepEqual(out, last) {
			if werr := d.WriteOutputs(out); werr != nil {
				err = errors.Join(err, werr) // last is unchanged, so the next pass retries
			} else {
				last = out
			}
		}
		report(err)
		select {
		case <-ctx.Done():
			e.halt()
			report(e.release(d, device))
			return
		case <-tick.C:
		}
	}
}

// release writes the init values of device's outputs.
func (e *Engine) release(d io.Driver, device string) error {
	out := e.Outputs(device)
	s, ok := d.(io.SafeWriter)
	if !ok {
		return d.WriteOutputs(out)
	}
	if b, ok := d.(interface{ WritableNames() []string }); ok {
		bound := map[string]any{} // the driver refuses names it has no register for
		for _, n := range b.WritableNames() {
			if v, ok := out[n]; ok {
				bound[n] = v
			}
		}
		out = bound
	}
	if err := s.WriteSafe(out); err != nil {
		return err
	}
	var left []string
	for end := time.Now().Add(2 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if left = s.SafeUndelivered(); len(left) == 0 {
			return nil
		}
		if time.Now().After(end) {
			sort.Strings(left)
			return fmt.Errorf("stopped without confirming these outputs went to their init values: %s", strings.Join(left, ", "))
		}
	}
}
