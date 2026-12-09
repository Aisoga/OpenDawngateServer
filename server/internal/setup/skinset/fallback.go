package skinset

// The fallback table (SKINFALL): a match-host copy's file of every asset its custom skins add that a match can name by
// id, each with its shipped twin, the asset of the shaper's default skin a client that lacks the skin is shown instead.
// The setup writes it beside the record (FallbackRel), before the record and removed with it; dgserver reads it with
// the record and hands each offered skin's pairs to the match host, which swaps the ids per connection.
//
//	format 1
//	skin <name> <version>              one per skin, the record's name and version (the table is bound to them)
//	pair <skin> <asset> <twin>         every asset of the skin the host can name and its twin, asset names with the class
//
// The pairs of a skin (Kind, derived from the names): its Noun (<skin>.Noun -> the default skin Noun), its Doll ghost
// (<skin>_DollGhost.Noun -> <base>_DollGhost.Noun), its per-skin nouns (<skin>_<variant>.Noun -> the variant) and its
// own event defs (<skin>_<event>.ServerEventDef -> the default skin's def of the event). The reader refuses a skin
// without its Noun and ghost pairs, an asset that isn't the skin's own name, a twin of another class or one that is a
// skin's asset, an id twice, and anything past the bounds below.

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// FallbackRel is a match-host copy's fallback table, relative to the copy (beside RecordRel).
const FallbackRel = "game/DG_CustomSkinsFallback.txt"

// FallbackName is the table's file name in the copy's game folder (the folder of Dawngate.exe).
const FallbackName = "DG_CustomSkinsFallback.txt"

// The reader's bounds: the file, the skins it holds and the pairs of one skin, an asset name's length. Build 854's
// most for one skin: its Noun, its ghost, 5 per-skin nouns (Sakari) and one def per skinned event of the shaper (58
// at most), so 65; a skin's table is some 4.6 KB with 31 defs.
const (
	MaxFallbackFile  = 4 << 20
	MaxFallbackSkins = 256
	MaxFallbackPairs = 256
	maxAssetName     = 160
)

// The kinds of a pair.
const (
	FallbackNoun    = "noun"    // <skin>.Noun -> the default skin Noun
	FallbackGhost   = "ghost"   // <skin>_DollGhost.Noun -> <base>_DollGhost.Noun
	FallbackVariant = "variant" // <skin>_<variant>.Noun -> the variant (a per-skin noun)
	FallbackDef     = "def"     // <skin>_<event>.ServerEventDef -> the default skin's def of the event
)

// FallbackPair is one asset of a skin and its twin, by name (with the class) and AssetCatalog id (FNV-1 of the
// lower-cased name: AssetID).
type FallbackPair struct {
	Kind    string
	Asset   string
	AssetID uint32
	Twin    string
	TwinID  uint32
}

// FallbackSkin is one skin's pairs: its Noun, its ghost, its per-skin nouns, its defs (the build's order).
type FallbackSkin struct {
	Name    string
	Version string
	Pairs   []FallbackPair
}

// Fallback is a copy's table: its skins in the record's order.
type Fallback struct {
	Skins []FallbackSkin
}

// FallbackComment are the table's comment lines.
var FallbackComment = []string{
	"The custom skins' fallback table of this match-host copy: every asset a skin adds that a match can name, and the",
	"shipped asset of the shaper's default skin a client that lacks the skin is shown instead. Written by the setup",
	"before the record of the skins (DG_CustomSkins.txt), removed with it.",
}

// AssetID is the AssetCatalog id of an asset name with its class ("shadow_assassin.Noun"): FNV-1 (32 bit) of the
// lower-cased name (the client's AssetCatalog_FindByName 0x008CF0F0; content.AssetID).
func AssetID(name string) uint32 {
	h := uint32(0x811C9DC5)
	for _, c := range []byte(strings.ToLower(name)) {
		h *= 0x01000193
		h ^= uint32(c)
	}
	return h
}

var assetRE = regexp.MustCompile(`\A[A-Za-z0-9_][A-Za-z0-9_-]*\.(?i:noun|servereventdef)\z`)

// assetClass is an asset name's class in lower case ("noun", "servereventdef"), "" when the name is no asset of the
// table's classes.
func assetClass(name string) string {
	if len(name) > maxAssetName || !assetRE.MatchString(name) {
		return ""
	}
	return strings.ToLower(name[strings.LastIndex(name, ".")+1:])
}

// FallbackKind is the kind of a skin's asset by its name ("" when it isn't the skin's own Noun or ServerEventDef).
func FallbackKind(skin, asset string) string {
	low, s := strings.ToLower(asset), strings.ToLower(skin)
	switch assetClass(asset) {
	case "noun":
		switch {
		case low == s+".noun":
			return FallbackNoun
		case low == s+"_dollghost.noun":
			return FallbackGhost
		case strings.HasPrefix(low, s+"_") && len(low) > len(s+"_.noun"):
			return FallbackVariant
		}
	case "servereventdef":
		if strings.HasPrefix(low, s+"_") && len(low) > len(s+"_.servereventdef") {
			return FallbackDef
		}
	}
	return ""
}

