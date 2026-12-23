package launcher

import (
	"syscall"
	"unsafe"
)

var procRegDeleteValueW = advapi32.NewProc("RegDeleteValueW")

// Delete removes a value (none there: nothing to do).
func (userRegistry) Delete(path, name string) error {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	n, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	const notFound = 2 // ERROR_FILE_NOT_FOUND
	var h syscall.Handle
	if r, _, _ := procRegOpenKeyExW.Call(hkeyCurrentUser, uintptr(unsafe.Pointer(p)), 0, keyWrite, uintptr(unsafe.Pointer(&h))); r != 0 {
		if r == notFound {
			return nil
		}
		return syscall.Errno(r)
	}
	defer procRegCloseKey.Call(uintptr(h))
	if r, _, _ := procRegDeleteValueW.Call(uintptr(h), uintptr(unsafe.Pointer(n))); r != 0 && r != notFound {
		return syscall.Errno(r)
	}
	return nil
}

// FirstByte is the first byte of a binary value.
func (userRegistry) FirstByte(path, name string) (byte, bool) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, false
	}
	n, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return 0, false
	}
	var h syscall.Handle
	if r, _, _ := procRegOpenKeyExW.Call(hkeyCurrentUser, uintptr(unsafe.Pointer(p)), 0, keyRead, uintptr(unsafe.Pointer(&h))); r != 0 {
		return 0, false
	}
	defer procRegCloseKey.Call(uintptr(h))
	const regBinary = 3
	var typ uint32
	var buf [64]byte
	size := uint32(len(buf))
	if r, _, _ := procRegQueryValueEx.Call(uintptr(h), uintptr(unsafe.Pointer(n)), 0, uintptr(unsafe.Pointer(&typ)),
		uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size))); r != 0 || typ != regBinary || size == 0 {
		return 0, false
	}
	return buf[0], true
}
