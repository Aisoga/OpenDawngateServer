// Package appwin is the launcher's own window: a frameless Windows window of a fixed shape that shows one page of
// Start-Client's in an embedded WebView2 (the browser engine that ships with Windows 10 and 11), with none of a
// browser's behaviour: no tabs, no address, no context menu, no zoom, no reload keys, no text cursor on the page.
//
// It runs in a process of its own, which Start-Client starts from its own program file (Host in the parent, Main in
// the child), so that nothing the browser engine does (a failed start, a crash of its processes) can end Start-Client
// or the game. The two talk over the child's standard input and output, one JSON object a line:
//
//	parent -> child   the Options first, then Commands: focus, close, yield (a process may take the foreground),
//	                  front (hand the foreground to a window), min (minimise, the foreground left alone)
//	child  -> parent  Events: ready (the window exists, still off the screen, the loading logo in its place), shown
//	                  (the page drew itself: the window is on the screen), failed (why), closed; from a resizable
//	                  window also revealed (it is on the screen) and close (what became of a close, in words)
//
// The page talks to the window with window.chrome.webview.postMessage: "drag" (the mouse went down on the title
// strip: the window moves with it), "min", "close" and "shown". A resizable window's page also says "max" (maximise
// or restore), "size-top", "size-topleft" and "size-topright" (the mouse went down on the top edge), "close-yes" and
// "close-no" (its answer to a close), and is told {"event":"max","on":...} and {"event":"close","final":...} through
// its function window.appWindowEvent. Nothing else passes between page and window: the page's data and calls stay on
// its own HTTP API.
package appwin

import (
	"bufio"
	"encoding/json"
	"io"
)

// ChildFlag as the program's first argument runs Main instead of the program's own work.
const ChildFlag = "--launcher-window"

// The child's exit codes.
const (
	ExitClosed    = 0 // the window was closed (by the player or by the parent's close)
	ExitFailed    = 1 // the window or the browser engine failed
	ExitNoRuntime = 3 // no WebView2 runtime on this PC
	ExitUsage     = 2 // not started by Start-Client (no options on its input)
)

// Options is what the parent tells the child first.
type Options struct {
	URL   string `json:"url"`   // the page (a loopback address; the token in its fragment)
	Data  string `json:"data"`  // the browser engine's own folder (its profile)
	Title string `json:"title"` // the window's title (the taskbar, Alt+Tab)
	// Width and Height are the page's canvas in 96-dpi pixels; the window is that big times the screen's scale, made
	// smaller (same shape) when the screen is.
	Width  int `json:"width"`
	Height int `json:"height"`
	// Background is the window's colour before the page has drawn (0xRRGGBB).
	Background uint32 `json:"background"`
	// NoActivate shows the window without giving it the keyboard and leaves it behind the other windows (a test run
	// on a desktop somebody works at).
	NoActivate bool `json:"no_activate"`
	// DevTools allows the browser engine's developer tools (F12) and its context menu: for work on the page only.
	DevTools bool `json:"dev_tools"`
	// Splash keeps the window off the screen until the page has drawn itself and shows the loading logo meanwhile
	// (splash.go); without it the window is there at once, in its Background colour.
	Splash bool `json:"splash"`

	// The mod editor's window (MODED3a; frame_windows.go). Unset, the window is the launcher's: one fixed shape.
	//
	// Resizable: the window has a size of its own: Width and Height are its first size, MinWidth and MinHeight its
	// smallest (96-dpi pixels of the page), and it can be resized, maximised and snapped.
	Resizable bool `json:"resizable,omitempty"`
	MinWidth  int  `json:"min_width,omitempty"`
	MinHeight int  `json:"min_height,omitempty"`
	// Place is the file the window keeps its size, place and maximised state in ("": not kept; place.go).
	Place string `json:"place,omitempty"`
	// AskClose: every close goes to the page first (close.go).
	AskClose bool `json:"ask_close,omitempty"`
	// Class is the window's class name ("": the launcher's).
	Class string `json:"class,omitempty"`
}

// Command is a later line from the parent.
type Command struct {
	Cmd string `json:"cmd"` // focus, close, yield, front, min
	// PID (yield) is the process that may take the foreground from the window: the game Start-Client starts. HWND
	// (front) is the window that gets the foreground while the launcher's window still has it.
	PID  uint32 `json:"pid,omitempty"`
	HWND uint64 `json:"hwnd,omitempty"`
}

// Event is a line from the child.
type Event struct {
	Event string `json:"event"` // ready, shown, failed, closed; a resizable window's: revealed, close
	HWND  uint64 `json:"hwnd,omitempty"`
	Text  string `json:"text,omitempty"`
}

// Main is the child's whole run: it reads the Options from in, shows the window and returns the exit code when the
// window has closed. splash is the loading logo's picture (a PNG with transparency; nil: none).
func Main(in io.Reader, out io.Writer, splash []byte) int {
	r := bufio.NewReader(in)
	line, err := r.ReadBytes('\n')
	var opt Options
	if (err != nil && len(line) == 0) || json.Unmarshal(line, &opt) != nil || opt.URL == "" {
		io.WriteString(out, "This is the launcher's window, which Start-Client starts itself.\n")
		return ExitUsage
	}
	enc := json.NewEncoder(out)
	emit := func(e Event) { enc.Encode(e) }
	cmds := make(chan Command, 8)
	gone := make(chan struct{})
	go func() { // the parent's commands; its end (the parent is gone) closes the window
		defer close(gone)
		for {
			line, err := r.ReadBytes('\n')
			var c Command
			if len(line) > 0 && json.Unmarshal(line, &c) == nil && c.Cmd != "" {
				cmds <- c
			}
			if err != nil {
				return
			}
		}
	}()
	return run(opt, splash, cmds, gone, emit)
}
