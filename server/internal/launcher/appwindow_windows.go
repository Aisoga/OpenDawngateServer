package launcher

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"dawngate/server/internal/appwin"
)

// The launcher's window: a window of Start-Client's own (internal/appwin: frameless, a fixed shape, the page in
// Windows' WebView2), run as a second process of this program so that the browser engine can never end Start-Client
// or the game. Start-Client keeps that process's handle: its end is the window's close, a command on its input
// brings the one window forward again (never a second one). On a PC without the WebView2 runtime the page opens as
// before: Microsoft Edge as an app window with a profile of its own, else the default browser.

var (
	procAllowSetForegroundWindow = user32.NewProc("AllowSetForegroundWindow")
	procShowWindow               = user32.NewProc("ShowWindow")
	procIsIconic                 = user32.NewProc("IsIconic")
)

// The window's canvas (96-dpi pixels: the page is laid out for exactly this) and its colour before the page draws.
const (
	launcherCanvasW    = 1280
	launcherCanvasH    = 720
	launcherBackground = 0x121015
)

// The environment's switches for the window: a test run's window that takes no focus, the page's developer tools,
// and the way back to a browser window.
const (
	envWindowNoActivate = "DAWNGATE_LAUNCHER_NOACTIVATE"
	envWindowDevTools   = "DAWNGATE_LAUNCHER_DEVTOOLS"
	envWindowBrowser    = "DAWNGATE_LAUNCHER_BROWSER"
)

// allowForeground lets any process take the foreground from this one once (AllowSetForegroundWindow(ASFW_ANY)): a
// second Start-Client hands it to the running launcher.
func allowForeground() { procAllowSetForegroundWindow.Call(^uintptr(0)) }

// edgePaths are where Edge is installed (system-wide, then per user).
func edgePaths() []string {
	var out []string
	for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles", "LOCALAPPDATA"} {
		if d := os.Getenv(env); d != "" {
			out = append(out, filepath.Join(d, "Microsoft", "Edge", "Application", "msedge.exe"))
		}
	}
	return out
}

// findEdge is msedge.exe's path ("": not installed).
func findEdge() string {
	for _, p := range edgePaths() {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

// edgeArgs are the fallback app window's arguments: the page, its own profile, no first-run pages and none of Edge's
// background traffic the page doesn't need.
func edgeArgs(url, profile string) []string {
	return []string{"--app=" + url, "--user-data-dir=" + profile, "--no-first-run", "--no-default-browser-check",
		"--disable-background-networking", "--disable-component-update", "--disable-sync", "--no-pings",
		"--disable-background-mode", fmt.Sprintf("--window-size=%d,%d", launcherCanvasW+16, launcherCanvasH+39)}
}

// appWindow is the launcher's window.
type appWindow struct {
	url, profile string
	out          io.Writer
	how          string // "window" (its own), "edge", "browser" or "none"

	mu     sync.Mutex
	pid    int
	hwnd   uintptr        // the own window's handle
	stdin  io.WriteCloser // the own window's commands
	closed chan struct{}  // closed when the window closed (never for the default browser)
	once   sync.Once
}

// openAppWindow opens the page: the launcher's own window, else Edge's app window, else the default browser. profile
// is the folder for a browser engine's own files (the own window's beside it).
func openAppWindow(out io.Writer, url, profile string) *appWindow {
	w := &appWindow{url: url, profile: profile, out: out, closed: make(chan struct{})}
	if os.Getenv(envWindowBrowser) == "" && w.openOwn() {
		return w
	}
	showOwnConsole(false) // a browser's window isn't the program: its lines and Ctrl+C stay in reach
	w.openBrowser()
	return w
}

// openOwn starts the window's process and waits until the window exists (false: none; the fallback follows).
func (w *appWindow) openOwn() bool {
	if _, ok := appwin.Available(); !ok {
		fmt.Fprintln(w.out, "  launcher no WebView2 runtime on this PC: the page opens in a browser window instead")
		return false
	}
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	data := filepath.Join(filepath.Dir(w.profile), "webview")
	if err := os.MkdirAll(data, 0o755); err != nil {
		fmt.Fprintf(w.out, "  launcher the window's folder %s: %v\n", data, err)
		return false
	}
	cmd := exec.Command(exe, appwin.ChildFlag)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000} // CREATE_NO_WINDOW: no console of its own
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return false
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return false
	}
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(w.out, "  launcher the window didn't start: %v\n", err)
		return false
	}
	opt, _ := json.Marshal(appwin.Options{URL: w.url, Data: data, Title: "OpenDawngate", Width: launcherCanvasW,
		Height: launcherCanvasH, Background: launcherBackground, NoActivate: os.Getenv(envWindowNoActivate) != "",
		DevTools: os.Getenv(envWindowDevTools) != "", Splash: true})
	if _, err := stdin.Write(append(opt, '\n')); err != nil {
		cmd.Process.Kill()
		cmd.Wait()
		return false
	}
	events := make(chan appwin.Event, 8)
	exited := make(chan struct{})
	go func() {
		sc := bufio.NewScanner(stdout)
		for sc.Scan() {
			var e appwin.Event
			if json.Unmarshal(sc.Bytes(), &e) == nil && e.Event != "" {
				select {
				case events <- e:
				default:
				}
			}
		}
		cmd.Wait()
		close(exited)
	}()
	t0 := time.Now()
	timeout := time.After(15 * time.Second)
	for {
		select {
		case e := <-events:
			switch e.Event {
			case "ready":
				w.mu.Lock()
				w.pid, w.how, w.hwnd, w.stdin = cmd.Process.Pid, "window", uintptr(e.HWND), stdin
				w.mu.Unlock()
				fmt.Fprintf(w.out, "  launcher the window: its own (pid %d, %s after its start; its folder %s)\n", cmd.Process.Pid,
					time.Since(t0).Round(time.Millisecond), data)
				go w.watch(events, exited)
				hideOwnConsole()
				return true
			case "failed":
				fmt.Fprintf(w.out, "  launcher the window failed (%s)\n", cleanLine(e.Text))
			}
		case <-exited:
			fmt.Fprintln(w.out, "  launcher the window's process ended before its window showed: a browser window instead")
			return false
		case <-timeout:
			fmt.Fprintln(w.out, "  launcher the window didn't show within 15 s: a browser window instead")
			cmd.Process.Kill()
			return false
		}
	}
}

