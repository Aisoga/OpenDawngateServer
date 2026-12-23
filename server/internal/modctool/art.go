package modctool

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"dawngate/server/internal/setup/gamecontent"
)

// The catalog's pictures: a key ("abilities/alpha_q_active_full") is the picture's path below the art folder without
// .png. The pictures come from the player's own copy and are never shipped.

// The pictures' largest sides in pixels.
const (
	portraitSize = 256
	iconSize     = 128
)

type picture struct {
	texture string
	size    int
}

// addPicture gives a texture its key. dir is "abilities" or "items", which name the file after the texture, or a
// whole key ("shapers/alpha").
func addPicture(all map[string]picture, dir, texture string, size int) string {
	key := dir
	if filepath.Dir(filepath.FromSlash(dir)) == "." {
		key += "/" + textureStem(texture)
	}
	for base, n := key, 2; ; n++ { // two textures of one name in different folders
		old, taken := all[key]
		if !taken || lower(old.texture) == lower(texture) {
			break
		}
		key = fmt.Sprintf("%s-%d", base, n)
	}
	all[key] = picture{texture, size}
	return key
}

// ArtResult is `modc catalog --art --json`.
type ArtResult struct {
	Pictures int `json:"pictures"` // the catalog's
	Written  int `json:"written"`  // the ones that were missing or different
}

// writeArt writes the catalog's pictures below dir as PNG. A file that is right already isn't touched.
func (c *gameCopy) writeArt(dir string) (r ArtResult, err error) {
	cat, err := c.getCatalog()
	if err != nil {
		return r, err
	}
	d, err := c.textures()
	if err != nil {
		return r, err
	}
	keys := make([]string, 0, len(cat.pictures))
	for k := range cat.pictures {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	r.Pictures = len(keys)
	for _, k := range keys {
		p := cat.pictures[k]
		b, err := gamecontent.TexturePNG(d, p.texture, p.size)
		if err != nil {
			return r, err
		}
		file := filepath.Join(dir, filepath.FromSlash(k)+".png")
		if have, err := os.ReadFile(file); err == nil && bytes.Equal(have, b) {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return r, err
		}
		tmp := file + ".tmp"
		if err := os.WriteFile(tmp, b, 0o644); err != nil {
			return r, err
		}
		if err := os.Rename(tmp, file); err != nil {
			os.Remove(tmp)
			return r, err
		}
		r.Written++
	}
	return r, nil
}
