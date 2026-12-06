package setup

import (
	"fmt"
	"syscall"
	"unsafe"
)

// userDocuments is the user's Documents folder as the game finds it: SHGetFolderPathW(CSIDL_PERSONAL) (COLLSKIN; the
// game asks the same CSIDL 0x05), so a redirected Documents folder is followed.
func userDocuments() (string, error) {
	proc := syscall.NewLazyDLL("shell32.dll").NewProc("SHGetFolderPathW")
	if err := proc.Find(); err != nil {
		return "", err
	}
	buf := make([]uint16, 260) // MAX_PATH
	const csidlPersonal = 0x05
	r, _, _ := proc.Call(0, csidlPersonal, 0, 0, uintptr(unsafe.Pointer(&buf[0])))
	if r != 0 {
		return "", fmt.Errorf("SHGetFolderPathW: 0x%08X", uint32(r))
	}
	return syscall.UTF16ToString(buf), nil
}
