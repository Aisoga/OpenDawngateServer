package gamecontent

// The art beside the content file (content.IconDir, PortraitDir, FontDir), made from the operator's own game copy at
// setup time and never committed or shipped: each match item's icon (its Icon texture, found in any mounted archive,
// UI_Icons.snap for build 854) and each shaper's portrait (Shaper.Portrait, the default skin's largeIcon, in the
// shaper's own archive) as content.ArtSize PNGs, and the launcher's two fonts (content.ArtFonts) copied as they are.
// The history page shows the icons (dgserver serves them); the Discord result picture uses the portraits, the icons
// and the fonts. Since LOADWEB4 also the perk screen's pictures for the website's loadout editor
// (content.LoadoutArtDir, content.Content.LoadoutArt): the listed Spiritstones' list and board pictures, the listed
// Sparks' icons and glyphs and the empty sockets; a texture no archive holds is left out there (the editor then draws
// that one's outline). setup/depot reads only the archives' indexes, then the entries asked for.

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/assetdata"
	"dawngate/server/internal/setup/dds"
	"dawngate/server/internal/setup/depot"
	"dawngate/server/internal/setup/snap"
)

// Art says what the art beside a content file holds and what ArtCheck found out of date.
type Art struct {
	Icons, Portraits, Fonts int      // the files of each kind the copy gives
	Loadout                 int      // the loadout editor's pictures (LOADWEB4)
	Stale                   []string // the files missing or out of date (the folder and file name), in plan order
	Written                 int      // the files WriteArt wrote
}

// Summary is the counts as a phrase: "106 item icons, 35 portraits, 2 fonts, 158 loadout pictures".
func (a Art) Summary() string {
	return fmt.Sprintf("%d item icons, %d portraits, %d fonts, %d loadout pictures", a.Icons, a.Portraits, a.Fonts,
		a.Loadout)
}

// Why is the reason the art isn't current ("" when it is): "106 of 143 art files missing or out of date (itemicons\Basic_Time.png, ...)".
func (a Art) Why() string {
	if len(a.Stale) == 0 {
		return ""
	}
	show := a.Stale
	if len(show) > 3 {
		show = append(append([]string{}, show[:3]...), "...")
	}
	return fmt.Sprintf("%d of %d art files missing or out of date (%s)", len(a.Stale), a.Icons+a.Portraits+a.Fonts+a.Loadout,
		strings.Join(show, ", "))
}

type artKind int

const (
	artIcon artKind = iota
	artPortrait
	artFont
	artLoadout
)

type artJob struct {
	kind artKind
	src  string // the archive path (an icon, portrait or loadout picture) or the font file
	dst  string
	max  int    // a picture's largest side
	crop [2]int // a board picture's part of the texture (content.LoadoutArtFile.Crop)
}

// fontDir is the launcher's font folder beside the copy's game folder (<copy>\launcher\data\fonts).
func fontDir(data string) string {
	return filepath.Join(filepath.Dir(filepath.Dir(data)), "launcher", "data", "fonts")
}

