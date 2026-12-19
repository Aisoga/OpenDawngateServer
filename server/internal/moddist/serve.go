package moddist

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"dawngate/server/internal/pkgdist"
	"dawngate/server/internal/setup/modc"
	"dawngate/server/internal/setup/skinc"
)

// Offer is a mod the server offers for play and the host copy's build of it (mods.PlayableMod with a Version: MOD4FIX,
// only a mod built in the host copy is played, so only such a mod is handed out).
type Offer struct {
	ID      string
	Version string
}

// served is one mod as the server hands it out.
type served struct {
	pkg  *Package
	size int64
}

// Served is what a server hands out, fixed at its start: the offered mods' folders, each checked and hashed once; the
// bytes are read from the folder at each download (a file whose size changed since the start ends that download).
type Served struct {
	list []Entry
	byID map[string]served
	text []byte
}

// NewServed reads the offered mods from modsDir. A mod is handed out as its folder is, with the host copy's version:
// every Start-Client builds it from its own game files and keeps it only in that version (a folder changed since the
// host copy's setup is refused there, with the versions in the line). Not handed out, each with a WARNING line: a
// delivered mod (its marker: not the operator's), a folder that can't be bundled (a file a bundle may not carry, over
// lim), and a bundled skin with a whole texture (only its difference to the game's may travel: skinc pack). The
// notes are the start-up lines.
func NewServed(modsDir string, offered []Offer, lim pkgdist.Limits) (*Served, []string) {
	s := &Served{byID: map[string]served{}}
	var notes, shown []string
	warn := func(id, format string, a ...any) {
		notes = append(notes, fmt.Sprintf("WARNING: mod delivery: %s isn't handed out: %s", id, fmt.Sprintf(format, a...)))
	}
	for i, o := range offered {
		if i == MaxMods {
			warn(o.ID, "a server hands out at most %d mods", MaxMods)
			continue
		}
		if !ValidID(o.ID) || !ValidVersion(o.Version) {
			warn(o.ID, "no build of it in the host copy (version %q)", o.Version)
			continue
		}
		dir := filepath.Join(modsDir, o.ID)
		if _, delivered := Delivered(modsDir, o.ID); delivered {
			warn(o.ID, "%s is a delivered mod (%s), not the operator's", dir, MarkerPath(modsDir, o.ID))
			continue
		}
		p, err := FolderPackage(dir, o.ID)
		if err == nil {
			err = wholeTextures(dir)
		}
		if err == nil {
			err = p.Check(lim)
		}
		if err != nil {
			warn(o.ID, "%v", err)
			continue
		}
		sum, size, err := p.Hash()
		if err != nil {
			warn(o.ID, "%v", err)
			continue
		}
		title, line := listTexts(dir, o.ID)
		e := Entry{ID: o.ID, Size: size, SHA256: sum, Version: o.Version, Title: title, Line: line}
		s.list = append(s.list, e)
		s.byID[o.ID] = served{pkg: p, size: size}
		shown = append(shown, fmt.Sprintf("%s (%s, package %s, version %.16s)", o.ID, pkgdist.Bytes(size), e.Short(),
			o.Version))
	}
	s.text = []byte(FormatManifest(s.list))
	if len(shown) > 0 {
		notes = append([]string{"mod delivery: hands out " + strings.Join(shown, ", ") + " to the players' " +
			"Start-Clients (through the tunnel; each builds a mod from its own game files and keeps it only in this " +
			"version)"}, notes...)
	}
	return s, notes
}

// listTexts are a handed-out mod's texts in the list (LAUNCHMODS): its title and its line, the mod's own description
// (MODTEXT: "" without one, never a generated line, so the launcher's row reads the same before and after the
// download), from the folder the bundle is made of, made to fit (ListText); the id when the title is empty or mod.json
// doesn't load.
func listTexts(dir, id string) (title, line string) {
	m, err := modc.Load(dir)
	if err != nil {
		return id, ""
	}
	line = ListText(m.Description, ListLineMax)
	if title = ListText(m.Title, ListTitleMax); title == "" {
		title = id
	}
	return title, line
}

// wholeTextures refuses a bundled skin that holds a whole texture (a dropped-in picture: the game's art or a copy of
// it): only its difference to the player's base texture may travel (skinc pack makes it).
func wholeTextures(dir string) error {
	ents, _ := filepath.Glob(filepath.Join(dir, modc.SkinsDir, "*"))
	for _, sk := range ents {
		p, _ := skinc.Load(sk)
		if p == nil {
			continue // modc.Check, with skinc's own rules, judged it at the start
		}
		for _, d := range p.Drops {
			if !strings.HasSuffix(strings.ToLower(d), ".delta.png") {
				return fmt.Errorf("its bundled skin %s has the whole texture %s; pack it (skinc pack) so that only its "+
					"difference to the game's travels", filepath.Base(sk), d)
			}
		}
	}
	return nil
}

// Manifest is the list's text (FormatManifest, the offer's order).
func (s *Served) Manifest() []byte { return s.text }

// Package is the bundle for a mod: its size and a function that writes it; ok false for a mod not handed out.
func (s *Served) Package(id string) (size int64, write func(io.Writer) error, ok bool) {
	m, ok := s.byID[id]
	if !ok {
		return 0, nil, false
	}
	return m.size, func(w io.Writer) error { _, err := m.pkg.WriteTo(w); return err }, true
}

// Entries are the served mods' list entries, in the list's order.
func (s *Served) Entries() []Entry { return append([]Entry(nil), s.list...) }
