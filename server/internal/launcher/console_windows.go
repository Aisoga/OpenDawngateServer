package launcher

import (
	"errors"
	"fmt"
	"log"
	"os"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32                  = syscall.NewLazyDLL("kernel32.dll")
	procGetConsoleProcessList = kernel32.NewProc("GetConsoleProcessList")
	procGetConsoleWindow      = kernel32.NewProc("GetConsoleWindow")
	procAllocConsole          = kernel32.NewProc("AllocConsole")
	procAttachConsole         = kernel32.NewProc("AttachConsole")
	procSetConsoleCtrlHandler = kernel32.NewProc("SetConsoleCtrlHandler")
	comdlg32                  = syscall.NewLazyDLL("comdlg32.dll")
	procGetOpenFileNameW      = comdlg32.NewProc("GetOpenFileNameW")
	ole32                     = syscall.NewLazyDLL("ole32.dll")
	procCoInitializeEx        = ole32.NewProc("CoInitializeEx")
	procCoUninitialize        = ole32.NewProc("CoUninitialize")
)

// OwnConsole reports whether this program is the only one attached to its console: it was started by a double-click
// (Windows made the console for it), so the window closes when it exits and a message must wait for Enter.
func OwnConsole() bool {
	var pids [4]uint32
	n, _, _ := procGetConsoleProcessList.Call(uintptr(unsafe.Pointer(&pids[0])), uintptr(len(pids)))
	return n == 1
}

// Start-Client.exe is built as a windowed program (make_release.ps1: -H=windowsgui), so that a double-click shows no
// console before the launcher's window: Windows makes a console for a console program before its first instruction
// runs, and nothing the program does afterwards takes that flash away. The rest of Start-Client still talks to a
// console (its lines, a question, Ctrl+C, the wait for Enter after an error), so PrepareConsole gives it one first
// thing:
//
//   - started hidden by a script (STARTUPINFO: SW_HIDE, as Start-Process -WindowStyle Hidden does): a console of its
//     own, which Windows makes hidden then, and which stays hidden (what a console program got from such a start);
//   - started from a console (a command line, a batch file, the updated Start-Client by the old one): that console;
//   - else (a double-click, a shortcut, Discord's Join): a console of its own that is made hidden. It shows when the
//     console is the program's face after all: without the launcher (launcher = off, the map editor, --check), with
//     the launcher's page in a browser, and before a message waits for Enter (showOwnConsole).
//
// A console that comes after the program's start has two costs, both paid here: the standard streams are bound to
// it by hand, and Go's own Ctrl+C handler is gone (Windows forgets the handlers when a console is made or joined),
// so one is installed that feeds interrupt.go's channels.
//
// A build as a console program (go build without the flag) finds its console already there: nothing is done, and
// hideOwnConsole hides it once the launcher's window is ready, as before.

// ownConsoleEnv names the console window (hex) that Start-Client made hidden or hid itself: only that one is ever
// shown again. It is in the environment so that the updated Start-Client, which runs in the old one's console,
// knows it too.
const ownConsoleEnv = "DAWNGATE_OWN_CONSOLE"

// envKeepConsole set keeps the console visible from the start (the launcher's lines while its window shows).
const envKeepConsole = "DAWNGATE_LAUNCHER_CONSOLE"

// consoleProcesses is how many programs are attached to this program's console (0: it has none).
func consoleProcesses() int {
	var pids [4]uint32
	n, _, _ := procGetConsoleProcessList.Call(uintptr(unsafe.Pointer(&pids[0])), uintptr(len(pids)))
	return int(n)
}

// streamUsable reports whether a standard handle the program was started with leads anywhere (a file, a pipe, NUL).
// A windowed program started from a console gets none.
func streamUsable(h syscall.Handle) bool {
	if h == 0 || h == syscall.InvalidHandle {
		return false
	}
	t, err := syscall.GetFileType(h)
	return err == nil && t != 0 // FILE_TYPE_UNKNOWN
}

