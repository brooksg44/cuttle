// Package server exposes a running engine over HTTP: a live dashboard, a JSON
// snapshot, a Server-Sent Events stream, and operator writes.
package server

import (
	"bytes"
	"crypto/subtle"
	_ "embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/brooksg44/cuttle/project"
	"github.com/brooksg44/cuttle/runtime"
)

//go:embed dashboard.html
var dashboard []byte

//go:embed diagram.js
var diagram []byte

// The toolkit that a project's operator pages may use.
//
//go:embed hmi.js
var hmiJS []byte

//go:embed hmi.css
var hmiCSS []byte

type Options struct {
	Project *project.Project
	Engine  *runtime.Engine
	Token   string // required on writes when set
	// Links reports link health when devices run apart; may be nil.
	Links func() map[string]any
	// Fields are the running field connections.
	Fields []*project.Connected
}

// source is one field device's row.
type source struct {
	Device string `json:"device"`
	ID     string `json:"id"`
	Addr   string `json:"addr"`
	State  string `json:"state"` // connected, connecting, error or parked
	Error  string `json:"error,omitempty"`
}

type block struct {
	Name     string            `json:"name"`
	Type     string            `json:"type"`
	Kind     string            `json:"kind"`
	Comment  string            `json:"comment,omitempty"`
	Device   string            `json:"device"`
	Resource string            `json:"resource"`
	EI       []string          `json:"ei"`
	EO       []string          `json:"eo"`
	In       []string          `json:"in"`
	Out      []string          `json:"out"`
	At       *[2]int           `json:"at,omitempty"`
	Params   map[string]string `json:"params,omitempty"`
}

type network struct {
	Name   string      `json:"name"`
	App    string      `json:"app"`
	Blocks []block     `json:"blocks"`
	Events [][2]string `json:"events"`
	Data   [][2]string `json:"data"`
	Send   []string    `json:"send"`
	HMI    bool        `json:"hmi,omitempty"` // there is an operator screen at /hmi/
}

func describe(p *project.Project) network {
	n := network{Name: p.Manifest.Name, App: p.App.Name, Send: p.Manifest.Server.Events, HMI: p.Manifest.Server.HMI != "", Events: [][2]string{}, Data: [][2]string{}}
	for i, in := range p.App.Insts {
		pl := p.Place(in.Name)
		b := block{Name: in.Name, Type: in.Type.Name, Kind: in.Type.Kind.String(), Comment: in.Type.Decl.Comment, Device: pl.Device, Resource: pl.Resource,
			EI: []string{}, EO: []string{}, In: []string{}, Out: []string{}}
		if at, ok := p.App.Decl.Layout[strings.ToLower(in.Name)]; ok {
			b.At = &at
		}
		for _, x := range p.App.Decl.Instances[i].Params {
			if b.Params == nil {
				b.Params = map[string]string{}
			}
			b.Params[x.Name] = x.Value
		}
		for _, x := range in.Type.EI {
			b.EI = append(b.EI, x.Name)
		}
		for _, x := range in.Type.EO {
			b.EO = append(b.EO, x.Name)
		}
		for _, x := range in.Type.In {
			b.In = append(b.In, x.Name)
		}
		for _, x := range in.Type.Out {
			b.Out = append(b.Out, x.Name)
		}
		n.Blocks = append(n.Blocks, b)
	}
	is := p.App.Insts
	for _, c := range p.App.EConns {
		s, d := is[c.Src.Inst], is[c.Dst.Inst]
		n.Events = append(n.Events, [2]string{s.Name + "." + s.Type.EO[c.Src.Pin].Name, d.Name + "." + d.Type.EI[c.Dst.Pin].Name})
	}
	for _, c := range p.App.DConns {
		s, d := is[c.Src.Inst], is[c.Dst.Inst]
		n.Data = append(n.Data, [2]string{s.Name + "." + s.Type.Prog.Slots[c.Src.Pin].Name, d.Name + "." + d.Type.Prog.Slots[c.Dst.Pin].Name})
	}
	return n
}

type state struct {
	runtime.Snapshot
	Links   map[string]any `json:"links,omitempty"`
	Sources []source       `json:"sources,omitempty"`
	// Quality names the points whose value is not to be trusted, and why.
	Quality map[string]string `json:"quality,omitempty"`
}

