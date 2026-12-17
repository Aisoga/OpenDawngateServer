package setup

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// LockFile is the setup folder's lock: one setup at a time (Start-Server's and Start-Client's may be started together).
const LockFile = "setup.lock"

// ErrLocked: another process holds the setup folder's lock.
var ErrLocked = errors.New("another setup is running in this folder")

// Lock takes the setup folder's lock (creating the folder) and returns its release. A lock whose process has ended is
// taken over; one held by a running process is ErrLocked, with its pid in the message.
func Lock(root string) (func(), error) {
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, err
	}
	path := filepath.Join(root, LockFile)
	for try := 0; try < 2; try++ {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err == nil {
			fmt.Fprintf(f, "pid=%d\n", os.Getpid())
			if st := processStart(os.Getpid()); st != "" { // Linux: a reused pid isn't the holder (holderRunning)
				fmt.Fprintf(f, "started=%s\n", st)
			}
			f.Close()
			return func() { os.Remove(path) }, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		b, _ := os.ReadFile(path)
		held := parseRunLock(b) // its pid= and started= lines
		if holderRunning(held.Pid, held.Started) {
			return nil, fmt.Errorf("%w (pid %d; %s): wait until it has finished", ErrLocked, held.Pid, path)
		}
		os.Remove(path) // left by a process that ended
	}
	return nil, fmt.Errorf("%w: %s", ErrLocked, path)
}

// LockWait is Lock that waits up to wait while another setup holds the folder (two steps of one program that follow
// each other, such as the launcher's Play and the start of the server on this PC): it tries again every 200 ms and
// returns Lock's last answer.
func LockWait(root string, wait time.Duration) (func(), error) {
	deadline := time.Now().Add(wait)
	for {
		release, err := Lock(root)
		if err == nil || !errors.Is(err, ErrLocked) || !time.Now().Before(deadline) {
			return release, err
		}
		time.Sleep(200 * time.Millisecond)
	}
}
