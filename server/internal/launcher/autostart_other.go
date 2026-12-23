//go:build !windows

package launcher

import "errors"

func (userRegistry) Delete(string, string) error { return errors.ErrUnsupported }

func (userRegistry) FirstByte(string, string) (byte, bool) { return 0, false }
