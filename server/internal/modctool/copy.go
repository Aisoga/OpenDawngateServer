package modctool

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/depot"
	"dawngate/server/internal/setup/gamecontent"
	"dawngate/server/internal/setup/mapc"
	"dawngate/server/internal/setup/modc"
)

// gameCopy is a game copy opened once for any number of requests. It reads the game's own files only, never what a
// setup added beside them (but MM_Map_v3's archive, which a mod's version covers), so a set-up copy's numbers are the
// game's. Between requests it holds no file open (release).
type gameCopy struct {
	dir     string
	g       *modc.Game
	gs      *modc.GameScripts
	texts   *gamecontent.ScriptTexts
	content *content.Content
	catalog *Catalog

	singles []Number // the single numbers a mod can set, at classic's values
	// the last mod's build, by its mod.json: a tooltip after an inspect doesn't build again
	builtKey string
	built    *modc.ScriptBuild
	overlay  *gamecontent.ScriptTexts
	maps     map[string][]byte // the bundled maps built, by their packages' content
}

func openCopy(dir string) (*gameCopy, error) {
	c := &gameCopy{dir: dir, maps: map[string][]byte{}}
	var err error
	if c.g, err = modc.OpenCopy(dir, nil); err != nil {
		return nil, err
	}
	if c.gs, err = modc.OpenGameScripts(dir); err != nil {
		return nil, err
	}
	if c.texts, err = gamecontent.OpenScriptTexts(dir); err != nil {
		return nil, err
	}
	c.g.BuildMap = c.buildMap
	return c, nil
}

// release closes the archives a request read from; the next request opens what it needs again.
func (c *gameCopy) release() { c.g.Close() }

// textures are the build's own archives, for the pictures.
func (c *gameCopy) textures() (*depot.Depot, error) {
	d, ok := c.g.Shipped.(*depot.Depot)
	if !ok {
		return nil, fmt.Errorf("%s: its archives aren't open", c.dir)
	}
	return d, nil
}

// gameContent is the game's content (the shapers' names, the items).
func (c *gameCopy) gameContent() (*content.Content, error) {
	if c.content == nil {
		var err error
		if c.content, err = gamecontent.Build(c.dir); err != nil {
			return nil, err
		}
	}
	return c.content, nil
}

// buildMap builds a mod's bundled map as the setup does, once for each content of its folder.
func (c *gameCopy) buildMap(m *mapc.Map, others []mapc.Other) ([]byte, error) {
	h := sha256.New()
	j, _ := json.Marshal(others)
	h.Write(j)
	if err := filepath.WalkDir(m.Dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		rel, _ := filepath.Rel(m.Dir, p)
		fmt.Fprintf(h, "\x00%s\x00%d\x00", rel, len(b))
		h.Write(b)
		return err
	}); err != nil {
		return nil, err
	}
	key := string(h.Sum(nil))
	if b := c.maps[key]; b != nil {
		return b, nil
	}
	in, err := mapc.ReadInputs(c.dir)
	if err != nil {
		return nil, err
	}
	b, _, err := mapc.Build(m, in, mapc.SharedMesh{}, others)
	if err != nil {
		return nil, err
	}
	if len(c.maps) >= modc.MaxBundledMaps { // an edited map's older builds
		c.maps = map[string][]byte{}
	}
	c.maps[key] = b
	return b, nil
}

func modKey(m *modc.Mod) string {
	j, _ := json.Marshal(m)
	return string(j)
}

// keep remembers a mod's script build.
func (c *gameCopy) keep(m *modc.Mod, sb *modc.ScriptBuild) {
	c.builtKey, c.built, c.overlay = modKey(m), sb, nil
}

// scripts is a mod's script build.
func (c *gameCopy) scripts(m *modc.Mod) (*modc.ScriptBuild, error) {
	if c.built != nil && c.builtKey == modKey(m) {
		return c.built, nil
	}
	sb, err := c.gs.Build(m)
	if err != nil {
		return nil, err
	}
	c.keep(m, sb)
	return sb, nil
}

// modTexts are the scripts' texts with the mod's numbers in place.
func (c *gameCopy) modTexts(m *modc.Mod) (*gamecontent.ScriptTexts, *modc.ScriptBuild, error) {
	sb, err := c.scripts(m)
	if err != nil {
		return nil, nil, err
	}
	if c.overlay == nil {
		chunks, err := c.gs.ChangedChunks(sb)
		if err != nil {
			return nil, nil, err
		}
		if c.overlay, err = c.texts.Overlay(chunks); err != nil {
			return nil, nil, err
		}
	}
	return c.overlay, sb, nil
}

func lower(s string) string { return strings.ToLower(s) }
