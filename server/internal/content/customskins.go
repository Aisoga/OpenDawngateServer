package content

import (
	"fmt"
	"io/fs"
	"strings"
)

// CustomSkin is a shaper skin of our own: a copy of a shaper's default skin Noun with its own name, collection item
// and tint, drawn with the default skin's animations, effects and sounds, and with the default's model and textures
// or (Art) recoloured copies of them. The client's side (the Noun, its collection item, the string table, the
// shaper's skinned event lists, the art) is made at setup time by setup/skins from the copy's own files; the
// server's side is the content item AddCustomSkins adds (dgserver --skins).
type CustomSkin struct {
	Name      string      // the skin's asset name and skinName ("shadowassassin_gold"): <Name>.Noun, <Name>.CollectionItem
	Shaper    string      // the shaper's PlayerClass ("PC_ShadowAssassin")
	Base      string      // the shaper's default skin Noun, without the class ("shadow_assassin")
	BaseSkin  string      // the default skin's skinName, as the skinned event lists name it ("shadowassassin_default")
	BaseItem  string      // a shipped skin CollectionItem whose layout and tags the new item copies ("shadowassassin_thenine")
	CatalogID uint32      // the new CollectionItem's catalogID: unique, outside build 854's range
	Tint      [3]float32  // Noun.tintColor
	Title     string      // the collection's name (CollectionItem.longName)
	Short     string      // the short name (CollectionItem.shortName, the skin card's label)
	About     string      // the description (CollectionItem.descriptionString)
	Art       *SkinArt    // the skin's own model and textures (SKIN2); nil: the default skin's, tinted
	Events    []SkinEvent // skinned events the skin gets a def of its own for (SKIN2b); the others play the default's
	Fire      *SkinFire   // the colours, textures and models of its LookFire events (SKIN2h); needs Art
}

// SkinFire is how a skin's LookFire events draw (SKIN2h): every effect of the base def is copied with its whole tree
// (its particles, the effects it nests or spawns, their spawners, ribbons and models), each colour curve recoloured
// by Recolor; a particle or ribbon whose texture is one of Textures draws a recoloured copy of it instead, and a model
// component naming one of Models draws a copy of that model whose textures are recoloured copies (or the skin's Art
// copy of the same file). The copies are new files under the skin's folder, <Hero>/<Art.Folder>/textures/fire_<name>
// and models/fire_<name>, which the skin cache loads with the skin. Shapes, sizes, timing and bones stay.
type SkinFire struct {
	Hero     string      `json:"-"`                  // the shaper's folder ("Heroes/ShadowAssassin"); the copies go to <Hero>/<Art.Folder>/
	Recolor  FireRecolor `json:"recolor"`            // the curves', textures' and models' colours
	Textures []FxFile    `json:"textures,omitempty"` // particle and ribbon textures whose texels carry the colour (not only the curve)
	Models   []string    `json:"models,omitempty"`   // the models the effects draw whose textures carry the colour (in Art.Archive)
	// RedFlameTextures are the Textures (by path) that also get a red-flame copy (<Hero>/<Art.Folder>/textures/
	// redflame_<name>, SKIN2k) for the DarkRedFlame effects that draw them; another of Textures draws its charcoal
	// copy there (skins' game test names any such texture of a red-flame copy, so a new red-flame ability shows which
	// to add).
	RedFlameTextures []string `json:"red_flame_textures,omitempty"`
	// RedFlameOnly are the RedFlameTextures no charcoal effect draws (SKIN2l): only their red-flame copy is made, and
	// a charcoal copy naming one (directly or through a material) is refused when the effects are built.
	RedFlameOnly []string `json:"red_flame_only,omitempty"`
	// ModelDark is the dark style of the Models' textures (SKIN2l; DarkCharcoal, "" or DarkRedFlame). A model is one
	// copy, so every effect drawing it must be of that style (refused otherwise); in red flame its textures' copies are
	// <Hero>/<Art.Folder>/textures/redflame_<name>.
	ModelDark string `json:"model_dark,omitempty"`
	// ModelHotCore lifts the brightest bands of recoloured model textures toward white.
	ModelHotCore bool `json:"model_hot_core,omitempty"`
	// FlameParticles replaces smoke billboards with short Waystone flames and additive sparks.
	FlameParticles bool `json:"flame_particles,omitempty"`
	// Maps are the colour mappings of the LookMap events (SKINFX: effects.json's rule form, compiled by setup/skinc;
	// no member of format 1). EffectAlias.Map indexes them.
	Maps []FxMap `json:"-"`
}

