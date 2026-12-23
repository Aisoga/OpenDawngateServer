package modedit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"dawngate/server/internal/setup/modc"
)

// The scratch folder is <Data>\work\<pid>: check\<id> is the mod as the page has it now, vet\<id> a mod.json alone.
// Only the compiler's goroutine uses it. A mod's mod.json is always a new file there; its other files are hard links
// to the mod's own (copies where a link can't be made), since the compiler reads nothing through a symbolic link or a
// junction. No call opens a file that is there for writing (writeNew), and only the scratch folder's own names are ever
// removed, so nothing can be written through a link.

// scratch is the folder and what lies in it.
type scratch struct {
	dir   string
	mod   string // the id of the one mod in check\
	files string // the listing of its folder in mods\ when it was made
}

var (
	errLink = &apiError{422, "link", "This mod's folder holds a link to another place. The editor opens only folders " +
		"with plain files: put the files themselves there."}
	errTooBig = &apiError{422, "limit", fmt.Sprintf("This mod's folder is too large: a mod holds at most %d files and %d MB.",
		modc.MaxPackageFiles, modc.MaxPackageBytes>>20)}
)

// source is one file or folder of a mod's folder.
type source struct {
	rel      string // with /
	dir      bool
	size     int64
	readOnly bool
	stamp    string
}

// isName says whether a file's name is one of the format's (mod.json, card.png, maps, skins). Windows doesn't tell
// Mod.json and mod.json apart: both open the same file.
func isName(name, known string) bool { return strings.EqualFold(name, known) }

// modFileName is the spelling of a folder's mod.json.
func modFileName(dir string) string {
	name := modc.FileName
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if e.Name() == modc.FileName {
			return modc.FileName
		} else if isName(e.Name(), modc.FileName) {
			name = e.Name()
		}
	}
	return name
}

// writeNew writes b into a new file: one that is there loses its name first, so another file's link stays as it is.
func writeNew(file string, b []byte, sync bool) error {
	if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil && sync {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// listFolder lists a mod's folder without mod.json, at most one entry past the format's limit. A link is an error,
// wherever it stands: the walk goes on past the limit to find one, so nobody who asked here first reads through a link.
func listFolder(dir string) (out []source, err error) {
	if st, err := os.Lstat(dir); err != nil {
		return nil, err
	} else if !st.IsDir() {
		return nil, errLink
	}
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil || rel == "." {
			return err
		}
		if t := d.Type(); t != 0 && t != fs.ModeDir { // a symbolic link, a junction, a device
			return errLink
		}
		if isName(rel, modc.FileName) || len(out) > modc.MaxPackageFiles {
			return nil
		}
		st, err := d.Info()
		if err != nil {
			return err
		}
		s := source{rel: filepath.ToSlash(rel), dir: d.IsDir(), size: st.Size(), readOnly: st.Mode()&0o200 == 0}
		if s.dir {
			s.stamp = s.rel + "/"
		} else {
			s.stamp = fmt.Sprintf("%s %d %d", s.rel, st.Size(), st.ModTime().UnixNano())
		}
		out = append(out, s)
		return nil
	})
	return out, err
}

// linkFile makes the hard link; a test replaces it.
var linkFile = os.Link

// put makes check\<id> the mod in src with doc as its mod.json, and gives the folder. The file keeps the player's
// spelling: the compiler refuses a Mod.json, and the game leaves such a mod out until a save sets it right.
func (s *scratch) put(id, src string, doc []byte) (string, error) {
	dst := filepath.Join(s.dir, "check", id)
	list, err := listFolder(src)
	if err != nil {
		return "", err
	}
	var stamps []string
	for _, f := range list {
		stamps = append(stamps, f.stamp)
	}
	files := strings.Join(stamps, "\n")
	if s.mod != id || s.files != files {
		s.mod = ""
		if err := os.RemoveAll(filepath.Join(s.dir, "check")); err != nil {
			return "", err
		}
		if err := os.MkdirAll(dst, 0o755); err != nil {
			return "", err
		}
		var copied int64
		for _, f := range list {
			from, to := filepath.Join(src, filepath.FromSlash(f.rel)), filepath.Join(dst, filepath.FromSlash(f.rel))
			if f.dir {
				if err := os.Mkdir(to, 0o755); err != nil {
					return "", err
				}
				continue
			}
			// a read-only file is copied: removing a link to it could take the attribute from the file itself
			if !f.readOnly && linkFile(from, to) == nil {
				continue
			}
			if copied += f.size; copied > modc.MaxPackageBytes {
				return "", errTooBig
			}
			if err := copyFile(from, to); err != nil {
				return "", err
			}
		}
		s.mod, s.files = id, files
	}
	return dst, writeNew(filepath.Join(dst, modFileName(src)), doc, false)
}

// vet makes vet\<id> a folder with doc alone.
func (s *scratch) vet(id string, doc []byte) (string, error) {
	dir := filepath.Join(s.dir, "vet", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, writeNew(filepath.Join(dir, modc.FileName), doc, false)
}

// clean takes the scratch folder out of a JSON answer's texts: a finding names mod.json, not our copy of it.
func (s *scratch) clean(b []byte, id string) []byte {
	for _, sub := range []string{"check", "vet"} {
		dir := filepath.Join(s.dir, sub, id)
		for _, d := range []string{dir, filepath.ToSlash(dir)} {
			q, _ := json.Marshal(d)
			q = q[1 : len(q)-1]
			b = bytes.ReplaceAll(b, append(bytes.Clone(q), `\\`...), nil)
			b = bytes.ReplaceAll(b, append(bytes.Clone(q), '/'), nil)
			b = bytes.ReplaceAll(b, q, []byte("the mod's folder"))
		}
	}
	return b
}

// copyFile copies one plain file into a new one.
func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return err
}

// ownDir is parent\<pid>, this process's own folder. What a dead process of the same number left in it goes, and so do
// the folders of processes that no longer run.
func ownDir(parent string) string {
	ents, _ := os.ReadDir(parent)
	for _, e := range ents {
		if pid, err := strconv.Atoi(e.Name()); err == nil && (pid == os.Getpid() || !running(pid)) {
			os.RemoveAll(filepath.Join(parent, e.Name()))
		}
	}
	return filepath.Join(parent, strconv.Itoa(os.Getpid()))
}
