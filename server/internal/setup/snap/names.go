package snap

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"

	"dawngate/server/internal/setup/pytext"
)

// Names lists an archive file's entry names without reading its payloads: the header, then the name table at the
// file's end (the index before it is not read). A skin compiler looks texture paths up this way in every archive.
func Names(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	var h [HeaderSize]byte
	if _, err := f.ReadAt(h[:], 0); err != nil || string(h[:4]) != Magic {
		return nil, errors.New("snap: not a .snap archive")
	}
	count, namesSize := int64(binary.LittleEndian.Uint32(h[8:])), int64(binary.LittleEndian.Uint32(h[12:]))
	if namesSize > st.Size()-HeaderSize-count*EntrySize || namesSize < 0 {
		return nil, fmt.Errorf("snap: %s: the name table (%d B) exceeds the file", path, namesSize)
	}
	names := make([]byte, namesSize)
	if _, err := f.ReadAt(names, st.Size()-namesSize); err != nil {
		return nil, err
	}
	var out []string
	for len(names) > 0 && int64(len(out)) < count {
		end := bytes.IndexByte(names, 0)
		if end < 0 {
			return nil, fmt.Errorf("snap: %s: a name without its end", path)
		}
		out = append(out, pytext.DecodeUTF8(names[:end]))
		names = names[end+1:]
	}
	return out, nil
}