// NewFallbackPair is a pair with its kind and ids (the kind "" when asset isn't one of skin's own names).
func NewFallbackPair(skin, asset, twin string) FallbackPair {
	return FallbackPair{Kind: FallbackKind(skin, asset), Asset: asset, AssetID: AssetID(asset), Twin: twin, TwinID: AssetID(twin)}
}

// Skin is a skin's entry (ok false when the table has none).
func (f Fallback) Skin(name string) (FallbackSkin, bool) {
	for _, s := range f.Skins {
		if s.Name == name {
			return s, true
		}
	}
	return FallbackSkin{}, false
}

// Counts are a skin's pairs by kind: Noun, ghost, per-skin nouns, defs.
func (s FallbackSkin) Counts() (noun, ghost, variants, defs int) {
	for _, p := range s.Pairs {
		switch p.Kind {
		case FallbackNoun:
			noun++
		case FallbackGhost:
			ghost++
		case FallbackVariant:
			variants++
		case FallbackDef:
			defs++
		}
	}
	return
}

// Describe is a skin's pairs for a line: "33 pairs (1 Noun, 1 ghost, 0 per-skin nouns, 31 defs)".
func (s FallbackSkin) Describe() string {
	n, g, v, d := s.Counts()
	return fmt.Sprintf("%d pairs (%d Noun, %d ghost, %d per-skin nouns, %d defs)", len(s.Pairs), n, g, v, d)
}

// Text is the table as a file (comment lines prefixed with "# ").
func (f Fallback) Text(comment ...string) []byte {
	var b bytes.Buffer
	for _, c := range comment {
		b.WriteString("# " + c + "\n")
	}
	fmt.Fprintf(&b, "format %d\n", Format)
	for _, s := range f.Skins {
		b.WriteString("skin " + s.Name + " " + s.Version + "\n")
	}
	for _, s := range f.Skins {
		for _, p := range s.Pairs {
			b.WriteString("pair " + s.Name + " " + p.Asset + " " + p.Twin + "\n")
		}
	}
	return b.Bytes()
}

// Check is the table's rule (the reader's, and the writer's before it writes): valid skin names and versions, each
// skin once, at most MaxFallbackSkins; per skin at most MaxFallbackPairs pairs, its Noun and its ghost pair exactly
// once; every asset one of the skin's own names (FallbackKind) and the twin of the same class; no asset id twice in
// the table, and no twin that is an asset of the table.
func (f Fallback) Check() error {
	if len(f.Skins) > MaxFallbackSkins {
		return fmt.Errorf("%d skins, at most %d", len(f.Skins), MaxFallbackSkins)
	}
	ids := map[uint32]string{}
	seen := map[string]bool{}
	for _, s := range f.Skins {
		if !ValidName(s.Name) || !ValidVersion(s.Version) {
			return fmt.Errorf("%q %q is no skin and version", s.Name, s.Version)
		}
		if seen[s.Name] {
			return fmt.Errorf("skin %s twice", s.Name)
		}
		seen[s.Name] = true
		if len(s.Pairs) > MaxFallbackPairs {
			return fmt.Errorf("%s: %d pairs, at most %d", s.Name, len(s.Pairs), MaxFallbackPairs)
		}
		for _, p := range s.Pairs {
			ac, tc := assetClass(p.Asset), assetClass(p.Twin)
			switch {
			case ac == "" || tc == "":
				return fmt.Errorf("%s: %q -> %q: not two asset names of the table's classes", s.Name, p.Asset, p.Twin)
			case p.Kind == "" || p.Kind != FallbackKind(s.Name, p.Asset):
				return fmt.Errorf("%s: %s is none of the skin's own assets", s.Name, p.Asset)
			case ac != tc:
				return fmt.Errorf("%s: %s's twin %s is of another class", s.Name, p.Asset, p.Twin)
			case p.AssetID != AssetID(p.Asset) || p.TwinID != AssetID(p.Twin):
				return fmt.Errorf("%s: %s -> %s: the ids aren't the names'", s.Name, p.Asset, p.Twin)
			}
			if other, ok := ids[p.AssetID]; ok {
				return fmt.Errorf("%s: %s has the id %08x of %s", s.Name, p.Asset, p.AssetID, other)
			}
			ids[p.AssetID] = p.Asset
		}
		n, g, _, _ := s.Counts()
		if n != 1 || g != 1 {
			return fmt.Errorf("%s: %d Noun and %d ghost pairs, want one each", s.Name, n, g)
		}
	}
	for _, s := range f.Skins {
		for _, p := range s.Pairs {
			if a, ok := ids[p.TwinID]; ok {
				return fmt.Errorf("%s: %s's twin %s is (by its id %08x) the skin asset %s", s.Name, p.Asset, p.Twin, p.TwinID, a)
			}
		}
	}
	return nil
}

