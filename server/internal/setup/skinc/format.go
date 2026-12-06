// Package skinc is the skin compiler (SKINPKG1; the skin package, format 1): it reads a skin
// package, a folder skins/<name>/ holding only the maker's work, checks it against its rules (an allow-list: what it
// doesn't know it refuses), turns it into a content.CustomSkin with the package's folder as the art's file system,
// and builds it from the player's own untouched game files with setup/skins. The format is cumulative: an empty
// folder is a copy of its shaper's default skin as a skin of its own, and each file customises it further:
//
//	<texture>.png, diffuse.png, specular.png   a base texture replaced (whole, or transparent where the base stays)
//	<texture>.delta.png                        the same as skinc pack stores it (the difference to the base)
//	skin.json                                  texts, shaper, tint, recolours, paint recipes, the card's recipe
//	effects.json                               the skin's own ability effects (its defs of the skinned events)
//	paint/*.json, paint/*.png                  paint recipes and their masks and overlays
//	parts/parts.json, parts/*.json, *.png      extra geometry (the pieces' manifest, piece files, atlas)
//	parts/*.glb                                extra geometry as glTF binary (SKINGEO), with or without parts.json
//	card.png                                   the card (the small picture in shaper select and the Collection)
//
//	effects/*.png                              the rule form's own effect textures (SKINFX)
//
// effects.json is format 1 (the events written out) or 2 (the rule form, SKINFX). parts/*.glb is SKINGEO's
// extra geometry (with or without parts.json).
package skinc

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"dawngate/server/internal/pkgdist"
	"dawngate/server/internal/setup/skinlimit"
	"dawngate/server/internal/setup/skins"
	"dawngate/server/internal/setup/skinset"
)

// Format is the package format this compiler reads.
const Format = 1

// Version is the compiler's version; a build's bytes change only with it (or with the game's files).
const Version = "skinc 1"

// The bounds (skinlimit holds them all, SKINSEC).
const (
	MaxNameLen   = skinlimit.NameLen
	MaxFiles     = skinlimit.Files
	MaxBytes     = skinlimit.Bytes     // a package's files together
	MaxJSONBytes = skinlimit.JSONBytes // one JSON file
	MaxSide      = skinlimit.Side      // a PNG's side
	MaxTitle     = skinlimit.Title     // the collection's name
	MaxShort     = skinlimit.Short     // the card's label
	MaxAbout     = skinlimit.About     // the description
	MaxFileName  = skinlimit.FileName
)

// Finding is one failed rule: its id, the severity, the file it is about (relative to the package, "" for the
// package) and the message.
type Finding struct {
	Rule     string `json:"rule"`
	Severity string `json:"severity"`
	Skin     string `json:"skin,omitempty"`
	File     string `json:"file,omitempty"`
	Message  string `json:"message"`
	// Clearance is a parts.clearance warning's measure (SKINGEO: piece, animation, frame, share, depth).
	Clearance *skins.ClearanceResult `json:"clearance,omitempty"`
}

// Severities. Skipped: the skin is valid but left out of the set (the five-skin limit).
const (
	Error   = "error"
	Warning = "warning"
	Skipped = "skipped"
)

func (f Finding) String() string {
	s := f.Severity + " " + f.Rule
	if f.Skin != "" {
		s += " " + f.Skin
	}
	if f.File != "" {
		s += " (" + f.File + ")"
	}
	return s + ": " + f.Message
}

// Errors counts the findings of severity Error.
func Errors(fs []Finding) int {
	n := 0
	for _, f := range fs {
		if f.Severity == Error {
			n++
		}
	}
	return n
}

// Spec is skin.json: every member optional, unknown members refused.
type Spec struct {
	Format     *int          `json:"format,omitempty"`
	Title      string        `json:"title,omitempty"`
	Short      string        `json:"short,omitempty"`
	About      string        `json:"about,omitempty"`
	Shaper     string        `json:"shaper,omitempty"`
	Tint       []float64     `json:"tint,omitempty"` // three numbers (a slice: an array would take two silently)
	Recolor    *SpecRecolors `json:"recolor,omitempty"`
	Paint      []SpecPaint   `json:"paint,omitempty"`
	CardRecipe string        `json:"card_recipe,omitempty"`
}

