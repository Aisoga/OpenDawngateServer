//go:build !windows

package launcher

import (
	"fmt"
	"io"
)

// The launcher's window off Windows: the default browser (appwindow_windows.go has Edge's app window).

func allowForeground() {}

const envWindowBrowser = "DAWNGATE_LAUNCHER_BROWSER"

type appWindow struct {
	url    string
	how    string // "window" only in the tests' windows: here the page is always a browser's tab
	closed chan struct{}
	unseen chan struct{}
}

func openAppWindow(out io.Writer, url, _ string) *appWindow {
	return openWindow(out, url, windowSpec{main: true})
}

func openWindow(out io.Writer, url string, spec windowSpec) *appWindow {
	w := &appWindow{url: url, closed: make(chan struct{}), unseen: make(chan struct{})}
	close(w.unseen)
	if err := startBrowser(url); err != nil {
		fmt.Fprintf(out, "  launcher no browser opened (%v): open %s yourself\n", err, url)
	} else if spec.main {
		fmt.Fprintln(out, "  launcher the window: the default browser (closing it doesn't end Start-Client: Quit does)")
	}
	return w
}

func (w *appWindow) Closed() <-chan struct{} { return w.closed }

func (w *appWindow) Focus() { startBrowser(w.url) }

// Close: nothing to close (a browser tab is the player's).
func (w *appWindow) Close() {}

func showOwnConsole(bool) {}

// GameToFront: the browser's tab has nothing to hand over.
func (w *appWindow) GameToFront(pid int, done <-chan struct{}) {}

// Unseen: the browser's close is never seen.
func (w *appWindow) Unseen() <-chan struct{} { return w.unseen }

// Yield, Ask and Minimise: a browser's tab is the player's.
func (w *appWindow) Yield(pid int) {}
func (w *appWindow) Ask()          {}
func (w *appWindow) Minimise()     {}

// own: a browser's tab never is.
func (w *appWindow) own() bool { return w.how == "window" }
