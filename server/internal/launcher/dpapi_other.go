//go:build !windows

package launcher

import "errors"

// errNoDPAPI: Start-Client keeps a login only on Windows (DPAPI, dpapi_windows.go); elsewhere "Stay logged in" keeps
// nothing and the player logs in by password at each start.
var errNoDPAPI = errors.New("kept logins need Windows' DPAPI")

func protect([]byte) ([]byte, error)   { return nil, errNoDPAPI }
func unprotect([]byte) ([]byte, error) { return nil, errNoDPAPI }