// SpecRecolors are the hue recolours: of the diffuse maps (every texture of the model but the normal and specular
// maps), of the specular maps and of the card (without its own, the card takes the diffuse one).
type SpecRecolors struct {
	Diffuse  *SpecRecolor `json:"diffuse,omitempty"`
	Specular *SpecRecolor `json:"specular,omitempty"`
	Card     *SpecRecolor `json:"card,omitempty"`
}

// SpecRecolor is content.Recolor in JSON: hue and to required, chroma [0.04, 0.1], feather 0, sat_scale 1,
// sat_add 0 and lift 1 when left out.
type SpecRecolor struct {
	Hue      []float64 `json:"hue"` // two numbers each (slices: an array would take one silently)
	To       []float64 `json:"to"`
	Chroma   []float64 `json:"chroma,omitempty"`
	Feather  float64   `json:"feather,omitempty"`
	SatScale *float64  `json:"sat_scale,omitempty"`
	SatAdd   float64   `json:"sat_add,omitempty"`
	Lift     *float64  `json:"lift,omitempty"`
}

// SpecPaint paints one texture (content.PaintTexture): texture a base texture's file name, specular the same
// material's specular map ("": not painted), recipe a JSON file in paint/.
type SpecPaint struct {
	Texture  string `json:"texture"`
	Specular string `json:"specular,omitempty"`
	Recipe   string `json:"recipe"`
}

// Package is a loaded skin package: its name (the folder's), skin.json and its files in memory.
type Package struct {
	Dir   string
	Name  string
	Spec  Spec
	Files map[string][]byte // by relative path with forward slashes
	// Drops are the texture files at the top level (not card.png), by file name.
	Drops []string
	// Effects is effects.json format 1 (SKINPKG2), Rules format 2 (SKINFX); both nil without one.
	Effects *Effects
	Rules   *EffectsRules
}

// FS is the package's files as a read-only file system.
func (p *Package) FS() fs.FS { return memFS(p.Files) }

// Has says whether the package holds a file.
func (p *Package) Has(name string) bool { _, ok := p.Files[name]; return ok }

var (
	nameRE = regexp.MustCompile(`\A[a-z][a-z0-9_]*\z`)
	fileRE = regexp.MustCompile(`\A[A-Za-z0-9][A-Za-z0-9_.-]*\z`)
	keyRE  = regexp.MustCompile(`\A[a-z][a-z0-9_]*\z`)
)

// ReservedSuffixes end names the build makes itself (the default skins' skinNames, the Doll ghosts' Nouns).
var ReservedSuffixes = []string{"_default", "_dollghost"}

// CheckName is the name rules that need no game: name.syntax and name.reserved.
func CheckName(name string) []Finding {
	var out []Finding
	if len(name) > MaxNameLen || !nameRE.MatchString(name) || strings.Contains(name, "__") || strings.HasSuffix(name, "_") ||
		!strings.Contains(name, "_") {
		out = append(out, Finding{Rule: RuleNameSyntax, Severity: Error, Skin: name, Message: fmt.Sprintf(
			"the name is <shaper>_<skin>: lower case a-z, 0-9 and _, a letter first, at most %d characters, no __ and no _ at the end", MaxNameLen)})
	}
	for _, s := range ReservedSuffixes {
		if strings.HasSuffix(name, s) {
			out = append(out, Finding{Rule: RuleNameReserved, Severity: Error, Skin: name,
				Message: fmt.Sprintf("a name ending %s is the game's (or the build's) own", s)})
		}
	}
	return out
}