// PrepareConsole gives the windowed Start-Client its console (see above). Call it before anything is read or written.
func PrepareConsole() {
	if consoleProcesses() > 0 {
		return // a console program's build
	}
	ids := [3]int{syscall.STD_INPUT_HANDLE, syscall.STD_OUTPUT_HANDLE, syscall.STD_ERROR_HANDLE}
	var given [3]syscall.Handle // the streams it was started with (a redirection)
	for i, id := range ids {
		if h, err := syscall.GetStdHandle(id); err == nil && streamUsable(h) {
			given[i] = h
		}
	}
	// what the starter asked for the first window (STARTUPINFO, kept in the process parameters): AllocConsole reads it
	pp := windows.RtlGetCurrentPeb().ProcessParameters
	const useShowWindow = 0x1 // STARTF_USESHOWWINDOW
	switch {
	case pp.WindowFlags&useShowWindow != 0 && pp.ShowWindowFlags == 0: // SW_HIDE
		if r, _, _ := procAllocConsole.Call(); r == 0 {
			return
		}
	case attachParentConsole():
	case strings.TrimSpace(os.Getenv(envKeepConsole)) != "":
		if r, _, _ := procAllocConsole.Call(); r == 0 {
			return
		}
	default:
		flags, show := pp.WindowFlags, pp.ShowWindowFlags
		pp.WindowFlags, pp.ShowWindowFlags = flags|useShowWindow, 0
		r, _, _ := procAllocConsole.Call()
		pp.WindowFlags, pp.ShowWindowFlags = flags, show
		if r == 0 {
			return
		}
		if h, _, _ := procGetConsoleWindow.Call(); h != 0 {
			if v, _, _ := procIsWindowVisible.Call(h); v == 0 {
				os.Setenv(ownConsoleEnv, fmt.Sprintf("%x", h))
			}
		}
	}
	names := [3]string{"CONIN$", "CONOUT$", "CONOUT$"}
	for i, id := range ids {
		if given[i] != 0 {
			windows.SetStdHandle(uint32(id), windows.Handle(given[i])) // AllocConsole may have put the console's there
			continue
		}
		f, err := os.OpenFile(names[i], os.O_RDWR, 0)
		if err != nil {
			continue
		}
		windows.SetStdHandle(uint32(id), windows.Handle(f.Fd()))
		switch i {
		case 0:
			os.Stdin = f
		case 1:
			os.Stdout = f
		case 2:
			os.Stderr = f
			log.SetOutput(f) // the log package took the old one at its start
		}
	}
	procSetConsoleCtrlHandler.Call(syscall.NewCallback(consoleCtrl), 1)
}

// attachParentConsole joins the console of the program that started this one (false: it has none).
func attachParentConsole() bool {
	r, _, _ := procAttachConsole.Call(^uintptr(0)) // ATTACH_PARENT_PROCESS
	return r != 0
}

// consoleCtrl is the windowed build's console handler (Windows calls it on a thread of its own): Ctrl+C and
// Ctrl+Break are os.Interrupt, the console's close, a logoff and a shutdown SIGTERM, as in Go's runtime. After the
// last three Windows ends the program as soon as the handler returns, so it doesn't while somebody cleans up.
func consoleCtrl(event uint32) uintptr {
	switch event {
	case 0, 1: // CTRL_C_EVENT, CTRL_BREAK_EVENT
		if deliverInterrupt(os.Interrupt) {
			return 1
		}
	case 2, 5, 6: // CTRL_CLOSE_EVENT, CTRL_LOGOFF_EVENT, CTRL_SHUTDOWN_EVENT
		if deliverInterrupt(syscall.SIGTERM) {
			select {}
		}
	}
	return 0
}

// hideOwnConsole hides the console once the launcher's own window is ready (the window is the program then). Only a
// console that is this program's alone, and only one that shows: the windowed build's is hidden from the start.
func hideOwnConsole() {
	if !OwnConsole() || strings.TrimSpace(os.Getenv(envKeepConsole)) != "" {
		return
	}
	h, _, _ := procGetConsoleWindow.Call()
	if h == 0 {
		return
	}
	if v, _, _ := procIsWindowVisible.Call(h); v != 0 {
		os.Setenv(ownConsoleEnv, fmt.Sprintf("%x", h))
		procShowWindow.Call(h, 0) // SW_HIDE
	}
}