func New(o Options) http.Handler {
	mux := http.NewServeMux()
	reply := func(w http.ResponseWriter, code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		json.NewEncoder(w).Encode(v)
	}
	snap := func() state {
		s := state{Snapshot: o.Engine.Snapshot()}
		if o.Links != nil {
			s.Links = o.Links()
		}
		for _, f := range o.Fields {
			for _, x := range f.Health().Sources {
				s.Sources = append(s.Sources, source{f.Device, x.ID, x.Addr, x.State, x.LastError})
			}
			for n, q := range f.Quality() {
				if !q.IsGood() {
					if s.Quality == nil {
						s.Quality = map[string]string{}
					}
					s.Quality[n] = q.String()
				}
			}
		}
		return s
	}
	net := describe(o.Project)
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(dashboard)
	})
	for name, b := range map[string][]byte{"diagram.js": diagram, "hmi.js": hmiJS, "hmi.css": hmiCSS} {
		mux.HandleFunc("GET /"+name, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", mime.TypeByExtension(path.Ext(name)))
			w.Write(b)
		})
	}
	if o.Project.Manifest.Server.HMI != "" {
		root := path.Clean(o.Project.Manifest.Server.HMI)
		mux.HandleFunc("GET /hmi/{file...}", func(w http.ResponseWriter, r *http.Request) {
			name := path.Join(root, r.PathValue("file"))
			if strings.HasSuffix(r.URL.Path, "/") {
				name = path.Join(name, "index.html")
			}
			// Read whole: a built controller's files are in a zip, and can't seek.
			b, err := fs.ReadFile(o.Project.FS, name)
			if !o.Project.HMIFile(name) || err != nil {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Cache-Control", "no-cache")
			http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(b))
		})
	}
	mux.HandleFunc("GET /api/network", func(w http.ResponseWriter, r *http.Request) { reply(w, 200, net) })
	mux.HandleFunc("GET /api/state", func(w http.ResponseWriter, r *http.Request) { reply(w, 200, snap()) })
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if f := o.Engine.Faults(); len(f) > 0 {
			reply(w, 503, map[string]any{"ok": false, "faults": f})
			return
		}
		reply(w, 200, map[string]any{"ok": true})
	})
	mux.HandleFunc("GET /api/stream", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-store")
		rc := http.NewResponseController(w)
		t := time.NewTicker(200 * time.Millisecond)
		defer t.Stop()
		last, quiet := ^uint64(0), 0
		for {
			// Links can change with no event, so refresh now and then anyway.
			if s := snap(); s.Version != last || quiet >= 10 {
				b, err := json.Marshal(s)
				if err != nil {
					return
				}
				if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil || rc.Flush() != nil {
					return
				}
				last, quiet = s.Version, 0
			}
			quiet++
			select {
			case <-r.Context().Done():
				return
			case <-t.C:
			}
		}
	})
	// write guards an operator action. Requiring a JSON content type makes a
	// browser preflight any cross-site attempt, which then fails.
	write := func(f func(name string, value any) (int, error)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			fail := func(code int, msg string) { reply(w, code, map[string]string{"error": msg}) }
			if o.Token != "" {
				got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
				if subtle.ConstantTimeCompare([]byte(got), []byte(o.Token)) != 1 {
					fail(401, "a bearer token is required")
					return
				}
			}
			if ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); ct != "application/json" {
				fail(415, "send application/json")
				return
			}
			var body struct {
				Name  string `json:"name"`
				Value any    `json:"value"`
			}
			d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16))
			d.UseNumber()
			if err := d.Decode(&body); err != nil {
				fail(400, err.Error())
				return
			}
			if code, err := f(body.Name, body.Value); err != nil {
				fail(code, err.Error())
				return
			}
			reply(w, 200, map[string]bool{"ok": true})
		}
	}
	mux.HandleFunc("POST /api/point", write(func(name string, v any) (int, error) {
		for _, p := range o.Project.Points {
			if strings.EqualFold(p.Name, name) {
				if p.Role != runtime.Setpoint {
					return 403, fmt.Errorf("%s is an %s; only setpoints are writable", p.Name, p.Role)
				}
				return 400, o.Engine.SetPoint(name, v)
			}
		}
		return 404, fmt.Errorf("no point %s", name)
	}))
	mux.HandleFunc("POST /api/event", write(func(name string, _ any) (int, error) {
		for _, ev := range o.Project.Manifest.Server.Events {
			if strings.EqualFold(ev, name) {
				return 400, o.Engine.SendEvent(name)
			}
		}
		return 403, fmt.Errorf("%s is not listed under server.events", name)
	}))
	return mux
}
