// Package tray is Start-Client's icon in the notification area of the Windows taskbar, with its menu and its
// notifications (M49). It is a hidden window on a thread of its own in Start-Client's process and the shell's
// Shell_NotifyIcon: no other program, no module, nothing to install. On another system, and where the shell takes no
// icon, Start returns an error and the caller goes on without one.
//
// The callbacks (Options.Menu, Open, Pick, NoteClick) run on the icon's own thread, so they must not wait: whatever
// takes time belongs into a goroutine.
package tray

import "errors"

// ErrUnsupported is Start's answer where there is no notification area.
var ErrUnsupported = errors.New("no notification area on this system")

// Item is a line of the icon's menu.
type Item struct {
	ID        int    // what Pick gets (1 to 0x7FFF); 0 for a separator, a title or a line with a menu of its own
	Text      string // an & is shown as one
	Separator bool
	Disabled  bool
	Checked   bool
	Default   bool   // drawn bold: what a double click on the icon does
	Sub       []Item // its own menu
}

// Note is a notification. Title is cut at 63 characters and Text at 255 (the shell's limits).
type Note struct {
	ID     string // what NoteClick gets
	Title  string
	Text   string
	Silent bool // no sound
}

// Options is what Start needs.
type Options struct {
	Tip       string          // the icon's tooltip (at most 127 characters)
	Menu      func() []Item   // the menu, asked for each time it opens
	Pick      func(id int)    // a line of the menu was picked
	Muted     bool            // the icon starts with the mute mark (SetMuted)
	Click     func()          // a click on the icon: it switches the mute mark, which SetMuted then sets right (nil: Open)
	Open      func()          // a double click, or Enter on the icon
	NoteClick func(id string) // a click on the last notification shown
	Logf      func(format string, a ...any)
}

func (o Options) logf(format string, a ...any) {
	if o.Logf != nil {
		o.Logf(format, a...)
	}
}

// cut is s in at most n UTF-16 units, without half a pair at its end.
func cut(u []uint16, n int) []uint16 {
	if len(u) <= n {
		return u
	}
	if c := u[n-1]; c >= 0xD800 && c < 0xDC00 {
		n--
	}
	return u[:n]
}
