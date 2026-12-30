// Command cuttle develops and runs IEC 61499 projects.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/brooksg44/cuttle/acceptance"
	"github.com/brooksg44/cuttle/compile"
	"github.com/brooksg44/cuttle/examples"
	"github.com/brooksg44/cuttle/fbt"
	"github.com/brooksg44/cuttle/lang"
	"github.com/brooksg44/cuttle/link"
	"github.com/brooksg44/cuttle/lsp"
	"github.com/brooksg44/cuttle/project"
	"github.com/brooksg44/cuttle/runtime"
	"github.com/brooksg44/cuttle/server"
)

const usage = `cuttle develops and runs IEC 61499 projects.

  cuttle new <dir> [-template tank|minimal|modbus]   scaffold a project
  cuttle check [dir]                          compile and cross-check everything
  cuttle test [dir] [-run regexp] [-v]        *_test.yaml on a virtual clock
  cuttle run [dir] [-device NAME] [-no-io]    run, with a live dashboard
  cuttle build [dir] [-o file]                one self-contained controller binary
  cuttle graph [dir] [-type NAME]             Mermaid diagram of a network or ECC
  cuttle export [dir] [-o dir] [TYPE ...]     write .fbt XML (4diac and others)
  cuttle import file.fbt ...                  print .fbt XML as cuttle source
  cuttle lsp                                  language server on stdio (editors)
  cuttle version
`

func main() {
	if p, err := embedded(); err != nil {
		fatal(err)
	} else if p != nil {
		exit(runCmd(p, os.Args[1:]))
	}
	if len(os.Args) < 2 {
		fmt.Print(usage)
		os.Exit(2)
	}
	args := os.Args[2:]
	cmds := map[string]func([]string) error{
		"new": newCmd, "check": checkCmd, "test": testCmd, "build": buildCmd, "graph": graphCmd, "export": exportCmd, "import": importCmd,
		"run":     func(a []string) error { return runCmd(nil, a) },
		"lsp":     func([]string) error { return lsp.Serve(os.Stdin, os.Stdout) },
		"version": func([]string) error { fmt.Println("cuttle", version()); return nil },
		"help":    func([]string) error { fmt.Print(usage); return nil },
	}
	cmds["-h"], cmds["--help"] = cmds["help"], cmds["help"]
	f := cmds[os.Args[1]]
	if f == nil {
		fmt.Fprintf(os.Stderr, "cuttle: unknown command %q\n\n%s", os.Args[1], usage)
		os.Exit(2)
	}
	exit(f(args))
}

var errReported = errors.New("already reported")

func exit(err error) {
	if err != nil {
		if errors.Is(err, errReported) {
			os.Exit(1)
		}
		fatal(err)
	}
	os.Exit(0)
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "cuttle:", err)
	os.Exit(1)
}

func version() string {
	if b, ok := debug.ReadBuildInfo(); ok && b.Main.Version != "" {
		return b.Main.Version
	}
	return "(devel)"
}