// watch follows the own window until its process ends: that is the window's close.
func (w *appWindow) watch(events <-chan appwin.Event, exited <-chan struct{}) {
	for {
		select {
		case e := <-events:
			if e.Event == "failed" {
				fmt.Fprintf(w.out, "  launcher the window failed (%s)\n", cleanLine(e.Text))
			}
		case <-exited:
			w.mu.Lock()
			w.pid, w.hwnd, w.stdin = 0, 0, nil
			w.mu.Unlock()
			w.once.Do(func() { close(w.closed) })
			return
		}
	}
}

// send writes a command to the own window (false: none).
func (w *appWindow) send(cmd string) bool { return w.sendCommand(appwin.Command{Cmd: cmd}) }

func (w *appWindow) sendCommand(c appwin.Command) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stdin == nil {
		return false
	}
	b, _ := json.Marshal(c)
	_, err := w.stdin.Write(append(b, '\n'))
	return err == nil
}

// gameFrontWait is how long GameToFront looks for the game's window, and gameFrontEvery how often.
var (
	gameFrontWait  = 40 * time.Second
	gameFrontEvery = 100 * time.Millisecond
)

// GameToFront gives the started game the foreground. The launcher's window has it (the player just pressed Play
// there), and that window is another process than the one that starts the game, so Windows would open the game
// behind the launcher. The window's process first lets the game's process take the foreground, then, when the game's
// window shows, hands the foreground to it, as long as the launcher's window still has it: a player who switched to
// another program meanwhile keeps that one in front. done ends the wait (the game's exit).
func (w *appWindow) GameToFront(pid int, done <-chan struct{}) {
	if w == nil || pid == 0 {
		return
	}
	w.mu.Lock()
	own := w.how == "window" && w.stdin != nil
	w.mu.Unlock()
	if !own {
		return
	}
	w.sendCommand(appwin.Command{Cmd: "yield", PID: uint32(pid)})
	deadline := time.Now().Add(gameFrontWait)
	for time.Now().Before(deadline) {
		select {
		case <-done:
			return
		case <-w.closed:
			return
		case <-time.After(gameFrontEvery):
		}
		if h := gameWindow(uint32(pid)); h != 0 {
			w.sendCommand(appwin.Command{Cmd: "front", HWND: uint64(h)})
			fmt.Fprintf(w.out, "  launcher the game's window is given the foreground (%s after its start)\n",
				time.Since(deadline.Add(-gameFrontWait)).Round(100*time.Millisecond))
			return
		}
	}
}