// Load reads a package folder into memory and checks what needs no game: the name, the files (an allow-list), the
// limits, the PNGs' headers and skin.json. A package with an error finding is not usable; the package is returned
// as far as it was read.
func Load(dir string) (*Package, []Finding) {
	name := filepath.Base(filepath.Clean(dir))
	p := &Package{Dir: dir, Name: name, Files: map[string][]byte{}}
	out := CheckName(name)
	add := func(rule, file, format string, a ...any) {
		out = append(out, Finding{Rule: rule, Severity: Error, Skin: name, File: file, Message: fmt.Sprintf(format, a...)})
	}
	st, err := os.Lstat(dir)
	if err != nil || !st.IsDir() {
		add(RuleFilesUnknown, "", "the package is not a folder")
		return p, out
	}
	total, count, full := 0, 0, false
	lower := map[string]string{}
	var walk func(rel string, depth int)
	walk = func(rel string, depth int) {
		ents, err := os.ReadDir(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil {
			add(RuleFilesUnknown, rel, "can't be read: %v", err)
			return
		}
		for _, e := range ents {
			if full {
				return
			}
			if rel == "" && e.Name() == skinset.MarkerFile && e.Type().IsRegular() {
				continue // the delivery's marker (skinset, SKINDIST2): not the package's, not counted, not read
			}
			r := path.Join(rel, e.Name())
			if o, ok := lower[strings.ToLower(r)]; ok {
				add(RuleFilesName, r, "differs from %s only in case", o)
				continue
			}
			lower[strings.ToLower(r)] = r
			if !fileNameOK(e.Name()) {
				add(RuleFilesName, r, "%s", fileNameRule)
				continue
			}
			if !caseOK(r, e.IsDir()) {
				add(RuleFilesName, r, "%s", caseRule)
				continue
			}
			kind := classify(r, e.IsDir())
			switch kind {
			case kindUnknown:
				what := "file"
				if e.IsDir() {
					what = "folder"
				}
				add(RuleFilesUnknown, r, "a %s the format doesn't know (skin.json, effects.json, card.png, <texture>.png, <texture>.delta.png, paint/, parts/ with .json, .png and .glb, effects/)", what)
				continue
			case kindDir:
				if e.Type()&fs.ModeSymlink != 0 || depth > 0 {
					add(RuleFilesUnknown, r, "a folder the format doesn't know")
					continue
				}
				walk(r, depth+1)
				continue
			}
			if !e.Type().IsRegular() {
				add(RuleFilesUnknown, r, "not a plain file")
				continue
			}
			info, err := e.Info()
			if err != nil {
				add(RuleFilesUnknown, r, "can't be read: %v", err)
				continue
			}
			count++
			total += int(info.Size())
			if count > MaxFiles || total > MaxBytes {
				add(RuleFilesLimits, r, "a package holds at most %d files and %d MB", MaxFiles, MaxBytes>>20)
				full = true
				return
			}
			if kind == kindJSON && info.Size() > MaxJSONBytes {
				add(RuleFilesLimits, r, "a JSON file is at most %d KB", MaxJSONBytes>>10)
				continue
			}
			if kind == kindGLB && info.Size() > skins.MaxGLBBytes {
				add(RuleFilesLimits, r, "a .glb is at most %d MB", skins.MaxGLBBytes>>20)
				continue
			}
			b, err := readAtMost(filepath.Join(dir, filepath.FromSlash(r)), info.Size())
			if err != nil {
				add(RuleFilesUnknown, r, "can't be read: %v", err)
				continue
			}
			if kind == kindJSON {
				if err := jsonSyntax(b); err != nil {
					add(RuleJSONStrict, r, "%v", err)
					continue
				}
			}
			if kind == kindPNG {
				cfg, err := png.DecodeConfig(bytes.NewReader(b))
				switch {
				case err != nil:
					add(RulePNGDecode, r, "not a PNG: %v", err)
					continue
				case cfg.Width < 1 || cfg.Height < 1 || cfg.Width > MaxSide || cfg.Height > MaxSide:
					add(RulePNGSize, r, "%d x %d: a picture is at most %d a side", cfg.Width, cfg.Height, MaxSide)
					continue
				}
				if rel == "" && r != "card.png" {
					p.Drops = append(p.Drops, r)
				}
			}
			p.Files[r] = b
		}
	}
	walk("", 0)
	sort.Strings(p.Drops)
	if b, ok := p.Files["skin.json"]; ok {
		if err := StrictJSON(b, &p.Spec); err != nil {
			add(RuleJSONStrict, "skin.json", "%v", err)
			p.Spec = Spec{}
		} else {
			out = append(out, checkSpec(name, &p.Spec)...)
		}
	}
	if b, ok := p.Files[EffectsFile]; ok {
		switch f := effectsFormat(b); f {
		case FormatRules: // SKINFX: the rule form
			r := &EffectsRules{}
			if err := StrictJSON(b, r); err != nil {
				add(RuleJSONStrict, EffectsFile, "%v", err)
			} else {
				p.Rules = r
				out = append(out, checkRules(p, r)...)
			}
		case Format:
			e := &Effects{}
			if err := StrictJSON(b, e); err != nil {
				add(RuleJSONStrict, EffectsFile, "%v", err)
			} else {
				p.Effects = e
				out = append(out, checkEffects(name, e)...)
			}
		default:
			add(RuleFormatVersion, EffectsFile, "format %d; effects.json is format 1 (events written out) or 2 (rules)", f)
		}
	}
	if hasEffectsDir(p) && p.Rules == nil {
		add(RuleEffectsTextures, EffectsDir, "effects/ is read by effects.json's rule form (format 2) only")
	}
	out = append(out, checkFiles(p)...)
	return p, out
}

// readAtMost reads a file that must be size bytes (it may not grow between the listing and the read).
func readAtMost(name string, size int64) ([]byte, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, size+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) != size {
		return nil, fmt.Errorf("changed while read")
	}
	return b, nil
}

