//go:build !windows

package setup

import "errors"

// userDocuments: the game's Documents folder exists only on Windows (under Wine it is the prefix's, which this setup
// doesn't look into), so the client bakes its portrait cache itself.
func userDocuments() (string, error) {
	return "", errors.New("not Windows")
}
