package launcher

import "sync"

// launcherWindows is the launcher's window, which comes and goes while the launcher runs (M49): with a tray icon it is
// closed once the game is logged in and opened again at the game's end, and the window's X may leave only the icon.
// Closed means its process ends, not that it is hidden: the browser engine's memory is free for the game, and a new
// window is there within a second, behind the same logo as at the start. The page, its address and its token stay.
//
// Only a window of its own goes: a browser's window (no WebView2 on this PC) stays as it was before the tray icon.
type launcherWindows struct {
	open   func() *appWindow // opens one (nil: this start has no window)
	closed func()            // the player closed it (hide's close isn't theirs)
	opened func()            // one was opened or brought forward (nil: nothing)

	opening sync.Mutex // one opens or goes at a time
	mu      sync.Mutex
	w       *appWindow
	over    bool
}

// get is the window (nil: none now).
func (m *launcherWindows) get() *appWindow {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.w
}

// adopt takes a window that is open (the first start's page hands over its own).
func (m *launcherWindows) adopt(w *appWindow) {
	if w == nil {
		return
	}
	m.mu.Lock()
	m.w = w
	m.mu.Unlock()
	go func() {
		<-w.Closed()
		m.mu.Lock()
		theirs := m.w == w
		if theirs {
			m.w = nil
		}
		m.mu.Unlock()
		if theirs && m.closed != nil {
			m.closed()
		}
	}()
}

// show brings the window forward, or opens one (it may wait for that: not on the tray icon's thread).
func (m *launcherWindows) show() {
	m.opening.Lock()
	defer m.opening.Unlock()
	m.mu.Lock()
	w, over := m.w, m.over
	m.mu.Unlock()
	switch {
	case over:
		return
	case w != nil:
		w.Focus()
	case m.open == nil:
		return
	default:
		allowForeground() // the click on the icon was this process's; the window is another one
		m.adopt(m.open())
	}
	if m.opened != nil {
		m.opened()
	}
}

// hide closes the window on purpose (false: there is none of its own).
func (m *launcherWindows) hide() bool {
	m.opening.Lock()
	defer m.opening.Unlock()
	m.mu.Lock()
	w := m.w
	if w == nil || !w.own() {
		m.mu.Unlock()
		return false
	}
	m.w = nil
	m.mu.Unlock()
	w.Close()
	return true
}

// end closes the window for good.
func (m *launcherWindows) end() {
	m.mu.Lock()
	m.over = true
	w := m.w
	m.w = nil
	m.mu.Unlock()
	if w != nil {
		w.Close()
	}
}
