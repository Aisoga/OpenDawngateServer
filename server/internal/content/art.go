package content

// The art the setup writes beside the content file from the operator's game copy (setup/gamecontent WriteArt): the
// match items' icons and the shapers' portraits as small PNGs, and two of the launcher's fonts for the Discord result
// picture. Like the content file it is never committed or shipped: every server makes its own.

import "path/filepath"

// ArtSize is the icons' and portraits' size in pixels (the game's 256 x 256 textures halved twice; a smaller
// texture stays as it is).
const ArtSize = 64

// ArtFonts are the launcher's fonts copied into FontDir (from the copy's launcher\data\fonts): the game's text face
// and its heading face. Commercial fonts: only copied into the data folder, never served over HTTP, never in git
// or a release.
var ArtFonts = []string{"FrizQuadrata.TTF", "MasonSanAlt.ttf"}

// IconDir is the folder of the match items' icons beside a content file (<item>.png, IconFile).
func IconDir(contentFile string) string { return filepath.Join(filepath.Dir(contentFile), "itemicons") }

// IconFile is an item's icon file name in IconDir.
func IconFile(item string) string { return item + ".png" }

// PortraitDir is the folder of the shapers' portraits beside a content file (<shaper>.png by the shaper's
// PlayerClass name, PortraitFile).
func PortraitDir(contentFile string) string {
	return filepath.Join(filepath.Dir(contentFile), "portraits")
}

// PortraitFile is a shaper's portrait file name in PortraitDir ("PC_Alpha.png").
func PortraitFile(shaper string) string { return shaper + ".png" }

// FontDir is the folder of the copied fonts beside a content file.
func FontDir(contentFile string) string { return filepath.Join(filepath.Dir(contentFile), "fonts") }

// LoadoutArtDir is the folder of the perk screen's pictures beside a content file (LOADWEB4), one flat folder that
// the website serves (/api/site/loadoutart/<file>): each listed Spiritstone's list picture (StoneIconFile) and its
// Shape's board picture (BoardFile), each listed Spark's list icon (SparkIconFile) and socket glyph (SparkSymbolFile),
// and each socket colour's empty socket (SocketFile).
func LoadoutArtDir(contentFile string) string {
	return filepath.Join(filepath.Dir(contentFile), "loadoutart")
}

// The loadout pictures' sizes in pixels (LOADWEB4): the list pictures and Spark pictures at ArtSize (their
// textures are 64 x 64 already), the board pictures at BoardCellPixels per cell of the shape's box (Perk.Box) and
// the sockets at one cell (the textures' 128 x 128 halved once). A board texture holds the shape at
// BoardTexturePixels per cell from its top-left corner, padded with transparency to a power of two (arch10's 3 x 2
// box in 512 x 256): the perk screen draws it at its own size from the shape clip's origin, so the picture is the
// box cut out of it, then halved.
const (
	BoardCellPixels    = 64
	BoardTexturePixels = 128
	SocketArtSize      = BoardCellPixels
)

// The loadout pictures' file names in LoadoutArtDir. Asset and colour names are letters, digits and "_" only.
func StoneIconFile(perk string) string   { return "stone_" + perk + ".png" }
func BoardFile(shape string) string      { return "board_" + shape + ".png" }
func SparkIconFile(perk string) string   { return "spark_" + perk + ".png" }
func SparkSymbolFile(perk string) string { return "sparksymbol_" + perk + ".png" }
func SocketFile(colour string) string    { return "socket_" + colour + ".png" }

// LoadoutArtFile is one picture of LoadoutArtDir: its file name, the texture it is made of and its largest side;
// Crop is a board picture's part of the texture in pixels (its box at BoardTexturePixels per cell; 0 = the whole).
type LoadoutArtFile struct {
	File, Texture string
	Max           int
	Crop          [2]int
}

// LoadoutArt lists the loadout pictures the content names (LOADWEB4), in a fixed order: for each listed perk
// (PerkListed) in Perks' order a Spiritstone's list picture and board picture (one per Shape, at its first stone) or
// a Spark's list icon and glyph, then the sockets by colour. A perk without a texture path gets no file; nothing
// withheld or unlisted is in it.
func (c *Content) LoadoutArt() []LoadoutArtFile {
	if c == nil {
		return nil
	}
	var out []LoadoutArtFile
	boards := map[string]bool{}
	for _, p := range c.Perks {
		if !c.PerkListed(p) {
			continue
		}
		if p.Kind == KindShape {
			if p.Icon != "" {
				out = append(out, LoadoutArtFile{File: StoneIconFile(p.Name), Texture: p.Icon, Max: ArtSize})
			}
			if p.Shape != "" && p.BoardTexture != "" && !boards[p.Shape] {
				boards[p.Shape] = true
				w, h := p.Box()
				w, h = max(w, 1), max(h, 1)
				out = append(out, LoadoutArtFile{BoardFile(p.Shape), p.BoardTexture, BoardCellPixels * max(w, h),
					[2]int{w * BoardTexturePixels, h * BoardTexturePixels}})
			}
			continue
		}
		if p.Icon != "" {
			out = append(out, LoadoutArtFile{File: SparkIconFile(p.Name), Texture: p.Icon, Max: ArtSize})
		}
		if p.Symbol != "" {
			out = append(out, LoadoutArtFile{File: SparkSymbolFile(p.Name), Texture: p.Symbol, Max: ArtSize})
		}
	}
	for _, colour := range []string{"red", "green", "blue", SocketAny} {
		if t := c.SocketTextures[colour]; t != "" {
			out = append(out, LoadoutArtFile{File: SocketFile(colour), Texture: t, Max: SocketArtSize})
		}
	}
	return out
}
