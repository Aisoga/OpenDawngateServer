package modedit

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"dawngate/server/internal/setup/gamecontent"
	"dawngate/server/internal/setup/mapmm"
)

// The compiler is one child process, `modc serve --copy <copy>`: it opens the copy once (about 2 s) and answers a
// request in a fraction of a second. One goroutine (loop) owns the process and the scratch folder and does one job at
// a time, so neither needs a lock. The process is started with the editor, started again when it dies, when it hangs
// and when the copy's archives changed (serve reads whether the copy has MM_Map_v3 only at its start), and ends with
// Close; when this program dies, its input ends and it ends by itself.

const (
	askTimeout = 2 * time.Minute // a request's, a start's too: a mod's own maps are built in it
	endTimeout = 2 * time.Second // from the end of its input to a kill
)

// What the state says about the compiler.
const (
	compilerStarting = "starting"
	compilerReady    = "ready"
	compilerOff      = "off"
)

const (
	msgNoCopy     = "The game isn't set up on this PC yet. Click Play in the launcher once, then the editor can read the game's numbers."
	msgCopyBroken = "The editor can't read the game's files. Click Play in the launcher once: it repairs them."
	msgNoStart    = "The part of the launcher that reads the game's files didn't start. Close the mod editor and open it again."
	msgDied       = "The check stopped unexpectedly. Try it again."
	msgSlow       = "The check took too long and was stopped. Try it again."
	msgClosed     = "The mod editor is closing."
	msgSuperseded = "A newer check of this mod took its place."
)

var (
	errSuperseded = &apiError{409, "superseded", msgSuperseded}
	errClosed     = &apiError{503, "compiler", msgClosed}
)

// job is one piece of work for the compiler's goroutine.
type job struct {
	ctx  context.Context
	key  string // jobs with the same key: a newer one takes a waiting one's place ("": never)
	do   func(p *process) (any, error)
	done chan jobResult // one buffered place: nobody has to read it
}

type jobResult struct {
	v   any
	err error
}

type compiler struct {
	exe  string
	args []string // before modc's own
	copy string
	logf func(string, ...any)
	up   func() // called when a process is ready (the pictures' turn)

	mu      sync.Mutex
	wake    chan struct{} // one buffered place
	jobs    []*job
	closing bool
	p       *process
	status  string
	message string
	stamp   string // the copy's when the last process was started
	catalog json.RawMessage

	ended chan struct{} // loop has ended
}

func newCompiler(exe string, args []string, copy string, logf func(string, ...any)) *compiler {
	return &compiler{exe: exe, args: args, copy: copy, logf: logf, status: compilerStarting, wake: make(chan struct{}, 1),
		ended: make(chan struct{})}
}

// start runs the loop and starts the process.
func (c *compiler) start() {
	c.push(c.warmUp(), true)
	go c.loop()
}

const warmUpKey = "start" // no mod's id: ids are checked, and a check's key is "check "+id

// warmUp is the job that only wants the process.
func (c *compiler) warmUp() *job {
	return &job{ctx: context.Background(), key: warmUpKey, done: make(chan jobResult, 1),
		do: func(*process) (any, error) { return nil, nil }}
}

func (c *compiler) knownCatalog() json.RawMessage {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.catalog
}

// readCatalog is the catalog, asked for once for each copy: right after the start, since every page needs it first.
func (c *compiler) readCatalog(p *process) (json.RawMessage, error) {
	if b := c.knownCatalog(); b != nil {
		return b, nil
	}
	b, err := p.ask(request{Cmd: "catalog"})
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.catalog = b
	c.mu.Unlock()
	return b, nil
}