// showOwnConsole shows the console that Start-Client made hidden or hid (no other: a script's hidden console stays
// hidden): front as the program's face or for a message that waits for Enter, in front with the keyboard; else
// without taking the keyboard (beside the launcher's page in a browser).
func showOwnConsole(front bool) {
	h, _, _ := procGetConsoleWindow.Call()
	if h == 0 || os.Getenv(ownConsoleEnv) != fmt.Sprintf("%x", h) {
		return
	}
	if v, _, _ := procIsWindowVisible.Call(h); v != 0 {
		return
	}
	if front && os.Getenv(envWindowNoActivate) == "" { // a test run takes no keyboard from whoever works at this PC
		procShowWindow.Call(h, 1) // SW_SHOWNORMAL
		procSetForegroundWindow.Call(h)
	} else {
		procShowWindow.Call(h, 4) // SW_SHOWNOACTIVATE
	}
}

// IsConsole reports whether f is a console (not a file or a pipe).
func IsConsole(f *os.File) bool {
	var mode uint32
	return syscall.GetConsoleMode(syscall.Handle(f.Fd()), &mode) == nil
}

// openFileName is OPENFILENAMEW.
type openFileName struct {
	structSize    uint32
	owner         uintptr
	instance      uintptr
	filter        *uint16
	customFilter  *uint16
	maxCustFilter uint32
	filterIndex   uint32
	file          *uint16
	maxFile       uint32
	fileTitle     *uint16
	maxFileTitle  uint32
	initialDir    *uint16
	title         *uint16
	flags         uint32
	fileOffset    uint16
	fileExtension uint16
	defExt        *uint16
	custData      uintptr
	hook          uintptr
	templateName  *uint16
	reserved      uintptr
	reserved2     uint32
	flagsEx       uint32
}

// PickZip shows Windows' file dialog for Dawngate.zip (comdlg32 GetOpenFileNameW, owned by the console window) and
// returns the chosen path; an error when it was cancelled.
func PickZip(initialDir string) (string, error) {
	owner, _, _ := procGetConsoleWindow.Call()
	return pickZipFor(owner, initialDir)
}

// pickZipFor is PickZip's dialog owned by the window owner (0: none; the launcher's page passes its window).
func pickZipFor(owner uintptr, initialDir string) (string, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	// the Explorer-style dialog wants a single-threaded COM apartment on its thread (CoInitializeEx, STA)
	if r, _, _ := procCoInitializeEx.Call(0, 2); r == 0 || r == 1 { // S_OK, S_FALSE: ours to undo
		defer procCoUninitialize.Call()
	}
	filter := []uint16{}
	for _, s := range []string{"Dawngate.zip", "Dawngate.zip;*.zip", "All files", "*.*"} {
		u, _ := syscall.UTF16FromString(s)
		filter = append(filter, u...)
	}
	filter = append(filter, 0)
	buf := make([]uint16, 1024)
	title, _ := syscall.UTF16PtrFromString("Where is Dawngate.zip?")
	var dir *uint16
	if initialDir != "" {
		dir, _ = syscall.UTF16PtrFromString(initialDir)
	}
	ofn := openFileName{owner: owner, filter: &filter[0], filterIndex: 1, file: &buf[0], maxFile: uint32(len(buf)),
		initialDir: dir, title: title,
		flags: 0x00001000 | 0x00000800 | 0x00000008 | 0x00080000} // FILEMUSTEXIST | PATHMUSTEXIST | NOCHANGEDIR | EXPLORER
	ofn.structSize = uint32(unsafe.Sizeof(ofn))
	ok, _, _ := procGetOpenFileNameW.Call(uintptr(unsafe.Pointer(&ofn)))
	if ok == 0 {
		return "", errors.New("cancelled")
	}
	return syscall.UTF16ToString(buf), nil
}
