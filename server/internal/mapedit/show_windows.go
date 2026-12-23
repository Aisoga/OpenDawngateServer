package mapedit

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

// explorer opens a folder's window. Explorer reads its own command line, so the path is quoted by hand.
func explorer(dir string) error {
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	exe := filepath.Join(root, "explorer.exe")
	cmd := exec.Command(exe)
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `"` + exe + `" "` + dir + `"`}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait() // its exit code says nothing: 1 also when the window opened
	return nil
}