// push queues a job; first puts it before the waiting ones.
func (c *compiler) push(j *job, first bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closing {
		j.done <- jobResult{err: errClosed}
		return
	}
	if j.key != "" {
		c.jobs = slices.DeleteFunc(c.jobs, func(o *job) bool {
			if o.key == j.key {
				o.done <- jobResult{err: errSuperseded}
				return true
			}
			return false
		})
	}
	if first {
		c.jobs = slices.Insert(c.jobs, 0, j)
	} else {
		c.jobs = append(c.jobs, j)
	}
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// run does work with the compiler and waits for it: until it is done, a newer job of the same key takes its place,
// or ctx ends (a page that went away: a waiting job is then not done at all).
func (c *compiler) run(ctx context.Context, key string, first bool, do func(p *process) (any, error)) (any, error) {
	j := &job{ctx: ctx, key: key, do: do, done: make(chan jobResult, 1)}
	c.push(j, first)
	select {
	case r := <-j.done:
		return r.v, r.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (c *compiler) loop() {
	defer close(c.ended)
	for {
		c.mu.Lock()
		var j *job
		if len(c.jobs) > 0 {
			j = c.jobs[0]
			c.jobs = c.jobs[1:]
		}
		closing := c.closing
		c.mu.Unlock()
		switch {
		case closing:
			if j != nil {
				j.done <- jobResult{err: errClosed}
				continue
			}
			return
		case j == nil:
			<-c.wake
		case j.ctx.Err() != nil: // its page is gone
		default:
			v, err := c.work(j)
			j.done <- jobResult{v, err}
		}
	}
}

// work does one job on a running process.
func (c *compiler) work(j *job) (v any, err error) {
	p, err := c.ensure()
	if err != nil {
		return nil, err
	}
	defer func() {
		if r := recover(); r != nil {
			c.logf("the mod editor: %v", r)
			v, err = nil, &apiError{500, "failed", "Something went wrong in the mod editor. Try it again."}
		}
		if p.gone() { // it died or hung in this job: the next one finds a new process ready
			c.mu.Lock()
			closing := c.closing
			c.status, c.message = compilerStarting, ""
			if j.key == warmUpKey { // it dies of the first question: only a page's call tries again
				c.status, c.message = compilerOff, msgNoStart
			}
			c.mu.Unlock()
			if closing {
				v, err = nil, errClosed
			} else if j.key != warmUpKey {
				c.push(c.warmUp(), false)
			}
		}
	}()
	return j.do(p)
}

// copyStamp tells whether the copy that serve read has changed: the game's archives (gamecontent.LauncherArtStamp),
// the scripts' package and MM_Map_v3's archive, which the first setup adds ("": there is no copy).
func copyStamp(copy string) string {
	if copy == "" {
		return ""
	}
	s, err := gamecontent.LauncherArtStamp(copy)
	if err != nil {
		return ""
	}
	for _, rel := range []string{"game/Data/ServerData.package", mapmm.Rel} {
		if st, err := os.Stat(filepath.Join(copy, filepath.FromSlash(rel))); err == nil {
			s += fmt.Sprintf(" %d %d", st.Size(), st.ModTime().UnixNano())
		} else {
			s += " -"
		}
	}
	return s
}

func (c *compiler) isSetUp() bool {
	_, err := os.Stat(filepath.Join(c.copy, filepath.FromSlash(mapmm.Rel)))
	return err == nil
}

// ensure gives the running process, a new one when there is none or the copy changed.
func (c *compiler) ensure() (*process, error) {
	stamp := copyStamp(c.copy)
	c.mu.Lock()
	p, same := c.p, stamp == c.stamp
	c.mu.Unlock()
	if p != nil && !p.gone() && same {
		return p, nil
	}
	if p != nil {
		if !p.gone() {
			c.logf("the mod editor: the game copy changed, its compiler starts again")
		}
		p.end()
	}
	off := func(msg string) (*process, error) {
		c.mu.Lock()
		c.p, c.status, c.message = nil, compilerOff, msg
		c.mu.Unlock()
		return nil, &apiError{503, "compiler", msg}
	}
	c.mu.Lock()
	c.p, c.status, c.message, c.stamp = nil, compilerStarting, "", stamp
	if !same {
		c.catalog = nil
	}
	c.mu.Unlock()
	if stamp == "" {
		return off(msgNoCopy)
	}
	t0 := time.Now()
	p, err := startProcess(c.exe, append(slices.Clone(c.args), "serve", "--copy", c.copy), c.logf)
	if err != nil {
		c.logf("the mod editor's compiler didn't start: %v", err)
		return off(msgNoStart)
	}
	c.mu.Lock()
	c.p = p // from here on Close ends it
	closing := c.closing
	c.mu.Unlock()
	if closing {
		p.end()
		return nil, errClosed
	}
	b, err := p.ask(request{Cmd: "version"}) // the first answer comes once the copy is open
	if err == nil {
		err = json.Unmarshal(b, &p.version)
	}
	if err == nil {
		_, err = c.readCatalog(p)
	}
	if err != nil {
		p.end()
		c.logf("the mod editor's compiler can't read %s: %v", c.copy, err)
		if !c.isSetUp() { // the first setup may be writing it just now
			return off(msgNoCopy)
		}
		return off(msgCopyBroken)
	}
	c.logf("the mod editor's compiler is ready after %v", time.Since(t0).Round(time.Millisecond))
	c.mu.Lock()
	c.status, c.message = compilerReady, ""
	c.mu.Unlock()
	if c.up != nil {
		c.up()
	}
	return p, nil
}

// state is what the page reads. An unusable copy that changed since (the first setup ran meanwhile) is tried again.
func (c *compiler) state() (status, message string) {
	c.mu.Lock()
	status, message = c.status, c.message
	stamp, closing := c.stamp, c.closing
	c.mu.Unlock()
	if status == compilerOff && !closing && copyStamp(c.copy) != stamp {
		c.push(c.warmUp(), true)
		return compilerStarting, ""
	}
	return status, message
}

// close ends the process, fails what waits and returns when both are gone.
func (c *compiler) close() {
	c.mu.Lock()
	c.closing = true
	p := c.p
	c.mu.Unlock()
	select {
	case c.wake <- struct{}{}:
	default:
	}
	if p != nil {
		p.end()
	}
	<-c.ended
	c.mu.Lock()
	p = c.p
	c.mu.Unlock()
	if p != nil {
		p.end()
	}
}

// request and answer are modctool's lines (docs: modc serve).
type request struct {
	ID      int      `json:"id"`
	Cmd     string   `json:"cmd"`
	Mod     string   `json:"mod,omitempty"`
	Scripts []string `json:"scripts,omitempty"`
}

type answer struct {
	ID     json.RawMessage `json:"id"`
	OK     bool            `json:"ok"`
	Error  string          `json:"error"`
	Result json.RawMessage `json:"result"`
}

// refusal is the compiler's own error answer to a request; the process goes on.
type refusal struct{ text string }

func (r *refusal) Error() string { return r.text }

// process is one running `modc serve`.
type process struct {
	cmd     *exec.Cmd
	in      io.WriteCloser
	lines   chan []byte   // its answers; closed when its output ends
	dead    chan struct{} // it has ended
	stderr  tail
	logf    func(string, ...any)
	id      int
	version struct {
		Interface int `json:"interface"`
	}
	once sync.Once
}

func startProcess(exe string, args []string, logf func(string, ...any)) (*process, error) {
	p := &process{cmd: exec.Command(exe, args...), lines: make(chan []byte, 1), dead: make(chan struct{}), logf: logf}
	hideWindow(p.cmd)
	p.cmd.Stderr = &p.stderr
	var err error
	if p.in, err = p.cmd.StdinPipe(); err != nil {
		return nil, err
	}
	out, err := p.cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := p.cmd.Start(); err != nil {
		return nil, err
	}
	go func() {
		r := bufio.NewReader(out)
		for {
			line, err := r.ReadBytes('\n')
			if err != nil {
				break
			}
			p.lines <- line
		}
		close(p.lines)
		p.cmd.Wait()
		close(p.dead)
	}()
	return p, nil
}

func (p *process) gone() bool {
	select {
	case <-p.dead:
		return true
	default:
		return false
	}
}

// end closes the process's input, kills it when it doesn't end by itself, and waits for its end.
func (p *process) end() {
	p.once.Do(func() { p.in.Close() })
	t := time.NewTimer(endTimeout)
	defer t.Stop()
	for {
		select {
		case <-p.dead:
			return
		case _, ok := <-p.lines: // an answer nobody waits for any more
			if !ok {
				p.kill(t)
				return
			}
		case <-t.C:
			p.cmd.Process.Kill()
			for range p.lines {
			}
			<-p.dead
			return
		}
	}
}

// kill waits for the end of a process whose output has ended, until t.
func (p *process) kill(t *time.Timer) {
	select {
	case <-p.dead:
	case <-t.C:
		p.cmd.Process.Kill()
		<-p.dead
	}
}

// ask sends one request and waits for its answer. An error that isn't a *refusal means the process is gone.
func (p *process) ask(q request) (json.RawMessage, error) {
	p.id++
	q.ID = p.id
	b, err := json.Marshal(q)
	if err != nil {
		return nil, err
	}
	fail := func(msg string, why any) (json.RawMessage, error) {
		p.end()
		p.logf("the mod editor's compiler: %s: %v %s", q.Cmd, why, p.stderr.String())
		return nil, &apiError{503, "compiler", msg}
	}
	if _, err := p.in.Write(append(b, '\n')); err != nil {
		return fail(msgDied, err)
	}
	t := time.NewTimer(askTimeout)
	defer t.Stop()
	select {
	case line, ok := <-p.lines:
		if !ok {
			return fail(msgDied, "it ended")
		}
		var a answer
		if err := json.Unmarshal(line, &a); err != nil {
			return fail(msgDied, err)
		}
		if string(a.ID) != fmt.Sprint(q.ID) {
			return fail(msgDied, "an answer to another request")
		}
		if !a.OK {
			return nil, &refusal{a.Error}
		}
		return a.Result, nil
	case <-t.C:
		p.cmd.Process.Kill()
		return fail(msgSlow, "no answer")
	}
}

// failed turns an error of ask into the page's.
func (c *compiler) failed(err error) error {
	var r *refusal
	if errors.As(err, &r) {
		c.logf("the mod editor's compiler refused: %s", r.text)
		return &apiError{500, "compiler", "The editor couldn't work out this mod (" + r.text + ")."}
	}
	return err
}

// tail keeps the end of what is written to it.
type tail struct {
	mu sync.Mutex
	b  []byte
}

func (t *tail) Write(b []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, b...)
	if n := len(t.b) - 4<<10; n > 0 {
		t.b = bytes.Clone(t.b[n:])
	}
	return len(b), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(string(t.b))
}