// planArt lists every art file the copy gives for the content, with the depot to read the textures from. An item
// whose icon texture no archive holds is an error; a shaper whose portrait none holds (an unfinished shaper) and a
// font the copy lacks are left out.
func planArt(gameDir, contentFile string, c *content.Content) ([]artJob, *depot.Depot, Art, error) {
	var a Art
	data, err := DataDir(gameDir)
	if err != nil {
		return nil, nil, a, err
	}
	d, err := depot.OpenData(data)
	if err != nil {
		return nil, nil, a, fmt.Errorf("gamecontent: %w", err)
	}
	var jobs []artJob
	icons := content.IconDir(contentFile)
	for _, it := range c.MatchItems {
		if it.Icon == "" {
			continue
		}
		if !d.Has(it.Icon) {
			d.Close()
			return nil, nil, a, fmt.Errorf("gamecontent: %s: its icon %s isn't in the game's archives", it.Name, it.Icon)
		}
		jobs = append(jobs, artJob{kind: artIcon, src: it.Icon, dst: filepath.Join(icons, content.IconFile(it.Name)),
			max: content.ArtSize})
		a.Icons++
	}
	portraits := content.PortraitDir(contentFile)
	for _, s := range c.Shapers {
		if s.Portrait != "" && d.Has(s.Portrait) {
			jobs = append(jobs, artJob{kind: artPortrait, src: s.Portrait,
				dst: filepath.Join(portraits, content.PortraitFile(s.Name)), max: content.ArtSize})
			a.Portraits++
		}
	}
	fonts := fontDir(data)
	for _, f := range content.ArtFonts {
		if st, err := os.Stat(filepath.Join(fonts, f)); err == nil && st.Mode().IsRegular() {
			jobs = append(jobs, artJob{kind: artFont, src: filepath.Join(fonts, f), dst: filepath.Join(content.FontDir(contentFile), f)})
			a.Fonts++
		}
	}
	loadout := content.LoadoutArtDir(contentFile)
	for _, f := range c.LoadoutArt() {
		if d.Has(f.Texture) {
			jobs = append(jobs, artJob{artLoadout, f.Texture, filepath.Join(loadout, f.File), f.Max, f.Crop})
			a.Loadout++
		}
	}
	return jobs, d, a, nil
}

// current says whether a job's file is there as it should be: a picture a PNG of at most its size on each side (a
// 256-px icon of an older setup isn't), a font the copy's bytes.
func (j artJob) current() bool {
	have, err := os.ReadFile(j.dst)
	if err != nil {
		return false
	}
	if j.kind == artFont {
		want, err := os.ReadFile(j.src)
		return err == nil && bytes.Equal(have, want)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(have))
	return err == nil && cfg.Width > 0 && cfg.Height > 0 && cfg.Width <= j.max && cfg.Height <= j.max
}

func (j artJob) show() string {
	return filepath.Join(filepath.Base(filepath.Dir(j.dst)), filepath.Base(j.dst))
}

// ArtCheck reports what the art beside contentFile holds and which of its files are missing or out of date.
func ArtCheck(gameDir, contentFile string, c *content.Content) (Art, error) {
	jobs, d, a, err := planArt(gameDir, contentFile, c)
	if err != nil {
		return a, err
	}
	defer d.Close()
	for _, j := range jobs {
		if !j.current() {
			a.Stale = append(a.Stale, j.show())
		}
	}
	return a, nil
}

// WriteArt writes the art files that are missing or out of date beside contentFile (the folders made as needed)
// and reports what it holds then.
func WriteArt(gameDir, contentFile string, c *content.Content) (Art, error) {
	jobs, d, a, err := planArt(gameDir, contentFile, c)
	if err != nil {
		return a, err
	}
	defer d.Close()
	for _, j := range jobs {
		if j.current() {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(j.dst), 0o755); err != nil {
			return a, err
		}
		if j.kind == artFont {
			b, err := os.ReadFile(j.src)
			if err != nil {
				return a, err
			}
			if err := writeFile(j.dst, b); err != nil {
				return a, err
			}
		} else {
			var b []byte
			if j.kind == artLoadout {
				b, err = loadoutPNG(d, j.src, j.max, j.crop)
			} else {
				b, err = TexturePNG(d, j.src, j.max)
			}
			if err != nil {
				return a, err
			}
			if err := writeFile(j.dst, b); err != nil {
				return a, err
			}
		}
		a.Written++
	}
	return a, nil
}

// texturePNG is an archive's texture as a PNG of at most content.ArtSize on each side (straight alpha).
func texturePNG(d *depot.Depot, src string) ([]byte, error) {
	return TexturePNG(d, src, content.ArtSize)
}

