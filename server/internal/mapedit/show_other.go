//go:build !windows

package mapedit

import "errors"

func explorer(string) error { return errors.New("there is no Explorer here") }