type fileKind int

const (
	kindUnknown fileKind = iota
	kindDir
	kindJSON
	kindPNG
	kindGLB
)

// classify is the allow-list of a package's files and folders.
func classify(rel string, dir bool) fileKind {
	low := strings.ToLower(rel)
	top, rest, sub := strings.Cut(low, "/")
	switch {
	case !sub && dir:
		switch top {
		case "paint", "parts", "effects":
			return kindDir
		}
		return kindUnknown
	case !sub:
		switch {
		case low == "skin.json":
			return kindJSON
		case low == "effects.json":
			return kindJSON
		case strings.HasSuffix(low, ".png"):
			return kindPNG
		}
		return kindUnknown
	case dir:
		return kindUnknown
	}
	switch {
	case top == "parts" && strings.HasSuffix(rest, ".glb"):
		return kindGLB
	case top == "effects" && !strings.HasSuffix(rest, ".png"):
		return kindUnknown
	case strings.HasSuffix(rest, ".json"):
		return kindJSON
	case strings.HasSuffix(rest, ".png"):
		return kindPNG
	}
	return kindUnknown
}

// fileNameOK is a file or folder name's rule (files.name): A-Z a-z 0-9 _ . -, a letter or digit first, at most
// MaxFileName characters, not ending with a dot (Windows drops it: "a." opens "a") and no Windows device name (CON,
// NUL, COM1, LPT9, ... with any extension: opening one reads the device, and the console waits for input). The last two
// were the delivery's own rules on top of the compiler's until SKINSEC; a hand-made folder can hold such names too
// (made through \\?\ paths), so the compiler refuses them for every package.
func fileNameOK(name string) bool {
	return len(name) <= MaxFileName && fileRE.MatchString(name) && !strings.HasSuffix(name, ".") && !pkgdist.DeviceName(name)
}

const fileNameRule = "a file name is A-Z, a-z, 0-9, _, . and -, a letter or digit first, at most 64 characters, " +
	"not ending with a dot and no Windows device name (CON, NUL, COM1, ...)"