// FxMap is one colour mapping of a skin's LookMap effects (SKINFX): every copied effect's colour keys (particles',
// ribbons' colours, spawners' tints) and the textures and models it draws are recoloured by Recolor, the body's hue
// windows (each colour takes the window of the largest weight; a grey, white or black stays); with Smoke, a dark key
// of a component that draws dark (alpha-blended smoke, a spawner's tint) becomes Smoke's colour instead. Textures and
// Models are the files whose copies its effects draw: the compiler lists those the mapping changes (or a drop
// replaces); their copies are <Hero>/<Art.Folder>/textures/fx<k>_<name> and models/fx<k>_<name> (k the map's index).
// Drops are the maker's own textures (effects/<name>.png): Texture a path of Textures (or of a model's texture), laid
// over the shipped texture as a skin's dropped-in texture is, not recoloured.
type FxMap struct {
	Recolor  []Recolor
	Smoke    *FxSmoke
	Textures []FxFile
	Models   []string
	Drops    []TextureDrop
	FS       fs.FS // the drops' folder (the skin package's)
}

// FxSmoke is an FxMap's smoke (SKINFX; SKIN6's steam as a rule): a key of value v below Below (0..1) of a component
// that draws dark, whatever its hue and also a black one, becomes hue Hue, saturation Sat and the value Value[0] (at v
// 0) to Value[1] (at Below). The game draws a smoke key far brighter than its value (SKIN6: a grey steam is 0.09 to
// 0.17).
type FxSmoke struct {
	Hue, Sat, Below float64
	Value           [2]float64
}

// FxFile is a shipped file and the archive (in the copy's game\Data) it is read from.
type FxFile struct {
	Archive string `json:"archive"`
	Path    string `json:"path"`
	// Copy is the path of an FxMap texture's copy (SKINFX: named by the compiler, unique in the skin's folder); not
	// a member of format 1.
	Copy string `json:"-"`
}

// FireRecolor turns colours into fire (SKIN2h): a colour (a curve key or a texel) whose hue is inside Hue (degrees,
// Hue[0] < Hue[1]; Hue[1] past 360 wraps around, so {75, 378} is 75 to 360 and 0 to 18, SKIN6; the weight falls to 0
// over Feather degrees outside it) and whose saturation is at least 0.05 gets
// the hue Stops give for its value (HSV V: linear between the stops, clamped at the ends), so bright keys turn
// yellow-orange, the middle orange and the dark ones red-orange; its saturation and value stay (dark keys: Dark), so each stop keeps its
// brightness. Greys, whites and blacks stay. A texel's weight also rises from 0 at chroma (max - min) Chroma[0] to 1 at
// Chroma[1] (block-compression noise in dark texels stays).
type FireRecolor struct {
	Hue     [2]float64 `json:"hue"`
	Feather float64    `json:"feather,omitempty"`
	Chroma  [2]float64 `json:"chroma"`
	Stops   []FireStop `json:"stops"`
	// Dark: a key or texel of value up to Dark[0] whose fire colour would be brighter than the original keeps the
	// original's luminance (Rec. 709), one of Dark[1] or more its value, between a blend; zero is off. Blue adds
	// little light, so a dark indigo kept at its value turned into a visible brown haze in additive effects (live
	// SKIN2h: Ember's R impact read as dirt).
	Dark [2]float64 `json:"dark,omitzero"`
	// DarkSat scales a dark key's saturation (from Dark[0] down; 1 from Dark[1] up, a blend between): a near-neutral
	// charcoal with a warm hint, the black ends of SKIN2b's donor smokes (live SKIN2h run 2: dark keys still read brown).
	DarkSat float64 `json:"dark_sat,omitempty"`
	// MinSat is the least saturation of a recoloured key or texel whose saturation is PaleSat or more (0: off): fire
	// is either saturated (red-orange to yellow) or neutral (white-hot, grey, charcoal, black); the warm middle with a
	// low saturation reads as tan, beige, khaki or olive, dust over the grass (live SKIN2h run 3). A key below PaleSat
	// keeps its saturation (near white: white-hot or white-yellow); dark keys still go charcoal (Dark, DarkSat).
	MinSat  float64 `json:"min_sat,omitempty"`
	PaleSat float64 `json:"pale_sat,omitempty"`
	// RedFlame is the red of the dark keys of DarkRedFlame effects (SKIN2k): below Dark[1] instead of charcoal.
	RedFlame FireRedFlame `json:"red_flame,omitzero"`
	// Steam is the grey of the dark smoke of DarkSteam effects (SKIN6).
	Steam FireSteam `json:"steam,omitzero"`
}

