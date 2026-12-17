package launcher

import (
	"errors"
	"runtime"
	"syscall"
	"unsafe"
)

// The first start's dialogs (LAUNCH3): Browse's folder dialog (shell32 SHBrowseForFolderW, the new dialog style with
// an edit box and "Make New Folder") and "I already have Dawngate.zip"'s file dialog (pickZipFor, console_windows.go),
// both owned by the launcher's window so they open in front of it. Not run by any test (they would open on the
// desktop): the tests replace them (launcherPickFolder, launcherPickZip).

var (
	shell32                          = syscall.NewLazyDLL("shell32.dll")
	procSHBrowseForFolderW           = shell32.NewProc("SHBrowseForFolderW")
	procSHGetPathFromIDListW         = shell32.NewProc("SHGetPathFromIDListW")
	procCoTaskMemFree                = ole32.NewProc("CoTaskMemFree")
	procSendMessageW                 = user32.NewProc("SendMessageW")
	browseCallback                   = syscall.NewCallback(browseInit)
	errDialogCancelled               = errors.New("cancelled")
	browseFlags              uint32  = 0x0001 | 0x0010 | 0x0040 // BIF_RETURNONLYFSDIRS | BIF_EDITBOX | BIF_NEWDIALOGSTYLE
	bffmSetSelectionW        uintptr = 0x0400 + 103             // WM_USER + 103
)

// browseInfo is BROWSEINFOW.
type browseInfo struct {
	owner       uintptr
	root        uintptr
	displayName *uint16
	title       *uint16
	flags       uint32
	callback    uintptr
	lParam      uintptr
	image       int32
}

// browseInit selects the initial folder (lpData) when the dialog is ready (BFFM_INITIALIZED).
func browseInit(hwnd, msg, lParam, data uintptr) uintptr {
	if msg == 1 && data != 0 {
		procSendMessageW.Call(hwnd, bffmSetSelectionW, 1, data)
	}
	return 0
}

// pickFolderFor shows the folder dialog owned by owner, starting at initialDir; an error when it was cancelled.
func pickFolderFor(owner uintptr, initialDir string) (string, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if r, _, _ := procCoInitializeEx.Call(0, 2); r == 0 || r == 1 { // a single-threaded apartment, ours to undo
		defer procCoUninitialize.Call()
	}
	name := make([]uint16, 260)
	title, _ := syscall.UTF16PtrFromString("Where should Dawngate be installed?")
	bi := browseInfo{owner: owner, displayName: &name[0], title: title, flags: browseFlags, callback: browseCallback}
	var start *uint16
	if initialDir != "" {
		start, _ = syscall.UTF16PtrFromString(initialDir)
		bi.lParam = uintptr(unsafe.Pointer(start))
	}
	pidl, _, _ := procSHBrowseForFolderW.Call(uintptr(unsafe.Pointer(&bi)))
	runtime.KeepAlive(start)
	if pidl == 0 {
		return "", errDialogCancelled
	}
	defer procCoTaskMemFree.Call(pidl)
	buf := make([]uint16, 1024)
	if ok, _, _ := procSHGetPathFromIDListW.Call(pidl, uintptr(unsafe.Pointer(&buf[0]))); ok == 0 {
		return "", errors.New("that place is not a folder on a drive")
	}
	return syscall.UTF16ToString(buf), nil
}

// windowHandle is the launcher's window for a dialog to belong to: its own window, else a visible top-level window of
// the Edge app window (0: none, or the default browser).
func (w *appWindow) windowHandle() uintptr {
	if w == nil {
		return 0
	}
	w.mu.Lock()
	pid, hwnd := w.pid, w.hwnd
	w.mu.Unlock()
	if hwnd != 0 {
		return hwnd
	}
	if pid == 0 {
		return 0
	}
	for _, h := range windowsOf(uint32(pid)) {
		if v, _, _ := procIsWindowVisible.Call(uintptr(h)); v != 0 {
			return uintptr(h)
		}
	}
	return 0
}