// gameWindow is the game's first visible window with a size (0: none yet).
func gameWindow(pid uint32) uintptr {
	for _, h := range windowsOf(pid) {
		if v, _, _ := procIsWindowVisible.Call(uintptr(h)); v == 0 {
			continue
		}
		var r struct{ left, top, right, bottom int32 }
		procGetWindowRect.Call(uintptr(h), uintptr(unsafe.Pointer(&r)))
		if r.right-r.left > 100 && r.bottom-r.top > 100 {
			return uintptr(h)
		}
	}
	return 0
}

func (w *appWindow) openBrowser() {
	edge := findEdge()
	if edge != "" {
		if err := os.MkdirAll(w.profile, 0o755); err == nil {
			cmd := exec.Command(edge, edgeArgs(w.url, w.profile)...)
			if err := cmd.Start(); err == nil {
				w.mu.Lock()
				w.pid, w.how = cmd.Process.Pid, "edge"
				w.mu.Unlock()
				fmt.Fprintf(w.out, "  launcher the window: Edge as an app window (pid %d, its profile %s)\n", cmd.Process.Pid, w.profile)
				started := time.Now()
				go func() {
					cmd.Wait()
					w.mu.Lock()
					w.pid = 0
					w.mu.Unlock()
					if time.Since(started) < 3*time.Second {
						// an Edge with this profile ran already and took the window over: its close isn't seen
						fmt.Fprintln(w.out, "  launcher the window went to an Edge that ran already with its profile (its close isn't seen: Quit ends Start-Client)")
						return
					}
					w.once.Do(func() { close(w.closed) })
				}()
				return
			} else {
				fmt.Fprintf(w.out, "  launcher Edge didn't start (%v): the default browser instead\n", err)
			}
		}
	}
	if err := startBrowser(w.url); err != nil {
		w.how = "none"
		fmt.Fprintf(w.out, "  launcher no browser opened (%v): open %s yourself\n", err, w.url)
		return
	}
	w.how = "browser"
	fmt.Fprintln(w.out, "  launcher the window: the default browser (Edge wasn't found; closing it doesn't end Start-Client: Quit does)")
}

// Closed is closed when the window closed (never for the default browser).
func (w *appWindow) Closed() <-chan struct{} { return w.closed }

// Focus brings the window forward: the one window that exists, restored and given the foreground. Only a browser
// tab that was closed is opened again (nothing else of it can be reached); a window of ours or Edge's that is gone
// stays gone, since its close ends the launcher.
func (w *appWindow) Focus() {
	w.mu.Lock()
	pid, how := w.pid, w.how
	w.mu.Unlock()
	switch how {
	case "window":
		if pid != 0 {
			procAllowSetForegroundWindow.Call(uintptr(pid))
			w.send("focus")
		}
	case "edge":
		if pid == 0 {
			return
		}
		for _, h := range windowsOf(uint32(pid)) {
			if v, _, _ := procIsWindowVisible.Call(uintptr(h)); v == 0 {
				continue
			}
			if ic, _, _ := procIsIconic.Call(uintptr(h)); ic != 0 {
				procShowWindow.Call(uintptr(h), 9) // SW_RESTORE
			}
			procSetForegroundWindow.Call(uintptr(h))
			return
		}
	case "browser":
		startBrowser(w.url)
	}
}

// Close closes the own window (the launcher ends): asked first, ended after two seconds.
func (w *appWindow) Close() {
	if w == nil {
		return
	}
	w.mu.Lock()
	pid, how := w.pid, w.how
	w.mu.Unlock()
	if how != "window" || pid == 0 {
		return
	}
	w.send("close")
	select {
	case <-w.closed:
	case <-time.After(2 * time.Second):
		if p, err := os.FindProcess(pid); err == nil {
			p.Kill()
		}
	}
}