// FireSteam is a DarkSteam effect's steam (SKIN6): a key of value v below FireRecolor.Dark[1] of a component that
// draws dark (alpha-blended particles and ribbons, a spawner's tint), whatever its hue and also a black one, becomes
// a light grey of hue Hue and saturation Sat (a warm hint; under 0.15, so never tan), its value Value[0] at v 0 to
// Value[1] at Dark[1]: the default's black shadow smoke reads as steam. Every other key, texel and palette entry is
// the charcoal style's.
type FireSteam struct {
	Hue   float64    `json:"hue"`
	Sat   float64    `json:"sat"`
	Value [2]float64 `json:"value"`
}

// FireRedFlame is a DarkRedFlame effect's dark red (SKIN2k): a key or texel of value v below FireRecolor.Dark[1],
// whatever its hue, gets the hue Hue[0] (at v 0) to Hue[1] (at Dark[1]) and the saturation Sat. Its value: a key of a
// component that draws dark (alpha-blended particles and ribbons, a spawner's tint) takes Value[0] to Value[1], so a
// black smoke turns a bright red that still reads as red, not maroon, when it blends over the grass; any other key
// (additive), texel or palette entry keeps its value, so black stays black and nothing glows that didn't. From
// Dark[1] up the fire colour, with no blend between (a bright red blended into a grey is a pink-brown).
type FireRedFlame struct {
	Hue   [2]float64 `json:"hue"`
	Sat   float64    `json:"sat"`
	Value [2]float64 `json:"value"`
}

// FireStop is a hue (degrees) at a value (0..1); the stops in rising V.
type FireStop struct {
	V   float64 `json:"v"`
	Hue float64 `json:"hue"`
}

// SkinEvent gives a custom skin a def of its own for one of its shaper's skinned events (SKIN2b): a copy of the base
// skin's def with each effect name in Effects renamed, the new names exported by an added effect directory
// (setup/skins EffectsPackage), since a skin's textures never reach an effect's (an effect names its textures by path
// hash). Look says what the new names draw: LookOwn (SKIN2c) copies of the base def's effects, the same shape, motion,
// bones and timing, with their particles' colour curves recoloured by Recolor; LookDonor (SKIN2b) the shipped Donor
// effects, aliased.
type SkinEvent struct {
	Event   string         `json:"event"`             // the shaper's skinned event ("shadow_assassin_mantle_smoke_effect")
	Def     string         `json:"def"`               // the new def's asset name without the class ("<skin>_mantle_smoke_effect")
	Look    string         `json:"look"`              // LookOwn, LookFire or LookDonor ("" is LookDonor)
	Dark    string         `json:"dark,omitempty"`    // LookFire: the style of the effects' dark keys, DarkCharcoal (""), DarkRedFlame (SKIN2k) or DarkSteam
	Recolor *EffectRecolor `json:"recolor,omitempty"` // LookOwn's colours
	Effects []EffectAlias  `json:"effects"`           // every effect name of the base skin's def, each renamed
	// Keep (SKINFX, the rule form; no member of format 1) are effect names of the base def left as they are (their
	// entries keep the shipped names: a per-viewer effect, an effect the rules keep or no directory exports), every
	// other name renamed by Effects.
	Keep []string `json:"-"`
}

// The styles of a LookFire event's dark keys and texels (SKIN2k).
const (
	// DarkCharcoal (SKIN2h's; "" too): a dark key becomes a near-neutral warm charcoal of its own luminance
	// (FireRecolor.Dark, DarkSat), black stays black.
	DarkCharcoal = "charcoal"
	// DarkRedFlame: a dark key of any hue becomes a saturated red (FireRecolor.RedFlame); in a component that draws
	// dark (alpha-blended: black smoke) also a black one, lifted to a bright red, so the effect reads as one fire from
	// red through orange to yellow.
	DarkRedFlame = "redflame"
	// DarkSteam (SKIN6): a dark key of a component that draws dark, also a black one, becomes a light warm grey
	// (FireRecolor.Steam): the black shadow smoke turns into steam; the rest as DarkCharcoal.
	DarkSteam = "steam"
)

