//go:build !windows

package modedit

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

func hideWindow(*exec.Cmd) {}

func explorer(string) error { return errors.New("there is no Explorer here") }

// running reports whether the process pid still runs (signal 0).
func running(pid int) bool {
	p, err := os.FindProcess(pid)
	return err == nil && p.Signal(syscall.Signal(0)) == nil
}

func isInUse(error) bool { return false }
