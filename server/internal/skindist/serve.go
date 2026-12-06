package skindist

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"dawngate/server/internal/pkgdist"
	"dawngate/server/internal/setup/skinc"
	"dawngate/server/internal/setup/skinset"
)

// Served is what a server hands out, fixed at its start: the skins of the host copy's record (the setup's: what the
// match host holds and dgserver offers) whose package in the skins folder still builds to the recorded version, each
// packed (skinc pack: no game picture travels) and bundled once into memory.
type Served struct {
	list   []Entry
	byName map[string][]byte
	text   []byte
}

// NewServed reads the record's skins from skinsDir. With the host copy's game (g) each package is checked and built
// (skinc.Check: its version must be the record's) and packed in a scratch folder that is removed again; without it
// (the host copy's files can't be read) a package is handed out as it is when it holds no whole texture (a dropped-in
// picture can't be packed without the game), with the record's version unchecked (every Start-Client checks it).
// lim bounds a package (one over it isn't handed out). The notes are the start-up lines.
func NewServed(skinsDir string, rec skinset.Set, g *skinc.Game, lim pkgdist.Limits) (*Served, []string) {
	s := &Served{byName: map[string][]byte{}}
	var notes, shown []string
	warn := func(name, format string, a ...any) {
		notes = append(notes, fmt.Sprintf("WARNING: skin delivery: %s isn't handed out: %s", name, fmt.Sprintf(format, a...)))
	}
	for i, k := range rec.Skins {
		if i == MaxSkins {
			warn(k.Name, "a server hands out at most %d skins", MaxSkins)
			continue
		}
		dir := filepath.Join(skinsDir, k.Name)
		if _, delivered, _ := skinset.Delivered(dir); delivered {
			warn(k.Name, "%s is a delivered package (%s), not the operator's", dir, skinset.MarkerFile)
			continue
		}
		p, err := packed(dir, k, g)
		if err != nil {
			warn(k.Name, "%v", err)
			continue
		}
		if err := p.Check(lim); err != nil {
			warn(k.Name, "%v", err)
			continue
		}
		var b bytes.Buffer
		if _, err := p.WriteTo(&b); err != nil {
			warn(k.Name, "%v", err)
			continue
		}
		e := Entry{Name: k.Name, Size: int64(b.Len()), Version: k.Version}
		sum, _, _ := p.Hash()
		e.SHA256 = sum
		s.list = append(s.list, e)
		s.byName[e.Name] = b.Bytes()
		shown = append(shown, fmt.Sprintf("%s (%s, package %s, version %s)", e.Name, pkgdist.Bytes(e.Size), e.Short(),
			k.Short()))
	}
	s.text = []byte(FormatManifest(s.list))
	if len(shown) > 0 {
		how := "packed and checked against the host copy's game files"
		if g == nil {
			how = "as they are: the host copy's game files can't be read, so their versions are the record's, unchecked"
		}
		notes = append([]string{"skin delivery: hands out " + strings.Join(shown, ", ") + " to the players' " +
			"Start-Clients (through the tunnel; " + how + ")"}, notes...)
	}
	return s, notes
}

// packed is a record skin's package as it travels: checked and packed with the game, else as it is (no whole texture).
func packed(dir string, k skinset.Skin, g *skinc.Game) (*Package, error) {
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return nil, fmt.Errorf("no package %s", dir)
	}
	if g == nil {
		p, fs := skinc.Load(dir)
		if skinc.Errors(fs) > 0 {
			return nil, fmt.Errorf("it fails a rule: %s", firstError(fs))
		}
		for _, d := range p.Drops {
			if !strings.HasSuffix(strings.ToLower(d), ".delta.png") {
				return nil, fmt.Errorf("its texture %s is whole, and packing it (skinc pack) needs the host copy's game files", d)
			}
		}
		return &Package{Name: p.Name, Files: p.Files}, nil
	}
	sk := skinc.Check([]string{dir}, g)[0]
	if skinc.Errors(sk.Findings) > 0 {
		return nil, fmt.Errorf("it fails a rule: %s", firstError(sk.Findings))
	}
	if sk.Version != k.Version {
		return nil, fmt.Errorf("it builds version %.16s, the host copy's record says %.16s (changed since the setup? start "+
			"the server again)", sk.Version, k.Version)
	}
	tmp, err := os.MkdirTemp("", "dgskinpack-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	sk.Skipped = false // a set of one: the five-skin limit was the setup's (the record holds it)
	if _, err := skinc.Pack(sk, g, tmp); err != nil {
		return nil, fmt.Errorf("packing it: %v", err)
	}
	p, fs := skinc.Load(filepath.Join(tmp, sk.Name))
	if skinc.Errors(fs) > 0 {
		return nil, fmt.Errorf("the packed package fails a rule: %s", firstError(fs))
	}
	return &Package{Name: p.Name, Files: p.Files}, nil
}

func firstError(fs []skinc.Finding) string {
	for _, f := range fs {
		if f.Severity == skinc.Error {
			return f.String()
		}
	}
	return ""
}

// Manifest is the list's text (FormatManifest, the record's order).
func (s *Served) Manifest() []byte { return s.text }

// Package is the bundle for a skin: its size and a function that writes it; ok false for a skin not handed out.
func (s *Served) Package(name string) (size int64, write func(io.Writer) error, ok bool) {
	b, ok := s.byName[name]
	if !ok {
		return 0, nil, false
	}
	return int64(len(b)), func(w io.Writer) error { _, err := w.Write(b); return err }, true
}

// Entries are the served skins' list entries, in the list's order.
func (s *Served) Entries() []Entry { return append([]Entry(nil), s.list...) }

// Bytes is a size for a player: "3.1 MB", "512 KB" (pkgdist.Bytes).
func Bytes(n int64) string { return pkgdist.Bytes(n) }