// The looks of a SkinEvent's effects.
const (
	LookOwn   = "own"   // copies of the base def's effects, recoloured
	LookDonor = "donor" // aliases of shipped donor effects
	LookFire  = "fire"  // copies of the base def's effects with their whole trees, in fire colours (CustomSkin.Fire)
	LookMap   = "map"   // the same copies recoloured by a mapping (SkinFire.Maps; SKINFX's rule form only)
)

// EffectAlias renames one effect of the base def (From) to Name, which the added effect directory exports as a
// recoloured copy of From (LookOwn, LookFire) or as the shipped effect Donor (LookDonor). SKIN6, LookFire only: with
// Donor set the fire copy is made of the shipped effect Donor instead of From (its whole tree, in the skin's fire
// colours), and Rate (0: as shipped) scales the rate curves of the copy's particles, the particles it emits a second.
type EffectAlias struct {
	From  string  `json:"from"`
	Name  string  `json:"name"`
	Donor string  `json:"donor,omitempty"`
	Rate  float64 `json:"rate,omitempty"`
	// Map is a LookMap event's effect's mapping, an index of SkinFire.Maps (SKINFX; no member of format 1).
	Map int `json:"-"`
}

// RateOff is an EffectAlias.Rate that leaves an effect's emitters with nothing to emit (a particle in days): the name
// stays, as the def needs it, and draws nothing.
const RateOff = 1e-6

// EffectRecolor recolours a copied effect's particle colour curves (SKIN2c), key by key: a key whose RGB maximum is
// below Black becomes Dark (hue in degrees, saturation, value), so a black smoke turns a dark brown; a grey key
// (saturation below 0.05) stays; any other key's hue maps linearly from Hue (degrees, Hue[0] < Hue[1]) onto To,
// clamped at the window's ends, its saturation becomes at least SatMin and its value min(1, v*Value).
type EffectRecolor struct {
	Hue    [2]float64 `json:"hue"`
	To     [2]float64 `json:"to"`
	SatMin float64    `json:"sat_min"`
	Value  float64    `json:"value"`
	Black  float64    `json:"black"`
	Dark   [3]float64 `json:"dark"`
}

// Noun is the skin's Noun asset name, CollectionItem its collection item's, Ghost the Noun Doll's ultimate looks up
// for a shaper of this skin (modifier_Doll_R_SeverSoulHandler: GetAssetName(target) .. "_DollGhost.Noun").
func (s CustomSkin) Noun() string           { return s.Name + ".Noun" }
func (s CustomSkin) CollectionItem() string { return s.Name + ".CollectionItem" }
func (s CustomSkin) Ghost() string          { return s.Name + "_DollGhost.Noun" }

// Table is the string table the collection item's names are in: FNV-1 of the lower-cased skin name, as for every
// shipped skin (the "<table>!0x<id>" Keys).
func (s CustomSkin) Table() uint32 { return AssetID(s.Name) }

// The custom skins' catalog ids (SKINPKG1): a fixed range above build 854's (its catalogIDs run from 0x105169CD to
// 0x126517A9), the low 24 bits of the FNV-1 of the lower-cased name inside it. Two skins of one set whose ids
// collide are refused (setup/skinc, rule set.unique).
const (
	SkinCatalogBase = 0x14000000
	SkinCatalogMask = 0x00FFFFFF
)

// SkinCatalogID is the catalog id a custom skin of that name gets: no hand-picked numbers.
func SkinCatalogID(name string) uint32 { return SkinCatalogBase | AssetID(name)&SkinCatalogMask }

// The string ids of the collection item's three texts (the ones every shipped skin's table uses).
const (
	SkinTitleID = 0x0d0712d6
	SkinShortID = 0x0b6a9b6a
	SkinAboutID = 0x816f907b
)

