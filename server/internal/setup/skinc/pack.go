package skinc

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/dds"
	"dawngate/server/internal/setup/skins"
)

// Pack writes a checked package's packed form into out/<name> (a new or empty folder): every whole dropped-in
// texture becomes <texture>.delta.png, its difference to the player's base texture (a package holds only the
// maker's work, never the game's picture), every other file is copied as it is. The packed package builds the same
// bytes: its version is compared with the original's and a difference is an error. It returns the files it packed.
func Pack(s *Skin, g *Game, parent string) ([]string, error) {
	if !s.OK() {
		return nil, fmt.Errorf("skinc: %s doesn't pass its checks", s.Name)
	}
	out := filepath.Join(parent, s.Name)
	if ents, err := os.ReadDir(out); err == nil && len(ents) > 0 {
		return nil, fmt.Errorf("skinc: %s isn't empty", out)
	}
	files := map[string][]byte{}
	for k, v := range s.Package.Files {
		files[k] = v
	}
	var packed []string
	var drops []content.TextureDrop
	if s.Skin.Art != nil {
		drops = s.Skin.Art.Drops
	}
	for _, d := range drops {
		if d.Delta {
			continue
		}
		raw, err := g.Archive(s.Skin.Art.Archive)
		if err != nil {
			return nil, err
		}
		base, err := baseTexture(raw, g, s, d.Texture)
		if err != nil {
			return nil, err
		}
		w, h, bpx, err := dds.Decode(base)
		if err != nil {
			return nil, err
		}
		_, _, dpx, err := skins.DecodePNG(files[d.File])
		if err != nil {
			return nil, err
		}
		res := append([]byte(nil), bpx...)
		if err := skins.DropPixels(res, dpx, false); err != nil {
			return nil, err
		}
		b, err := skins.EncodePNG(w, h, skins.DeltaPixels(bpx, res))
		if err != nil {
			return nil, err
		}
		delete(files, d.File)
		name := dropStem(d.File) + ".delta.png"
		files[name] = b
		packed = append(packed, d.File+" -> "+name)
	}
	sort.Strings(packed)
	if err := os.MkdirAll(out, 0o755); err != nil {
		return nil, err
	}
	for k, v := range files {
		p := filepath.Join(out, filepath.FromSlash(k))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(p, v, 0o644); err != nil {
			return nil, err
		}
	}
	// the same build, or the packed folder is refused
	again := Check([]string{out}, g)[0]
	if !again.OK() || again.Version != s.Version {
		return nil, fmt.Errorf("skinc: the packed package builds %q, the package %q (findings %v)", again.Version, s.Version, again.Findings)
	}
	return packed, nil
}

// baseTexture is the shipped bytes of a base texture of the skin's shaper (by file name).
func baseTexture(raw []byte, g *Game, s *Skin, name string) ([]byte, error) {
	sh, ok := g.Shaper(s.Shaper)
	if !ok {
		return nil, fmt.Errorf("skinc: no shaper %s", s.Shaper)
	}
	ts, err := g.Textures(sh)
	if err != nil {
		return nil, err
	}
	for _, t := range ts {
		if strings.EqualFold(t.Name, name) {
			return skins.ReadHeroFile(raw, t.Path)
		}
	}
	return nil, fmt.Errorf("skinc: %s has no base texture %s", sh.Key, name)
}
