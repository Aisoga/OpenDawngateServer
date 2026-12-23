package modedit

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

// hideWindow keeps the compiler's process without a console window of its own.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000} // CREATE_NO_WINDOW
}

// explorer opens a folder's window with a file selected. Explorer reads its own command line, where the quotes stand
// around the path alone.
func explorer(file string) error {
	dir := os.Getenv("SystemRoot")
	if dir == "" {
		dir = `C:\Windows`
	}
	exe := filepath.Join(dir, "explorer.exe")
	cmd := exec.Command(exe)
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `"` + exe + `" /select,"` + file + `"`}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait() // its exit code says nothing: 1 also when the window opened
	return nil
}

// running reports whether the process pid still runs (its exit code is STILL_ACTIVE).
func running(pid int) bool {
	const queryLimited = 0x1000 // PROCESS_QUERY_LIMITED_INFORMATION
	h, err := syscall.OpenProcess(queryLimited, false, uint32(pid))
	if err != nil {
		return err == syscall.ERROR_ACCESS_DENIED // another user's, so it runs
	}
	defer syscall.CloseHandle(h)
	var code uint32
	return syscall.GetExitCodeProcess(h, &code) == nil && code == 259 // STILL_ACTIVE
}

// isInUse says whether err is Windows' refusal of a file or folder that another program holds open.
func isInUse(err error) bool {
	const sharing, lock = syscall.Errno(32), syscall.Errno(33) // ERROR_SHARING_VIOLATION, ERROR_LOCK_VIOLATION
	return errors.Is(err, sharing) || errors.Is(err, lock)
}
