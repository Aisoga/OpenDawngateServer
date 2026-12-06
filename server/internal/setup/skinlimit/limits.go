// Package skinlimit is every bound a skin package is held to, in one place: the package's files, its texts and JSON,
// the paint recipes, the geometry and its .glb reader, the effects in both formats, a shaper's skins and the delivery.
// A skin package comes from whoever runs a server and is checked and built on every player's machine, so each bound
// keeps a package that passes the compiler's rules from making the check or the build use unbounded memory or CPU, or
// from writing a value the 2014 client indexes with but doesn't check. The packages that apply them (skinc, skins,
// glb, skindist) name these constants; their old names (skinc.MaxFiles, skins.MaxPieces, ...) are aliases; the .glb
// reader's own Limits default to these and the import narrows them to the geometry's bounds.
//
// Each bound has a test at the bound and just past it: the list is at the top of skinc's limits_test.go.
package skinlimit

// The package (skinc.Load): what a folder or a bundle may hold.
const (
	NameLen   = 48       // a skin's name, <shaper>_<skin>
	Files     = 64       // files in a package
	Bytes     = 64 << 20 // a package's files together
	JSONBytes = 1 << 20  // one JSON file
	JSONDepth = 16       // a JSON file's nesting (the format's deepest is 5: a recipe's ramp stops)
	Side      = 4096     // a PNG's width or height
	FileName  = 64       // one part of a file's path
)

// The texts of skin.json (characters).
const (
	Title = 40  // the Collection's name
	Short = 24  // the card's label
	About = 400 // the description
)

// A paint recipe (paint/*.json, skins.loadRecipe). The painter keeps a float plane of the texture's size per layer and
// per mask it reads, so the planes are bounded by count and by bytes (PaintPlaneBytes, for the texture being painted).
const (
	PaintLayers     = 32        // layers of a recipe
	PaintOverlays   = 16        // overlays of a recipe
	PaintNames      = 16        // masks named in one list (a layer's mask, minus, a fill's within)
	PaintMasks      = 32        // different masks one recipe reads ("all" counted; the two skins read 25)
	PaintStops      = 16        // stops of a ramp
	PaintRadius     = 32        // a fill's blur and a rim's radius, texels
	PaintPlaneBytes = 512 << 20 // the painter's planes for one texture: (layers + masks + 5) x width x height x 4
	PaintEntries    = 16        // skin.json's paint entries (textures painted)
	Params          = 16        // material parameters a recipe or parts.json sets
	ParamValues     = 16        // values of one parameter
	ParamMax        = 1e4       // a parameter value's size
)

// Geometry (parts/, skins.readParts; the .glb reader's caps for the import are derived from them).
const (
	Pieces        = 32       // piece files and .glb primitives together
	PartVertices  = 32768    // all pieces together (the mesh's indices are 16-bit)
	PartTriangles = 32768    // all pieces together
	Coord         = 100.0    // a coordinate's size, game units (Kindra is about 7 tall)
	AtlasSide     = 2048     // an atlas side (a power of two)
	Palette       = 63       // the bones one palette mesh's pieces may use (the shipped palettes hold up to 63)
	GLBBytes      = 16 << 20 // one .glb
	DropBones     = 64       // bones parts.json drops
	Swells        = 16       // parts.json's swell rules
	SwellMin      = -0.5     // a swell's scale per axis: -0.5 pulls the vertices halfway to the centre
	SwellMax      = 1.0      // 1 doubles their distance from it
	MeshName      = 32       // parts.json's mesh name
	GLBJSON       = 1 << 20  // a .glb's JSON chunk
	GLBJSONDepth  = 32       // its nesting
	GLBNodes      = 512
	GLBImages     = 16
	GLBJoints     = 256 // joints of one skin
	// GLBValues is the most values the reader decodes from all accessors together, per element bound: the import's
	// element bound is 4 x PartVertices, so at most 32 x 131,072 = 4,194,304 values.
	GLBValuesPerElement = 32
)

// effects.json format 1 (the events written out).
const (
	Events        = 64  // events
	EventEffects  = 32  // effects of one event
	FireFiles     = 64  // fire textures, and fire models
	EffectNameLen = 96  // an event's, def's or effect's name
	FirePathLen   = 200 // a fire texture's or model's path
	FireStops     = 16
	FireRate      = 2 // a fire effect's emission rate, times the shipped one (the two skins use at most 0.2)
	FireArchives  = 4 // archives fire.textures name (each is read whole by the build; the two skins name 2)
)

// effects.json format 2 (the rule form).
const (
	FxWindows   = 8       // hue windows of one recolour
	FxOverrides = 64      // overrides
	FxEffects   = 256     // effect copies of one skin (all mappings)
	FxTextures  = 128     // texture copies of one skin (all mappings, the models' textures included)
	FxModels    = 64      // model copies of one skin
	FxBytes     = 8 << 20 // what one skin adds to the effect package, and to its art, each
)

// A shaper's skins and a server's.
const (
	ShaperSkins = 5 // a shaper's skins in all (its default, the shipped ones, the custom ones): the Collection shows 5
)

// Delivery (skindist; pkgdist's caps of the kept packages).
const (
	ServerSkins     = 32      // skins a server's list may name
	ServerKeptBytes = 1 << 30 // kept in a player's skins folder from one server
	FolderPackages  = 96      // delivered packages kept in all
	FolderBytes     = 3 << 30 // their bytes
	BundleHead      = 16 << 10
)
