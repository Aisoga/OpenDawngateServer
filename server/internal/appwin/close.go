package appwin

// Closing a window that asks its page first (Options.AskClose): the page's X, Alt+F4, the taskbar and Start-Client's
// close all arrive as WM_CLOSE. The page is asked; it answers "close-yes" (the window goes) or "close-no" (it stays:
// the page shows its question about unsaved changes and says "close-yes" itself when the player decides to leave). A
// page that doesn't answer in closeWait is closed. A final close (Start-Client is gone, nothing can be saved any
// more) only gives the page that time to put a draft away: its "close-no" doesn't hold.
//
// Not asked: a page that hasn't drawn itself yet, and Windows' shutdown.

// closeWait is how long the page has to answer (milliseconds).
const closeWait = 3000

// closing is the state of a close (the window's thread only).
type closing struct {
	asked bool // the page was asked and hasn't answered
	final bool
}

// What a step of a close asks of the window.
const (
	closeNothing = iota
	closeAsk     // ask the page (closing.final says how) and start the wait
	closeStay    // stop the wait
	closeGo      // the window goes
)

// want is a close (WM_CLOSE, or final: Start-Client is gone). shown: the page has drawn itself.
func (c *closing) want(shown, final bool) int {
	switch {
	case !shown:
		return closeGo
	case c.asked && (c.final || !final): // asked already: the wait goes on
		return closeNothing
	}
	c.asked, c.final = true, final
	return closeAsk
}

// answer is the page's: yes at any time, also without a question (the player decided to leave).
func (c *closing) answer(yes bool) int {
	switch {
	case yes:
		return closeGo
	case !c.asked || c.final:
		return closeNothing
	}
	c.asked = false
	return closeStay
}

// late is the end of the wait.
func (c *closing) late() int {
	if !c.asked {
		return closeNothing
	}
	return closeGo
}

// doubleClick says whether a mouse press on the strip follows the last one closely enough (the times in
// milliseconds, the places in pixels) to be the second half of a double click.
func doubleClick(sinceMS, limitMS int64, dx, dy, w, h int) bool {
	return sinceMS >= 0 && sinceMS <= limitMS && dx >= -w && dx <= w && dy >= -h && dy <= h
}
