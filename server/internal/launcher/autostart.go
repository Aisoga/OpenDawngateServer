package launcher

import "strings"

// Start with Windows (M49): a value under the user's own Run key starts Start-Client with --tray at the Windows login:
// no window, only the icon. The registry is the only place it is kept, so what the player changes in Windows' own list
// of startup programs counts too: that list leaves the value and marks it switched off beside it (StartupApproved, a
// binary value whose first byte is odd when it is off). It is off until the player turns it on.

// TrayFlag starts Start-Client without its window, for the start with Windows.
const TrayFlag = "tray"

// autostartRoot is the user's Run key; a test lane has a key of its own beside the Discord hook's, which nothing reads.
const (
	autostartRoot     = `Software\Microsoft\Windows\CurrentVersion\Run`
	autostartMarks    = `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`
	autostartTestRoot = discordTestRoot + `\Run`
	autostartName     = "OpenDawngate"
)

// runRegistry is the part of the registry it needs: urlRegistry, a delete, and a binary value's first byte.
type runRegistry interface {
	urlRegistry
	Delete(path, name string) error
	FirstByte(path, name string) (byte, bool)
}

// autostart is the start with Windows of one Start-Client.exe.
type autostart struct {
	reg   runRegistry
	root  string
	marks string // Windows' own switches
	exe   string
}

// newAutostart is the start with Windows for exe; test: under the test's own key.
func newAutostart(exe string, test bool) *autostart {
	s := &autostart{reg: autostartRegistry, root: autostartRoot, marks: autostartMarks, exe: exe}
	if test {
		s.root, s.marks = autostartTestRoot, autostartTestRoot+`\Approved`
	}
	return s
}

// autostartRegistry is the user's registry (the tests set a memRegistry, as discordRegistry).
var autostartRegistry runRegistry = userRegistry{}

// command is what Windows runs.
func (s *autostart) command() string { return `"` + s.exe + `" --` + TrayFlag }

// on says whether Windows starts this Start-Client.exe (another folder's isn't this one).
func (s *autostart) on() bool {
	v, ok := s.reg.Get(s.root, autostartName)
	if !ok || v != s.command() {
		return false
	}
	mark, ok := s.reg.FirstByte(s.marks, autostartName)
	return !ok || mark&1 == 0
}

func (s *autostart) set(on bool) error {
	if on {
		if err := s.reg.Set(s.root, autostartName, s.command()); err != nil {
			return err
		}
		return s.reg.Delete(s.marks, autostartName) // switched off in Windows' list before: on again
	}
	if v, ok := s.reg.Get(s.root, autostartName); !ok || v != s.command() { // another folder's launcher stays as it is
		return nil
	}
	return s.reg.Delete(s.root, autostartName)
}

// Delete removes a value (memRegistry is the tests').
func (m *memRegistry) Delete(path, name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.v, strings.ToLower(path)+"|"+name)
	return nil
}

func (m *memRegistry) FirstByte(path, name string) (byte, bool) {
	v, ok := m.Get(path, name)
	if v == "" {
		return 0, ok
	}
	return v[0], ok
}
