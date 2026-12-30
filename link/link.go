// Package link carries events between devices running as separate processes:
// one TCP connection per direction, one JSON message per line.
//
// Delivery is at most once. While a peer is unreachable its messages are
// dropped, not queued, because replaying stale commands into a plant is worse
// than losing them. On connecting, a device first sends the current value of
// every connected output, without events. There is no authentication or
// encryption: keep links on a trusted network.
package link

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/brooksg44/cuttle/runtime"
)

type hello struct {
	App  string `json:"app"` // project hash
	From string `json:"from"`
	Err  string `json:"err,omitempty"`
}

const (
	maxLine = 1 << 20
	backlog = 256
	ioWait  = 5 * time.Second
	beat    = 2 * time.Second
)

// Peer is the sending side of one link.
type Peer struct {
	Name, Addr string
	ch         chan runtime.Message
	up         atomic.Bool
	dropped    atomic.Uint64
}

func NewPeer(name, addr string) *Peer {
	return &Peer{Name: name, Addr: addr, ch: make(chan runtime.Message, backlog)}
}

func (p *Peer) Up() bool        { return p.up.Load() }
func (p *Peer) Dropped() uint64 { return p.dropped.Load() }

// Send queues m, or drops it when the link is down or backed up. It never
// blocks.
func (p *Peer) Send(m runtime.Message) {
	if p.up.Load() {
		select {
		case p.ch <- m:
			return
		default:
		}
	}
	p.dropped.Add(1)
}

// Run keeps the link connected until ctx ends. state gives the values a
// newly connected peer starts from.
func (p *Peer) Run(ctx context.Context, self, app string, state func() runtime.Message, logf func(string, ...any)) {
	last := ""
	for ctx.Err() == nil {
		err := p.session(ctx, self, app, state, logf)
		if ctx.Err() != nil {
			return
		}
		if err != nil && err.Error() != last {
			last = err.Error()
			logf("link to %s (%s): %v; retrying", p.Name, p.Addr, err)
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
}

func (p *Peer) session(ctx context.Context, self, app string, state func() runtime.Message, logf func(string, ...any)) error {
	d := net.Dialer{Timeout: ioWait}
	c, err := d.DialContext(ctx, "tcp", p.Addr)
	if err != nil {
		return err
	}
	defer c.Close()
	defer context.AfterFunc(ctx, func() { c.Close() })()
	enc := json.NewEncoder(c)
	send := func(v any) error {
		c.SetWriteDeadline(time.Now().Add(ioWait))
		return enc.Encode(v)
	}
	if err := send(hello{App: app, From: self}); err != nil {
		return err
	}
	var r hello
	c.SetReadDeadline(time.Now().Add(ioWait))
	if err := json.NewDecoder(io.LimitReader(c, 4096)).Decode(&r); err != nil {
		return err
	}
	if r.Err != "" {
		return fmt.Errorf("refused: %s", r.Err)
	}
	// The peer says nothing more, so a read returns only when it has gone.
	gone := make(chan struct{})
	c.SetReadDeadline(time.Time{})
	go func() {
		io.Copy(io.Discard, c)
		close(gone)
	}()
	for len(p.ch) > 0 { // left over from the last session
		<-p.ch
		p.dropped.Add(1)
	}
	// Up first, then the state: an emission in between is queued behind it.
	p.up.Store(true)
	defer p.up.Store(false)
	logf("link to %s (%s) is up", p.Name, p.Addr)
	if err := send(state()); err != nil {
		return err
	}
	t := time.NewTicker(beat)
	defer t.Stop()
	for {
		var m runtime.Message
		select {
		case <-ctx.Done():
			return nil
		case <-gone:
			return errors.New("the peer closed the connection")
		case m = <-p.ch:
		case <-t.C: // an empty message, so a dead peer is noticed
		}
		if err := send(m); err != nil {
			return err
		}
	}
}

// Serve accepts peers on l until ctx ends, handing each message to recv.
func Serve(ctx context.Context, l net.Listener, self, app string, recv func(runtime.Message) error, logf func(string, ...any)) {
	defer context.AfterFunc(ctx, func() { l.Close() })()
	var wg sync.WaitGroup
	defer wg.Wait()
	for {
		c, err := l.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			logf("link: %v", err)
			time.Sleep(100 * time.Millisecond)
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer c.Close()
			defer context.AfterFunc(ctx, func() { c.Close() })()
			sc := bufio.NewScanner(c)
			sc.Buffer(nil, maxLine)
			next := func(v any) error {
				c.SetReadDeadline(time.Now().Add(3 * beat))
				if !sc.Scan() {
					if sc.Err() != nil {
						return sc.Err()
					}
					return io.EOF
				}
				d := json.NewDecoder(strings.NewReader(sc.Text()))
				d.UseNumber()
				return d.Decode(v)
			}
			var h hello
			if next(&h) != nil {
				return
			}
			ans := hello{App: app, From: self}
			if h.App != app {
				ans.Err = "different application version; deploy the same project to every device"
				logf("link: refused %s: it runs a different version of the application", h.From)
			}
			c.SetWriteDeadline(time.Now().Add(ioWait))
			if json.NewEncoder(c).Encode(ans) != nil || ans.Err != "" {
				return
			}
			for {
				var m runtime.Message
				if err := next(&m); err != nil {
					if ctx.Err() == nil {
						logf("link from %s closed: %v", h.From, err)
					}
					return
				}
				if len(m.Values)+len(m.Events) == 0 {
					continue
				}
				if err := recv(m); err != nil {
					logf("link from %s: %v", h.From, err)
				}
			}
		}()
	}
}
