package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// A built controller is this executable with the project appended as a zip,
// then the zip's length and a marker.
const marker = "CUTTLE-PROJECT-1"

func embedded() (fs.FS, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, nil
	}
	f, err := os.Open(exe)
	if err != nil {
		return nil, nil
	}
	n, size, err := trailer(f)
	if err != nil || n == 0 {
		f.Close()
		return nil, err
	}
	// f stays open: the project is read from it.
	return zip.NewReader(io.NewSectionReader(f, size-n-tail, n), n)
}

const tail = int64(8 + len(marker))

// trailer returns the appended zip's length (0 if none) and the file size.
func trailer(f *os.File) (n, size int64, err error) {
	st, err := f.Stat()
	if err != nil || st.Size() < tail {
		return 0, 0, err
	}
	b := make([]byte, tail)
	if _, err := f.ReadAt(b, st.Size()-tail); err != nil {
		return 0, 0, err
	}
	if string(b[8:]) != marker {
		return 0, st.Size(), nil
	}
	n = int64(binary.LittleEndian.Uint64(b))
	if n <= 0 || n > st.Size()-tail {
		return 0, 0, fmt.Errorf("the embedded project is damaged")
	}
	return n, st.Size(), nil
}

func buildCmd(args []string) error {
	fl := flag.NewFlagSet("build", flag.ExitOnError)
	out := fl.String("o", "", "output file (default build/<project name>)")
	dir, err := dirOf(parse(fl, args))
	if err != nil {
		return err
	}
	src := os.DirFS(dir)
	p, err := load(src)
	if err != nil {
		return err
	}
	if *out == "" {
		n := p.Manifest.Name
		if n == "" || n != filepath.Base(n) {
			n = "controller"
		}
		*out = filepath.Join("build", n)
	}
	var z bytes.Buffer
	w := zip.NewWriter(&z)
	err = fs.WalkDir(src, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if name != "." && strings.HasPrefix(d.Name(), ".") {
				return fs.SkipDir
			}
			return nil
		}
		if e := filepath.Ext(name); name != "cuttle.yaml" && !p.DriverFile(name) && !p.HMIFile(name) && e != ".fb" && e != ".st" {
			return nil
		}
		b, err := fs.ReadFile(src, name)
		if err != nil {
			return err
		}
		f, err := w.Create(name)
		if err == nil {
			_, err = f.Write(b)
		}
		return err
	})
	if err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	bin, err := os.ReadFile(exe)
	if err != nil {
		return err
	}
	bin = append(bin, z.Bytes()...)
	bin = binary.LittleEndian.AppendUint64(bin, uint64(z.Len()))
	bin = append(bin, marker...)
	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
		return err
	}
	// Written beside and renamed: macOS kills a signed binary edited in place.
	tmp := *out + ".tmp"
	if err := os.WriteFile(tmp, bin, 0o755); err != nil {
		return err
	}
	if err := os.Rename(tmp, *out); err != nil {
		return err
	}
	fmt.Printf("%s (%.1f MB)\n", *out, float64(len(bin))/1e6)
	return nil
}