// TexturePNG is an archive's texture as a PNG of at most maxSize on each side (halved until it fits; straight alpha).
func TexturePNG(d *depot.Depot, src string, maxSize int) ([]byte, error) {
	raw, err := d.Read(src)
	if err != nil {
		return nil, fmt.Errorf("gamecontent: %s: %w", src, err)
	}
	w, h, rgba, err := dds.Decode(raw)
	if err != nil {
		return nil, fmt.Errorf("gamecontent: %s: %w", src, err)
	}
	for (w > maxSize || h > maxSize) && w > 1 && h > 1 {
		w, h, rgba = dds.Downsample(w, h, rgba)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, &image.NRGBA{Pix: rgba, Stride: 4 * w, Rect: image.Rect(0, 0, w, h)}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// loadoutPNG is a loadout picture (LOADWEB4): the texture, a board's cut to crop (its box; the rest of the texture
// is transparent padding), halved until it fits maxSize, its colour weighted by alpha (the board pictures' cut-out
// edges get no fringe of the transparent part's colour), a fully transparent pixel's colour zeroed and the PNG
// compressed hard (the website loads up to some 150 of them).
func loadoutPNG(d *depot.Depot, src string, maxSize int, crop [2]int) ([]byte, error) {
	raw, err := d.Read(src)
	if err != nil {
		return nil, fmt.Errorf("gamecontent: %s: %w", src, err)
	}
	w, h, rgba, err := dds.Decode(raw)
	if err != nil {
		return nil, fmt.Errorf("gamecontent: %s: %w", src, err)
	}
	if cw, ch := crop[0], crop[1]; cw > 0 && ch > 0 && (cw < w || ch < h) {
		cw, ch = min(cw, w), min(ch, h)
		cut := make([]byte, 0, cw*ch*4)
		for y := 0; y < ch; y++ {
			cut = append(cut, rgba[y*w*4:(y*w+cw)*4]...)
		}
		w, h, rgba = cw, ch, cut
	}
	for (w > maxSize || h > maxSize) && w > 1 && h > 1 {
		w, h, rgba = dds.DownsampleAlpha(w, h, rgba)
	}
	for i := 0; i+3 < len(rgba); i += 4 {
		if rgba[i+3] == 0 {
			rgba[i], rgba[i+1], rgba[i+2] = 0, 0, 0
		}
	}
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&buf, &image.NRGBA{Pix: rgba, Stride: 4 * w, Rect: image.Rect(0, 0, w, h)}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ItemIcons are the match items' icons of a game folder (any form DataDir takes) as WriteArt writes them, in memory:
// PNGs by content.IconFile name. Start-Client's front takes the history page's pictures from the player's own copy
// with it (launcher/front_icons.go). It reads only AssetData.snap and UI_Icons.snap and closes both: the game may be
// running, and the setup may write the copy later. An item whose texture isn't there or can't be read is left out;
// an error means there is no icon at all.
func ItemIcons(gameDir string) (map[string][]byte, error) {
	data, err := DataDir(gameDir)
	if err != nil {
		return nil, err
	}
	arch, err := snap.Open(filepath.Join(data, AssetDataSnap))
	if err != nil {
		return nil, fmt.Errorf("gamecontent: %w", err)
	}
	set, err := assetdata.FromSnap(arch)
	if err != nil {
		return nil, fmt.Errorf("gamecontent: %w", err)
	}
	ts, err := assetdata.Embedded()
	if err != nil {
		return nil, fmt.Errorf("gamecontent: %w", err)
	}
	c, err := content.BuildFrom(Source(set, ts, nil)) // no Locale: the items' names and texture paths need none
	if err != nil {
		return nil, err
	}
	return itemIcons(data, c.MatchItems)
}

func itemIcons(data string, items []content.MatchItem) (map[string][]byte, error) {
	d, err := depot.OpenArchives(data, UIIconsSnap)
	if err != nil {
		return nil, fmt.Errorf("gamecontent: %w", err)
	}
	defer d.Close()
	out := map[string][]byte{}
	last := fmt.Errorf("gamecontent: no match item's icon in %s", UIIconsSnap)
	for _, it := range items {
		if it.Icon == "" || !d.Has(it.Icon) {
			continue
		}
		b, err := texturePNG(d, it.Icon)
		if err != nil {
			last = err
			continue
		}
		out[content.IconFile(it.Name)] = b
	}
	if len(out) == 0 {
		return nil, last
	}
	return out, nil
}

// writeFile writes a file through a temporary one beside it, so a reader never sees half of it.
func writeFile(file string, b []byte) error {
	tmp := file + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, file); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
