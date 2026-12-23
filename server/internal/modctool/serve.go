package modctool

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"runtime/debug"

	"dawngate/server/internal/setup/modc"
)

// Request is one line of `modc serve`'s input.
type Request struct {
	ID      json.RawMessage `json:"id"`  // any JSON value; the answer carries it back
	Cmd     string          `json:"cmd"` // "version", "catalog", "check", "inspect" or "tooltip"
	Mod     string          `json:"mod,omitempty"`
	Scripts []string        `json:"scripts,omitempty"`
}

// Answer is one line of its output.
type Answer struct {
	ID     json.RawMessage `json:"id"`
	OK     bool            `json:"ok"`
	Error  string          `json:"error,omitempty"`
	Result any             `json:"result,omitempty"` // what the command prints with --json
}

// serve answers one request a line until in ends. The copy's files are read once and no file stays open between two
// requests, so the setup can write the copy meanwhile. A panic is its request's error; its stack goes to errw.
func (c *gameCopy) serve(in io.Reader, out, errw io.Writer) error {
	r := bufio.NewReader(in)
	w := bufio.NewWriter(out)
	for {
		line, err := r.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			b, merr := json.Marshal(c.answer(line, errw))
			if merr != nil {
				return merr
			}
			w.Write(append(b, '\n'))
			if err := w.Flush(); err != nil {
				return err
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// panicHook lets a test make a request panic.
var panicHook func(Request)

func (c *gameCopy) answer(line []byte, errw io.Writer) (a Answer) {
	a.ID = json.RawMessage("null")
	defer c.release()
	defer func() {
		if p := recover(); p != nil {
			fmt.Fprintf(errw, "modc: a request panicked: %v\n%s", p, debug.Stack())
			c.builtKey, c.built, c.overlay = "", nil, nil
			a = Answer{ID: a.ID, Error: fmt.Sprintf("internal error: %v", p)}
		}
	}()
	var q Request
	if err := json.Unmarshal(line, &q); err != nil {
		a.Error = "not a request: " + err.Error()
		return a
	}
	if len(q.ID) > 0 {
		a.ID = q.ID
	}
	if panicHook != nil {
		panicHook(q)
	}
	var err error
	switch {
	case q.Cmd == "version":
		a.Result = CurrentVersion()
	case q.Cmd == "catalog":
		a.Result, err = c.getCatalog()
	case q.Cmd != "check" && q.Cmd != "inspect" && q.Cmd != "tooltip":
		err = fmt.Errorf("unknown command %q", q.Cmd)
	case q.Mod == "":
		err = fmt.Errorf("%s needs mod, the mod's folder", q.Cmd)
	case q.Cmd == "check": // the rules alone, without the build
		a.Result, _ = modc.Check(q.Mod)
	case q.Cmd == "inspect":
		a.Result, err = c.inspect(q.Mod)
	case len(q.Scripts) == 0:
		err = fmt.Errorf("tooltip needs scripts")
	default:
		a.Result, err = c.tooltips(q.Mod, q.Scripts)
	}
	if err != nil {
		a.Result, a.Error = nil, err.Error()
		return a
	}
	a.OK = true
	return a
}
