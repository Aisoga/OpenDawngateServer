package modctool

import (
	"fmt"
	"syscall"
)

// heldBy is an error while any program has the file open: it opens the file for itself alone.
func heldBy(file string) error {
	p, err := syscall.UTF16PtrFromString(file)
	if err != nil {
		return err
	}
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		return fmt.Errorf("%s: %v", file, err)
	}
	return syscall.CloseHandle(h)
}