// parse accepts flags before or after positional arguments.
func parse(fl *flag.FlagSet, args []string) (pos []string) {
	for {
		fl.Parse(args)
		args = fl.Args()
		if len(args) == 0 {
			return pos
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
}

func dirOf(pos []string) (string, error) {
	switch len(pos) {
	case 0:
		return ".", nil
	case 1:
		return pos[0], nil
	}
	return "", fmt.Errorf("expected one project directory, got %s", strings.Join(pos, " "))
}

// load reads a project and prints its diagnostics.
func load(fsys fs.FS) (*project.Project, error) {
	p, err := project.Load(fsys)
	if err != nil {
		return nil, err
	}
	n := 0
	for _, d := range p.Diags {
		fmt.Fprintln(os.Stderr, d)
		if !d.Warn {
			n++
		}
	}
	if n > 0 {
		fmt.Fprintf(os.Stderr, "%d error(s)\n", n)
		return nil, errReported
	}
	return p, nil
}

func newCmd(args []string) error {
	fl := flag.NewFlagSet("new", flag.ExitOnError)
	tmpl := fl.String("template", "tank", "tank, minimal or modbus")
	pos := parse(fl, args)
	if len(pos) != 1 {
		return errors.New("usage: cuttle new <dir> [-template tank|minimal|modbus]")
	}
	dir, name := pos[0], filepath.Base(filepath.Clean(pos[0]))
	if !regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`).MatchString(name) {
		return fmt.Errorf("%q is not usable as a project name (letters, digits, - and _)", name)
	}
	src, err := fs.Sub(examples.FS, *tmpl)
	if err != nil {
		return err
	}
	if _, err := fs.Stat(src, project.ManifestName); err != nil {
		return fmt.Errorf("no template %q (tank, minimal, modbus)", *tmpl)
	}
	if es, err := os.ReadDir(dir); err == nil && len(es) > 0 {
		return fmt.Errorf("%s exists and is not empty", dir)
	}
	files := map[string]string{"AGENTS.md": agentsMD, ".gitignore": "/build/\n", ".github/workflows/ci.yml": ciYAML}
	err = fs.WalkDir(src, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(src, p)
		files[strings.Replace(p, *tmpl+"_test", name+"_test", 1)] = strings.Replace(string(b), "\nname: "+*tmpl+"\n", "\nname: "+name+"\n", 1)
		return err
	})
	if err != nil {
		return err
	}
	for f, text := range files {
		out := filepath.Join(dir, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(out, []byte(text), 0o644); err != nil {
			return err
		}
	}
	fmt.Printf("created %s\n\n  cd %s\n  cuttle test\n  cuttle run\n", dir, dir)
	return nil
}

func checkCmd(args []string) error {
	dir, err := dirOf(parse(flag.NewFlagSet("check", flag.ExitOnError), args))
	if err != nil {
		return err
	}
	p, err := load(os.DirFS(dir))
	if err != nil {
		return err
	}
	if _, _, err := acceptance.Tests(p); err != nil {
		return err
	}
	fmt.Printf("ok: %s: %d blocks, %d event and %d data connections, %d device(s)\n",
		p.App.Name, len(p.App.Insts), len(p.App.EConns), len(p.App.DConns), len(p.Manifest.Devices))
	for _, f := range p.Fields {
		fmt.Printf("    %s: modbus %s\n", f.Device, strings.Join(f.Sources, ", "))
	}
	return nil
}

func testCmd(args []string) error {
	fl := flag.NewFlagSet("test", flag.ExitOnError)
	run := fl.String("run", "", "only tests whose name matches this regexp")
	verbose := fl.Bool("v", false, "list passing tests too")
	asJSON := fl.Bool("json", false, "one JSON object per test, for editors")
	dir, err := dirOf(parse(fl, args))
	if err != nil {
		return err
	}
	re, err := regexp.Compile(*run)
	if err != nil {
		return err
	}
	p, err := load(os.DirFS(dir))
	if err != nil {
		return err
	}
	tests, files, err := acceptance.Tests(p)
	if err != nil {
		return err
	}
	pass, fail := 0, 0
	for _, f := range files {
		for _, t := range tests[f] {
			if !re.MatchString(t.Name) {
				continue
			}
			fails := acceptance.Run(p, t)
			if *asJSON {
				json.NewEncoder(os.Stdout).Encode(map[string]any{"file": f, "name": t.Name, "failures": append([]string{}, fails...)})
				if len(fails) > 0 {
					fail++
				} else {
					pass++
				}
				continue
			}
			if len(fails) == 0 {
				pass++
				if *verbose {
					fmt.Println("ok   ", t.Name)
				}
				continue
			}
			fail++
			fmt.Printf("FAIL  %s (%s)\n", t.Name, f)
			for _, m := range fails {
				fmt.Println("     ", m)
			}
		}
	}
	if !*asJSON {
		fmt.Printf("%d passed, %d failed\n", pass, fail)
	}
	if fail > 0 {
		return errReported
	}
	if pass == 0 {
		return errors.New("no tests ran")
	}
	return nil
}

func runCmd(fsys fs.FS, args []string) error {
	fl := flag.NewFlagSet("run", flag.ExitOnError)
	device := fl.String("device", "", "run only this device, linked to the others over TCP")
	addr := fl.String("addr", "", "HTTP address, overriding the manifest")
	noIO := fl.Bool("no-io", false, "don't connect to field devices")
	pos := parse(fl, args)
	if fsys == nil {
		dir, err := dirOf(pos)
		if err != nil {
			return err
		}
		fsys = os.DirFS(dir)
	} else if len(pos) > 0 {
		return fmt.Errorf("unexpected argument %s", pos[0])
	}
	p, err := load(fsys)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	logf := func(f string, a ...any) {
		fmt.Fprintln(os.Stderr, time.Now().Format("15:04:05"), fmt.Sprintf(f, a...))
	}
	http_ := p.Manifest.Server.Addr
	peers := map[string]*link.Peer{}
	var self *project.Device
	if *device != "" {
		if self = p.Device(*device); self == nil {
			return fmt.Errorf("no device %s in the manifest", *device)
		}
		if self.Server != "" {
			http_ = self.Server
		}
		for _, d := range p.Manifest.Devices {
			if d.Name != self.Name && crosses(p, self.Name, d.Name) {
				if d.Listen == "" {
					return fmt.Errorf("device %s needs a listen: address for %s to reach it", d.Name, self.Name)
				}
				peers[d.Name] = link.NewPeer(d.Name, d.Listen)
			}
		}
	}
	if *addr != "" {
		http_ = *addr
	}
	if http_ == "" {
		http_ = project.DefaultAddr
	}
	dev := ""
	if self != nil {
		dev = self.Name
	}
	e, err := p.Engine(dev, func(d string, m runtime.Message) { peers[d].Send(m) })
	if err != nil {
		return err
	}
	hl, err := net.Listen("tcp", http_)
	if err != nil {
		return err
	}
	var fields []*project.Connected
	if !*noIO {
		log := slog.New(slog.NewTextHandler(os.Stderr, nil))
		if fields, err = p.Connect(dev, log); err != nil {
			return err
		}
	}
	for _, f := range fields {
		logf("device %s: modbus %s", f.Device, strings.Join(f.Sources, ", "))
		if err := e.Prime(ctx, f, f.Device, 5*time.Second); err != nil {
			logf("device %s: %v", f.Device, err)
		}
	}
	opt := server.Options{Project: p, Engine: e, Token: os.Getenv("CUTTLE_TOKEN"), Fields: fields}
	if self != nil {
		opt.Links = func() map[string]any {
			out := map[string]any{}
			for n, x := range peers {
				out[n] = map[string]any{"up": x.Up(), "dropped": x.Dropped()}
			}
			return out
		}
		if self.Listen != "" {
			l, err := net.Listen("tcp", self.Listen)
			if err != nil {
				return err
			}
			go link.Serve(ctx, l, self.Name, p.Hash, e.Receive, logf)
		}
		for _, x := range peers {
			go x.Run(ctx, self.Name, p.Hash, func() runtime.Message { return e.Outbound(x.Name) }, logf)
		}
	}
	srv := &http.Server{Handler: server.New(opt), ReadHeaderTimeout: 5 * time.Second, BaseContext: func(net.Listener) context.Context { return ctx }}
	go func() {
		if err := srv.Serve(hl); err != nil && ctx.Err() == nil {
			logf("http: %v", err)
			stop()
		}
	}()
	go func() { // say so once when a device halts
		seen := 0
		for t := time.NewTicker(200 * time.Millisecond); ; {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				f := e.Faults()
				for ; seen < len(f); seen++ {
					logf("HALTED %s", f[seen])
				}
			}
		}
	}()
	where := "all devices"
	if self != nil {
		where = "device " + self.Name
	}
	fmt.Printf("cuttle · %s · %s · http://%s · Ctrl+C to stop\n", p.Manifest.Name, where, hl.Addr())
	if p.Manifest.Server.HMI != "" {
		fmt.Printf("operator screen: http://%s/hmi/\n", hl.Addr())
	}
	var io sync.WaitGroup
	for _, f := range fields {
		io.Add(1)
		go func() {
			defer io.Done()
			e.Drive(ctx, f, f.Device, project.Period, func(err error) { logf("device %s: %v", f.Device, err) })
			f.Stop()
		}()
	}
	e.Run(ctx)
	io.Wait() // the outputs are on their way to their init values
	sd, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	srv.Shutdown(sd)
	return nil
}

// crosses reports whether any connection runs from device a to device b.
func crosses(p *project.Project, a, b string) bool {
	is := p.App.Insts
	hit := func(s, d int) bool {
		return p.Place(is[s].Name).Device == a && p.Place(is[d].Name).Device == b
	}
	for _, c := range p.App.EConns {
		if hit(c.Src.Inst, c.Dst.Inst) {
			return true
		}
	}
	for _, c := range p.App.DConns {
		if hit(c.Src.Inst, c.Dst.Inst) {
			return true
		}
	}
	return false
}

func graphCmd(args []string) error {
	fl := flag.NewFlagSet("graph", flag.ExitOnError)
	typ := fl.String("type", "", "a function block type; default the application")
	dir, err := dirOf(parse(fl, args))
	if err != nil {
		return err
	}
	p, err := load(os.DirFS(dir))
	if err != nil {
		return err
	}
	t := p.App
	if *typ != "" {
		if t = p.Result.Types[compile.Key(*typ)]; t == nil {
			return fmt.Errorf("no type %s", *typ)
		}
	}
	d := t.Decl
	switch d.Kind {
	case lang.Service:
		return fmt.Errorf("%s is a service block; there is nothing inside to draw", t.Name)
	case lang.Basic:
		fmt.Printf("stateDiagram-v2\n  [*] --> %s\n", d.States[0].Name)
		for _, s := range d.States {
			var as []string
			for _, a := range s.Actions {
				x := a.Algorithm
				if a.Output != "" {
					x = strings.TrimSpace(x + " → " + a.Output)
				}
				as = append(as, x)
			}
			if as != nil {
				fmt.Printf("  %s : %s / %s\n", s.Name, s.Name, strings.Join(as, ", "))
			}
		}
		for _, x := range d.Transitions {
			c := x.Event
			if x.Guard != "" {
				c = strings.TrimSpace(c + " [" + strings.Join(strings.Fields(x.Guard), " ") + "]")
			}
			if c == "" {
				c = "1"
			}
			fmt.Printf("  %s --> %s : %s\n", x.From, x.To, strings.NewReplacer(";", ",", ":", "").Replace(c))
		}
	default:
		fmt.Println("flowchart LR")
		boundary := false
		groups := map[string][]lang.Instance{}
		for _, in := range d.Instances {
			g := ""
			if d.Kind == lang.Application {
				g = p.Place(in.Name).Device
			}
			groups[g] = append(groups[g], in)
		}
		var gs []string
		for g := range groups {
			gs = append(gs, g)
		}
		sort.Strings(gs)
		for _, g := range gs {
			if g != "" {
				fmt.Printf("  subgraph dev_%s[%s]\n", g, g)
			}
			for _, in := range groups[g] {
				fmt.Printf("    fb_%s[\"%s<br/><i>%s</i>\"]\n", in.Name, in.Name, in.Type)
			}
			if g != "" {
				fmt.Println("  end")
			}
		}
		end := func(ep, side string) (string, string) {
			if a, b, ok := strings.Cut(ep, "."); ok {
				return "fb_" + a, b
			}
			boundary = true
			return side, ep
		}
		draw := func(cs []lang.Connection, arrow string) {
			for _, c := range cs {
				if a, b, ok := strings.Cut(c.Src, "."); !ok && d.Kind == lang.Application || ok && t.Inst(a) < 0 {
					_ = b
					continue // a literal, not a wire
				}
				a, ap := end(c.Src, "in_")
				b, bp := end(c.Dst, "out_")
				fmt.Printf("  %s %s|%s → %s| %s\n", a, arrow, ap, bp, b)
			}
		}
		draw(d.EventConns, "==>")
		draw(d.DataConns, "-.->")
		if boundary {
			fmt.Println("  in_([inputs])\n  out_([outputs])")
		}
	}
	return nil
}

func exportCmd(args []string) error {
	fl := flag.NewFlagSet("export", flag.ExitOnError)
	out := fl.String("o", "fbt", "output directory")
	dir := fl.String("C", ".", "project directory")
	names := parse(fl, args)
	if len(names) > 0 { // a leading directory, like the other commands
		if _, err := os.Stat(filepath.Join(names[0], project.ManifestName)); err == nil {
			*dir, names = names[0], names[1:]
		}
	}
	p, err := load(os.DirFS(*dir))
	if err != nil {
		return err
	}
	if len(names) == 0 {
		for _, t := range p.Result.Types {
			if (t.Kind == lang.Basic || t.Kind == lang.Composite) && !strings.HasPrefix(t.Decl.Pos.File, "stdlib/") {
				names = append(names, t.Name)
			}
		}
		sort.Strings(names)
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		return err
	}
	for _, n := range names {
		t := p.Result.Types[compile.Key(n)]
		if t == nil {
			return fmt.Errorf("no type %s", n)
		}
		var sb strings.Builder
		if err := fbt.Export(&sb, t.Decl, time.Now().Format("2006-01-02")); err != nil {
			return err
		}
		f := filepath.Join(*out, t.Name+".fbt")
		if err := os.WriteFile(f, []byte(sb.String()), 0o644); err != nil {
			return err
		}
		fmt.Println(f)
	}
	return nil
}

func importCmd(args []string) error {
	files := parse(flag.NewFlagSet("import", flag.ExitOnError), args)
	if len(files) == 0 {
		return errors.New("usage: cuttle import file.fbt ... > blocks.fb")
	}
	for i, f := range files {
		r, err := os.Open(f)
		if err != nil {
			return err
		}
		_, src, err := fbt.Import(r)
		r.Close()
		if err != nil {
			return fmt.Errorf("%s: %w", f, err)
		}
		if i > 0 {
			fmt.Println()
		}
		io.WriteString(os.Stdout, src)
	}
	return nil
}
