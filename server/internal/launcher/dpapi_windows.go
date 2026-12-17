package launcher

import (
	"errors"
	"syscall"
	"unsafe"
)

// Windows' Data Protection API (DPAPI) for the launcher's kept login (keptlogin.go): CryptProtectData ties the bytes to
// the Windows user (their logon secret), so a copy of the file on another PC or under another user decrypts to
// nothing. Called through syscall (no new module, ADR-4).

var (
	crypt32                = syscall.NewLazyDLL("crypt32.dll")
	procCryptProtectData   = crypt32.NewProc("CryptProtectData")
	procCryptUnprotectData = crypt32.NewProc("CryptUnprotectData")
	procLocalFree          = syscall.NewLazyDLL("kernel32.dll").NewProc("LocalFree")
)

// dataBlob is DATA_BLOB.
type dataBlob struct {
	n uint32
	p *byte
}

func blobOf(b []byte) *dataBlob {
	if len(b) == 0 {
		return &dataBlob{}
	}
	return &dataBlob{n: uint32(len(b)), p: &b[0]}
}

// cryptprotectUIForbidden: CRYPTPROTECT_UI_FORBIDDEN, never a prompt.
const cryptprotectUIForbidden = 0x1

// keptLoginEntropy is DPAPI's optional entropy: our own constant, so another program of the user that calls
// CryptUnprotectData on the file without it gets an error (a speed bump, not a secret).
var keptLoginEntropy = []byte("Dawngate kept login 1")

// protect encrypts b for the current Windows user.
func protect(b []byte) ([]byte, error) {
	var out dataBlob
	r, _, err := procCryptProtectData.Call(uintptr(unsafe.Pointer(blobOf(b))), 0,
		uintptr(unsafe.Pointer(blobOf(keptLoginEntropy))), 0, 0, cryptprotectUIForbidden, uintptr(unsafe.Pointer(&out)))
	if r == 0 {
		return nil, errors.New("CryptProtectData: " + err.Error())
	}
	return takeBlob(out), nil
}

// unprotect decrypts what protect wrote, for the same Windows user.
func unprotect(b []byte) ([]byte, error) {
	if len(b) == 0 {
		return nil, errors.New("CryptUnprotectData: empty")
	}
	var out dataBlob
	r, _, err := procCryptUnprotectData.Call(uintptr(unsafe.Pointer(blobOf(b))), 0,
		uintptr(unsafe.Pointer(blobOf(keptLoginEntropy))), 0, 0, cryptprotectUIForbidden, uintptr(unsafe.Pointer(&out)))
	if r == 0 {
		return nil, errors.New("CryptUnprotectData: " + err.Error())
	}
	return takeBlob(out), nil
}

// takeBlob copies a blob DPAPI allocated and frees it.
func takeBlob(b dataBlob) []byte {
	if b.p == nil {
		return nil
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(b.p)))
	return append([]byte(nil), unsafe.Slice(b.p, b.n)...)
}
