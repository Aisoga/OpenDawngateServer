//go:build !windows

package appwin

// Available: the launcher's own window exists on Windows only.
func Available() (string, bool) { return "", false }

func run(opt Options, splash []byte, cmds <-chan Command, gone <-chan struct{}, emit func(Event)) int {
	emit(Event{Event: "failed", Text: "the launcher's window needs Windows"})
	return ExitFailed
}