// SkinArt is a custom skin's own model and textures (SKIN2): made at setup time from the copy's own files, never
// shipped. The default skin's model is copied to heroes/<hero>/<Folder>/models/<Model> with every texture of the
// hero's folders renamed into heroes/<hero>/<Folder>/; each texture is copied there, the colour ones recoloured (the
// body's diffuse map, the knives' and the mantle's with Diffuse, the specular map with Specular; the normal map
// unchanged), and so is the skin's card (the Noun's purchase icon, also the collection item's thumbnail). The portrait
// and the minimap icon stay the default skin's, as for every shipped skin.
type SkinArt struct {
	Folder   string  // the skin's own folder under the hero's ("gold")
	Archive  string  // the shipped archive with the default skin's model and textures ("ShadowAssassin.snap")
	Model    string  // the model copy's file name ("shadowassassin_gold.bmdl")
	Diffuse  Recolor // the diffuse maps and the card
	Specular Recolor // the specular map (coloured: it carries the diffuse's hues)
	Regions  []RegionRecolor
	Icons    *Recolor   // SKINB: the card's own recolour; nil: Diffuse
	Paint    *SkinPaint // SKIN5a: textures painted from our own masks and overlays instead of Diffuse/Specular/Regions
	Parts    string     // SKIN5b: our own pieces of geometry, the folder in FS ("parts", its parts.json)
	// SKIN5e: the card (a Texture names the shipped file) painted by a recipe from our own masks and overlays
	// instead of the Icons/Diffuse recolour. Diffuse layers and overlays only (no specular map, no material, no emit:
	// the alpha stays the shipped one).
	IconPaint *SkinPaint

	// SKINPKG1: a skin package's art (setup/skinc loads a folder into a CustomSkin). FS is the package's folder:
	// Parts, Drops and Card are paths in it (the build refuses them without it).
	FS fs.FS
	// Plain is the explicit no-op path (a zero Recolor is not an identity: it greys every coloured texel): a recolour
	// that is the zero Recolor is left out, so a texture neither painted nor dropped in is copied as shipped (no
	// decode) and the card too. Diffuse, Specular and Icons apply only when set. Every package skin is Plain.
	Plain bool
	// Drops are the package's dropped-in textures (SKINPKG1), each replacing one texture of the model.
	Drops []TextureDrop
	// Card is the package's card picture (a PNG in FS, the card's size exactly); "": none.
	Card string
}

// TextureDrop replaces one texture of a skin's model (SKINPKG1): Texture is the shipped file's name (case-insensitive,
// "Shadow_Assassin_D.dds"), File a PNG of its size in SkinArt.FS. Whole, a texel's colour is the PNG's over the
// shipped texel by the PNG's alpha (opaque: the PNG's, transparent: the shipped one; the texture's own alpha stays
// the shipped one); Delta, the PNG is the packed form skinc pack writes: alpha 0 the shipped texel, alpha 255 the
// shipped texel's RGB plus the PNG's RGB (each modulo 256), no other alpha.
type TextureDrop struct {
	Texture, File string
	Delta         bool
}

// SkinPaint paints some of a skin's textures from our own data (SKIN5a): a recipe per texture and
// the grey masks and RGBA overlays it names, all in the skin package's folder <Dir> of FS (paint/; made by the skin's maker, e.g. in Blender from the
// model's geometry and their own ornament; no game pixels in them). A painted
// texture replaces the Diffuse/Specular recolour and the Regions for that texture; the others (the mantle, the icons)
// keep them.
type SkinPaint struct {
	Dir      string // the folder in FS ("paint")
	Textures []PaintTexture

	// FS is the folder Dir is in (a skin package's folder, SKINPKG1; there is no other since SKINPKG2).
	FS fs.FS
}

// PaintTexture is one painted texture: Texture (a file name of the model's diffuse maps, case-insensitive) painted
// by Recipe (a JSON file in the folder, setup/skins paint.go's format); Specular, when set, is the same
// material's specular map, painted with the recipe's "spec" ramps and the same weights.
type PaintTexture struct {
	Texture, Specular, Recipe string
}

// RegionRecolor recolours one part of the model (SKIN2e), chosen by the model rather than by colour: the UV islands
// (triangles joined through vertices with the same position and UV) of every mesh drawn with the texture's
// material, an island taken when at least half of its triangles have their dominant bone (the largest weight summed
// over the three vertices) in Bones. Their UVs are rasterised into a mask at the texture's size: 1 on the texels
// they cover and Grow texels around them, fading to 0 over Feather more, and 0 on any texel another triangle of
// the material covers. Inside the mask, after the hue recolour (Diffuse, Specular), a texel's luminance indexes a
// colour ramp (RegionRamp), blended by the mask; the icons and the other textures stay.
//
// SKIN2f: a part that is only a piece of an island (the belt, a band of the torso's island) is picked with Bound,
// Texels and MinRun: a triangle counts when every weight of its three vertices is on Bones (Bound; not just the
// dominant one) and its texels in the material's shipped diffuse map pass Texels; an island under half counting gives
// its runs of counting triangles (joined through vertices, as the islands are) of at least MinRun triangles. A texel
// on a run's seam with the rest of its island belongs to the triangle that holds its centre.
type RegionRecolor struct {
	Name          string     // a label for the logs and tests ("boots")
	Bones         []string   // the bones that pick the islands (the dominant bone, or with Bound every weight)
	Bound         bool       // a triangle counts only when all its vertices' weights are on Bones
	Texels        *TexelTest // a triangle counts only when its texels pass (nil: no test)
	MinRun        int        // 0: whole islands only; else also runs of at least MinRun counting triangles
	Grow, Feather float64    // texels
	Diffuse       RegionRamp
	Specular      RegionRamp
}

