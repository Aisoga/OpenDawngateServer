//go:build !windows

package launcher

import "errors"

// The first start's dialogs exist on Windows only (launcherfirst_windows.go); elsewhere the page's fields are typed.

func pickZipFor(uintptr, string) (string, error) { return "", errors.ErrUnsupported }

func pickFolderFor(uintptr, string) (string, error) { return "", errors.ErrUnsupported }

func (w *appWindow) windowHandle() uintptr { return 0 }