// The format's own names (SKINSEC): its folders, its files and the kinds' extensions are lower case exactly. Before,
// classify compared them in any case, so Skin.json passed the allow-list and was then not read as skin.json, Paint/
// held recipes that paint/ references never found and Parts/ pieces were carried but never built: a package that
// shows one thing to its maker or the editor and builds another. A dropped texture's stem keeps any case (the base
// textures' names are mixed: Shadow_Assassin_D.png).
var lowerNames = map[string]bool{"skin.json": true, EffectsFile: true, CardFile: true, "diffuse.png": true, "specular.png": true,
	PaintDir: true, PartsDir: true, EffectsDir: true}

const caseRule = "the format's own names are lower case: skin.json, effects.json, card.png, diffuse.png, specular.png, " +
	"the folders paint, parts and effects, and the extensions .png, .delta.png, .json and .glb"

// caseOK says whether a path (with "/") keeps the format's names in lower case: a folder of the format's, a file of
// the format's own name, every extension the format reads.
func caseOK(rel string, dir bool) bool {
	parts := strings.Split(rel, "/")
	for i, p := range parts {
		last := i == len(parts)-1
		low := strings.ToLower(p)
		if (!last || dir) && lowerNames[low] && p != low {
			return false
		}
		if !last || dir {
			continue
		}
		if lowerNames[low] && p != low {
			return false
		}
		for _, ext := range []string{".delta.png", ".png", ".json", ".glb"} {
			if strings.HasSuffix(low, ext) {
				return strings.HasSuffix(p, ext)
			}
		}
	}
	return true
}

// CheckFile is Load's rule for one file of a package, by its path (with "/"), without the file: every part a name of
// files.name, at most one folder and that one of the format's (paint/, parts/, effects/), the file of a kind the format
// reads there (files.unknown, files.later). json says whether it is a JSON file (bound MaxJSONBytes), else a PNG.
// Load applies the same helpers (fileNameOK, classify, one folder level), so a path CheckFile accepts is one Load reads,
// and the other way round: skin delivery (skindist) takes it as its bundle's name rule, so a bundle can't carry a file
// the compiler wouldn't read, and what a new format version opens (SKINGEO's parts/*.glb) opens for both at once.
func CheckFile(rel string) (json bool, rule string, err error) {
	parts := strings.Split(rel, "/")
	for _, p := range parts {
		if !fileNameOK(p) {
			return false, RuleFilesName, fmt.Errorf("%q: %s", rel, fileNameRule)
		}
	}
	if !caseOK(rel, false) || (len(parts) == 2 && !caseOK(parts[0], true)) {
		return false, RuleFilesName, fmt.Errorf("%q: %s", rel, caseRule)
	}
	if len(parts) > 2 || (len(parts) == 2 && classify(parts[0], true) != kindDir) {
		return false, RuleFilesUnknown, fmt.Errorf("%q: a folder the format doesn't know", rel)
	}
	switch classify(rel, false) {
	case kindJSON:
		return true, "", nil
	case kindPNG, kindGLB:
		return false, "", nil
	}
	return false, RuleFilesUnknown, fmt.Errorf("%q: a file the format doesn't know (skin.json, effects.json, card.png, <texture>.png, <texture>.delta.png, paint/, parts/ with .json, .png and .glb, effects/)", rel)
}

// StrictJSON decodes one JSON value into v: valid UTF-8 without a byte order mark, member names in lower case (Go's
// decoder matches a name to a field in any case, so "Title" would read as title), no unknown member, no member twice,
// a Go array's member as an array of its length (the decoder would fill or drop), nothing after the value.
func StrictJSON(b []byte, v any) error {
	if !utf8.Valid(b) {
		return fmt.Errorf("not UTF-8")
	}
	if bytes.HasPrefix(b, []byte("\xef\xbb\xbf")) {
		return fmt.Errorf("a byte order mark (save it as UTF-8 without one)")
	}
	if err := noDuplicates(b, true); err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return fmt.Errorf("data after the JSON value")
	}
	var raw any
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	return checkArrays(raw, reflect.TypeOf(v), "")
}