// TexelTest is a region's colour test on a triangle's texels in the material's shipped diffuse map (those whose
// centres it holds): their mean luminance (0.299 R + 0.587 G + 0.114 B, 0..1) at most MaxLum and their mean chroma
// (RGB maximum minus minimum, 0..1) at most MaxChroma, so dark grey leather or metal passes and the outfit's purple,
// the trims and the skin don't.
type TexelTest struct{ MaxLum, MaxChroma float64 }

// RegionRamp maps a texel's luminance (0.299 R + 0.587 G + 0.114 B, 0..1) onto a colour ramp: t = ((L - Lum[0]) /
// (Lum[1] - Lum[0]))^Gamma clamped to 0..1, then the colour between the two Stops around t (linear in RGB). No stops:
// the texture stays. Alpha stays.
type RegionRamp struct {
	Lum   [2]float64
	Gamma float64
	Stops []RampStop
}

// RampStop is one colour of a ramp at position At (0..1, the stops in rising order).
type RampStop struct {
	At  float64
	RGB [3]uint8
}

// Recolor is a hue window moved onto another: a pixel's weight is 1 inside Hue (degrees, Hue[0] < Hue[1]), fading to
// 0 over Feather degrees outside it, times a rise from 0 at chroma (the RGB maximum minus minimum, 0..1) Chroma[0]
// to 1 at Chroma[1] (greys and near-blacks stay: a dark pixel's saturation is mostly block-compression noise, which
// a saturation threshold turned into orange specks on the black belt and the metal). Its hue maps linearly from Hue onto To (clamped at the window's ends), its saturation becomes min(1, s*SatScale+SatAdd)
// and its value 1-(1-v)^Lift (1 keeps it; more lifts the mid-tones); the result is blended with the original by the
// weight. Alpha stays.
type Recolor struct {
	Hue, To, Chroma  [2]float64
	Feather          float64
	SatScale, SatAdd float64
	Lift             float64
}

// CustomSkinItem is a custom skin's content item: a shaper skin of its shaper, marked Item.Custom (who owns it:
// blaze/skinaccess.go).
func CustomSkinItem(s CustomSkin) Item {
	return Item{
		CatalogID:  s.CatalogID,
		Name:       s.Name,
		Type:       "shaper skin",
		ItemType:   ItemShaperSkin,
		Status:     StatusNone,
		Asset:      s.Noun(),
		Title:      s.Title,
		MaxOwnable: 1,
		Shaper:     s.Shaper,
		Custom:     true,
	}
}

// AddCustomSkins adds the custom skins' items (dgserver --skins). A skin whose shaper has no shaper item, or
// whose catalogID or asset is taken, is refused; the content stays as it was then.
func (c *Content) AddCustomSkins(skins []CustomSkin) error {
	if c.Empty() {
		return fmt.Errorf("content: custom skins need a content file")
	}
	add := make([]Item, 0, len(skins))
	for _, s := range skins {
		it := CustomSkinItem(s)
		shaper := false
		for _, o := range c.Items {
			if o.ItemType == ItemShaper && o.Shaper == s.Shaper {
				shaper = true
			}
			if o.CatalogID == it.CatalogID || strings.EqualFold(o.Asset, it.Asset) || strings.EqualFold(o.Name, it.Name) {
				return fmt.Errorf("content: custom skin %s: catalogID %#x or its name is taken by %q", s.Name, s.CatalogID, o.Name)
			}
		}
		if !shaper {
			return fmt.Errorf("content: custom skin %s: no shaper item for %s", s.Name, s.Shaper)
		}
		add = append(add, it)
	}
	old := c.Items
	c.Items = append(append([]Item(nil), old...), add...)
	if err := c.index(); err != nil {
		c.Items = old
		_ = c.index()
		return err
	}
	return nil
}