// ParseFallback reads a table: "format 1" first, "skin <name> <version>" lines, then "pair <skin> <asset> <twin>"
// lines of those skins; anything else, a file past MaxFallbackFile or a table that fails Check is an error.
func ParseFallback(b []byte) (Fallback, error) {
	if len(b) > MaxFallbackFile {
		return Fallback{}, fmt.Errorf("larger than %d KB", MaxFallbackFile>>10)
	}
	var f Fallback
	index := map[string]int{}
	pairs := false
	err := linesMax(b, MaxFallbackFile, func(key, val string) error {
		switch key {
		case "skin":
			if pairs {
				return errors.New("a skin line after the pairs")
			}
			name, ver, ok := strings.Cut(val, " ")
			if !ok || !ValidName(name) || !ValidVersion(ver) {
				return fmt.Errorf("not a skin line (skin <name> <version>): %q", val)
			}
			if _, ok := index[name]; ok {
				return fmt.Errorf("skin %s twice", name)
			}
			if len(f.Skins) >= MaxFallbackSkins {
				return fmt.Errorf("more than %d skins", MaxFallbackSkins)
			}
			index[name] = len(f.Skins)
			f.Skins = append(f.Skins, FallbackSkin{Name: name, Version: ver})
		case "pair":
			pairs = true
			parts := strings.Split(val, " ")
			if len(parts) != 3 {
				return fmt.Errorf("not a pair line (pair <skin> <asset> <twin>): %q", val)
			}
			i, ok := index[parts[0]]
			if !ok {
				return fmt.Errorf("a pair of %q, which no skin line names", parts[0])
			}
			if len(f.Skins[i].Pairs) >= MaxFallbackPairs {
				return fmt.Errorf("%s: more than %d pairs", parts[0], MaxFallbackPairs)
			}
			p := NewFallbackPair(parts[0], parts[1], parts[2])
			if p.Kind == "" || assetClass(p.Twin) == "" {
				return fmt.Errorf("not a pair of %s: %q", parts[0], val)
			}
			f.Skins[i].Pairs = append(f.Skins[i].Pairs, p)
		default:
			return fmt.Errorf("unknown line %q", key)
		}
		return nil
	})
	if err == nil {
		err = f.Check()
	}
	if err != nil {
		return Fallback{}, err
	}
	return f, nil
}

// FallbackPath is a copy's table (copy: the folder with game\).
func FallbackPath(copy string) string { return filepath.Join(copy, filepath.FromSlash(FallbackRel)) }

// ReadFallback reads the table of the copy whose game folder (the folder of Dawngate.exe) is game: dgserver's way
// from --gms-dir's resolved exe. ok false: none (a copy set up before the table existed, or without a record).
func ReadFallback(game string) (Fallback, bool, error) {
	path := filepath.Join(game, FallbackName)
	fh, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return Fallback{}, false, nil
	}
	if err != nil {
		return Fallback{}, false, err
	}
	defer fh.Close()
	b, err := io.ReadAll(io.LimitReader(fh, MaxFallbackFile+1))
	if err != nil {
		return Fallback{}, false, err
	}
	f, err := ParseFallback(b)
	if err != nil {
		return Fallback{}, false, fmt.Errorf("%s: %w", path, err)
	}
	return f, true, nil
}

// ReadCopyFallback reads a copy's table (copy: the folder with game\).
func ReadCopyFallback(copy string) (Fallback, bool, error) {
	return ReadFallback(filepath.Dir(FallbackPath(copy)))
}

// WriteFallback writes a copy's table (the setup's step before the record), after its Check.
func WriteFallback(copy string, f Fallback) error {
	if err := f.Check(); err != nil {
		return fmt.Errorf("skinset: the fallback table: %w", err)
	}
	b := f.Text(FallbackComment...)
	if len(b) > MaxFallbackFile {
		return fmt.Errorf("skinset: the fallback table is larger than %d KB", MaxFallbackFile>>10)
	}
	return writeFile(FallbackPath(copy), b)
}

// RemoveFallback removes a copy's table; none there is fine.
func RemoveFallback(copy string) error {
	err := os.Remove(FallbackPath(copy))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// For is the table's pairs of the skins of rec (a copy's record), by name: a skin the table holds in the record's
// version gets its pairs; one it lacks or holds in another version gets none and a note.
func (f Fallback) For(rec Set) (map[string][]FallbackPair, []string) {
	out := map[string][]FallbackPair{}
	var notes []string
	for _, k := range rec.Skins {
		s, ok := f.Skin(k.Name)
		switch {
		case !ok:
			notes = append(notes, k.Name+": not in the table")
		case s.Version != k.Version:
			notes = append(notes, fmt.Sprintf("%s: the table's version %s isn't the record's %s", k.Name, short(s.Version), k.Short()))
		default:
			out[k.Name] = append([]FallbackPair(nil), s.Pairs...)
		}
	}
	return out, notes
}

func short(v string) string {
	if len(v) < 16 {
		return v
	}
	return v[:16]
}
