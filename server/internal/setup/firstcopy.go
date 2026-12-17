package setup

// MakeClientCopy is only the player copy's first step: the build's files in <Root>\client\Dawngate, extracted from the
// archive (FindZip) when the folder is missing, missing files restored, after the free-space check. The launcher's
// first start (Start-Client's page) makes the copy with it before anything else uses the setup folder, so a failure
// can go back to its question; Client then finds the copy and does the rest. A copy whose extraction fails leaves no
// client\Dawngate behind (archive.Extract works in a .partial folder and renames it only after every file passed).
func (s *Setup) MakeClientCopy() error {
	if s.room([]string{s.ClientCopy()}) {
		s.ensureCopy("client copy", s.ClientCopy(), clientExempt)
	}
	return s.result()
}

// ClientCopyGaps lists the build's files the player copy misses or holds at another size (what the setup restores from
// Dawngate.zip; a patched file counts only when neither it nor its backup is there), as the setup's own check counts
// them. A copy that doesn't exist has none: it is extracted whole.
func (s *Setup) ClientCopyGaps() ([]string, error) {
	if !isDir(s.ClientCopy()) {
		return nil, nil
	}
	return s.copyGaps(s.ClientCopy(), clientExempt)
}