// jsonSyntax is every package JSON file's syntax rule, whatever reads it (SKINSEC; skin.json and effects.json get
// StrictJSON's member rules on top): valid UTF-8 without a byte order mark, one value and nothing after it, no member
// twice in an object (encoding/json takes the last: a reader that takes the first would see another file), nested at
// most skinlimit.JSONDepth deep. The paint recipes and the parts files are read by skins with encoding/json, which
// matches member names in any case: their names may hold capitals (a material parameter's, EmissiveLevel).
func jsonSyntax(b []byte) error {
	if !utf8.Valid(b) {
		return fmt.Errorf("not UTF-8")
	}
	if bytes.HasPrefix(b, []byte("\xef\xbb\xbf")) {
		return fmt.Errorf("a byte order mark (save it as UTF-8 without one)")
	}
	if !json.Valid(b) {
		var v any
		return fmt.Errorf("not JSON: %v", json.Unmarshal(b, &v))
	}
	return noDuplicates(b, false)
}

// noDuplicates refuses an object with a member twice (encoding/json would take the last silently) and nesting deeper
// than skinlimit.JSONDepth; lower: member names lower case a-z, 0-9 and _ (StrictJSON's files).
func noDuplicates(b []byte, lower bool) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	depth := 0
	var walk func() error
	walk = func() error {
		t, err := dec.Token()
		if err != nil {
			return err
		}
		d, ok := t.(json.Delim)
		if !ok {
			return nil
		}
		if depth++; depth > skinlimit.JSONDepth {
			return fmt.Errorf("nested deeper than %d", skinlimit.JSONDepth)
		}
		defer func() { depth-- }()
		switch d {
		case '{':
			seen := map[string]bool{}
			for dec.More() {
				k, err := dec.Token()
				if err != nil {
					return err
				}
				key, _ := k.(string)
				if lower && !keyRE.MatchString(key) {
					return fmt.Errorf("the member %q: names are lower case a-z, 0-9 and _", key)
				}
				if seen[key] {
					return fmt.Errorf("the member %q twice", key)
				}
				seen[key] = true
				if err := walk(); err != nil {
					return err
				}
			}
		case '[':
			for dec.More() {
				if err := walk(); err != nil {
					return err
				}
			}
		}
		_, err = dec.Token() // the closing delimiter
		return err
	}
	return walk()
}

// memFS is a package's files in memory (fs.FS, fs.ReadFileFS).
type memFS map[string][]byte

func (m memFS) ReadFile(name string) ([]byte, error) {
	b, ok := m[name]
	if !ok || !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "read", Path: name, Err: fs.ErrNotExist}
	}
	return append([]byte(nil), b...), nil
}

// ReadDir lists a folder's files (the package has no deeper folders; SKINGEO lists parts/ for its .glb files).
func (m memFS) ReadDir(name string) ([]fs.DirEntry, error) {
	var out []fs.DirEntry
	for k, b := range m {
		if path.Dir(k) == name {
			out = append(out, fs.FileInfoToDirEntry(&memInfo{name: path.Base(k), size: int64(len(b))}))
		}
	}
	if len(out) == 0 {
		return nil, &fs.PathError{Op: "readdir", Path: name, Err: fs.ErrNotExist}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Name() < out[b].Name() })
	return out, nil
}

func (m memFS) Open(name string) (fs.File, error) {
	b, err := m.ReadFile(name)
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	return &memFile{name: path.Base(name), r: bytes.NewReader(b), size: int64(len(b))}, nil
}

type memFile struct {
	name string
	r    *bytes.Reader
	size int64
}

func (f *memFile) Stat() (fs.FileInfo, error) { return memInfo{f.name, f.size}, nil }
func (f *memFile) Read(b []byte) (int, error) { return f.r.Read(b) }
func (f *memFile) Close() error               { return nil }

type memInfo struct {
	name string
	size int64
}

func (i memInfo) Name() string       { return i.name }
func (i memInfo) Size() int64        { return i.size }
func (i memInfo) Mode() fs.FileMode  { return 0o444 }
func (i memInfo) ModTime() time.Time { return time.Time{} }
func (i memInfo) IsDir() bool        { return false }
func (i memInfo) Sys() any           { return nil }
