//go:build !windows

package tray

// Tray is the icon (never one here).
type Tray struct{}

// Start has no icon to show on this system.
func Start(Options) (*Tray, error) { return nil, ErrUnsupported }

func (*Tray) Notify(Note) error { return ErrUnsupported }
func (*Tray) Clear(string)      {}
func (*Tray) SetTip(string)     {}
func (*Tray) SetMuted(bool)     {}
func (*Tray) Close()            {}
