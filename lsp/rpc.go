package lsp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/textproto"
	"strconv"
	"time"
)

type message struct {
	JSONRPC string           `json:"jsonrpc"`
	ID      *json.RawMessage `json:"id,omitempty"`
	Method  string           `json:"method,omitempty"`
	Params  json.RawMessage  `json:"params,omitempty"`
}

type reply struct {
	JSONRPC string           `json:"jsonrpc"`
	ID      *json.RawMessage `json:"id"`
	Result  any              `json:"result"`
}

type failure struct {
	JSONRPC string           `json:"jsonrpc"`
	ID      *json.RawMessage `json:"id"`
	Error   struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

type notification struct {
	JSONRPC string `json:"jsonrpc"`
	Method  string `json:"method"`
	Params  any    `json:"params"`
}

const maxBody = 64 << 20

func readMessage(r *bufio.Reader) (*message, error) {
	h, err := textproto.NewReader(r).ReadMIMEHeader()
	if err != nil {
		return nil, err
	}
	n, err := strconv.Atoi(h.Get("Content-Length"))
	if err != nil || n < 0 || n > maxBody {
		return nil, fmt.Errorf("bad Content-Length %q", h.Get("Content-Length"))
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return nil, err
	}
	m := &message{}
	return m, json.Unmarshal(b, m)
}

func (s *server) write(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(s.out, "Content-Length: %d\r\n\r\n%s", len(b), b)
	return err
}

// Serve speaks the Language Server Protocol until the client exits.
func Serve(in io.Reader, out io.Writer) error {
	s := &server{out: out, docs: map[string]string{}, projects: map[string]*state{}, dirty: map[string]bool{}}
	msgs := make(chan *message)
	errs := make(chan error, 1)
	go func() {
		r := bufio.NewReader(in)
		for {
			m, err := readMessage(r)
			if err != nil {
				errs <- err
				return
			}
			msgs <- m
		}
	}()
	// Checking waits for a pause in typing; a request checks at once, so it
	// always sees the text the client has sent.
	pause := time.NewTimer(time.Hour)
	for {
		select {
		case err := <-errs:
			if err == io.EOF {
				return nil
			}
			return err
		case <-pause.C:
			if err := s.flush(); err != nil {
				return err
			}
		case m := <-msgs:
			if m.Method == "exit" {
				return nil
			}
			if m.ID == nil {
				s.notify(m)
				if len(s.dirty) > 0 {
					pause.Reset(150 * time.Millisecond)
				}
				continue
			}
			if err := s.flush(); err != nil {
				return err
			}
			res, err := s.request(m)
			var v any = reply{"2.0", m.ID, res}
			if err != nil {
				f := failure{JSONRPC: "2.0", ID: m.ID}
				f.Error.Code, f.Error.Message = -32601, err.Error()
				v = f
			}
			if err := s.write(v); err != nil {
				return err
			}
		}
	}
}
