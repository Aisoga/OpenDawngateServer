//go:build !windows

package launcher

import (
	"fmt"
	"io"
)

// The launcher's window off Windows: the default browser (appwindow_windows.go has Edge's app window).

func allowForeground() {}

type appWindow struct {
	url    string
	closed chan struct{}
}

func openAppWindow(out io.Writer, url, _ string) *appWindow {
	w := &appWindow{url: url, closed: make(chan struct{})}
	if err := startBrowser(url); err != nil {
		fmt.Fprintf(out, "  launcher no browser opened (%v): open %s yourself\n", err, url)
	} else {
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
