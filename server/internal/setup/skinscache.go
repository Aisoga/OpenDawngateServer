package setup

import (
	"bytes"
	"compress/gzip"
	"encoding/gob"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"

	"dawngate/server/internal/setup/botprofiles"
	"dawngate/server/internal/setup/gamecontent"
	"dawngate/server/internal/setup/skinc"
	"dawngate/server/internal/setup/skins"
	"dawngate/server/internal/setup/skinset"
	"dawngate/server/internal/setup/snap"
)

// skinProducts is what a copy's steps take from the custom skins' build (skinc.Built): the built skins' names in the
// set's order, the number of effect names their effect package exports, the catalog source for the bot profiles'
// archive, the string table package, the effect package (nil: no skin has effects) and the fallback table. Only
// plain values, so the build record can keep it (skinsKept) and a later setup's steps get the same as the build's.
type skinProducts struct {
	Names       []string
	EffectCount int
	Source      botprofiles.CatalogSource
	Locale      []byte
	Effects     []byte
	Fallback    []skinset.FallbackSkin
}

func productsOf(b *skinc.Built) skinProducts {
	p := skinProducts{EffectCount: skins.EffectCount(b.Skins), Source: b.Source, Locale: b.Locale, Effects: b.Effects,
		Fallback: b.Fallback}
	for _, sk := range b.Skins {
		p.Names = append(p.Names, sk.Name)
	}
	return p
}

// newProducts is productsOf as a skinBuild holds it.
func newProducts(b *skinc.Built) *skinProducts {
	p := productsOf(b)
	return &p
}

// skinsKept is a custom skins' build as the record keeps it: the products and what stepSkinsSet reports (the set with
// its versions, the skins left out).
type skinsKept struct {
	Products skinProducts
	Set      skinset.Set
	Left     []skinset.Left
	Skipped  []string
}

// normalize makes every empty list nil. The record's encoding doesn't tell an empty list from none, and the steps
// don't either; every setup's steps get the normalized form, whether the build ran now or its result was kept.
func (k *skinsKept) normalize() {
	p := &k.Products
	if len(p.Names) == 0 {
		p.Names = nil
	}
	if len(p.Locale) == 0 {
		p.Locale = nil
	}
	if len(p.Effects) == 0 {
		p.Effects = nil
	}
	if len(p.Source.Entries) == 0 {
		p.Source.Entries = nil
	} else {
		p.Source.Entries = append([]botprofiles.CatalogEntry(nil), p.Source.Entries...)
	}
	for i := range p.Source.Entries {
		if len(p.Source.Entries[i].Tags) == 0 {
			p.Source.Entries[i].Tags = nil
		}
	}
	if len(p.Source.Files) == 0 {
		p.Source.Files = nil
	} else {
		p.Source.Files = append([]snap.File(nil), p.Source.Files...)
	}
	for i := range p.Source.Files {
		if len(p.Source.Files[i].Data) == 0 {
			p.Source.Files[i].Data = nil
		}
	}
	if len(p.Fallback) == 0 {
		p.Fallback = nil
	} else {
		p.Fallback = append([]skinset.FallbackSkin(nil), p.Fallback...)
	}
	for i := range p.Fallback {
		if len(p.Fallback[i].Pairs) == 0 {
			p.Fallback[i].Pairs = nil
		}
	}
	if len(k.Set.Skins) == 0 {
		k.Set.Skins = nil
	}
	if len(k.Left) == 0 {
		k.Left = nil
	}
	if len(k.Skipped) == 0 {
		k.Skipped = nil
	}
}

// skinsKey is the key of a copy's custom skins' build in the record ("" without the record, without a package to
// build, or when an input can't be read: the build then says why): the compiler; the selection (the packages in
// their order, the versions asked for, the names left out before the build, the server); every package folder's
// content (sums: by folder, for recordSkins); and what the build takes from the game: AssetData.snap and the
// English Locale.package by their content, and every archive's name table (archiveNames: the build looks texture
// and model names up in all of them, the copy's added archives too). The archives the build reads whole are in the
// record's entry (Reads) and checked against the manifest again before the kept result is used.
func (s *Setup) skinsKey(copy string, sel skinset.Selection) (key string, sums map[string]string) {
	if !s.cacheOn() || len(sel.Dirs) == 0 {
		return "", nil
	}
	k := newKey("skins", buildID(), sel.Dir, sel.Server)
	sums = map[string]string{}
	k.num(len(sel.Dirs))
	for _, d := range sel.Dirs {
		sum, err := hashDir(d)
		if err != nil {
			return "", nil
		}
		sums[d] = sum
		k.str(d, sum)
	}
	var names []string
	for n := range sel.Want {
		names = append(names, n)
	}
	sort.Strings(names)
	k.num(len(names))
	for _, n := range names {
		k.str(n, sel.Want[n])
	}
	k.num(len(sel.Left))
	for _, l := range sel.Left {
		k.str(l.Name, l.Why)
	}
	// MODFIX2-GO round 2: the entries a skin's asset ids are checked against (the installed maps')
	k.str(hashSources(s.skinOthers()))
	data := filepath.Join(copy, "game", "Data")
	for _, f := range []string{gamecontent.AssetDataSnap, gamecontent.LocalePackage} {
		sum, err := fileSum(filepath.Join(data, f))
		if err != nil {
			return "", nil
		}
		k.str(f, sum)
	}
	k.str(archiveNames(data))
	return k.sum(), sums
}

// encodeSkinsKept is a kept result's file: its values encoded (gob) and packed (the skins' textures and models are
// most of it: several times smaller packed).
func encodeSkinsKept(kept skinsKept) ([]byte, error) {
	var buf bytes.Buffer
	z, err := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
	if err != nil {
		return nil, err
	}
	if err := gob.NewEncoder(z).Encode(kept); err != nil {
		return nil, err
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// decodeSkinsKept reads a kept result's file back, normalized.
func decodeSkinsKept(raw []byte) (skinsKept, error) {
	var kept skinsKept
	z, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return kept, err
	}
	if err := gob.NewDecoder(z).Decode(&kept); err != nil {
		return kept, err
	}
	if err := z.Close(); err != nil {
		return kept, err
	}
	kept.normalize()
	return kept, nil
}

// skinsFile is where the record keeps a build's result: beside the record, named by the copy and the key.
func (s *Setup) skinsFile(copy, key string) string {
	name := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '_'
	}, s.show(copy))
	return filepath.Join(s.Root, BuildCacheDir, "skins-"+name+"-"+key[:16]+".bin")
}

// skinsRecorded fills b from the kept result of a build with key: the record has the key, the copy's archives that
// build read are still the build's own, and the kept file has the recorded SHA-256 and reads back.
func (s *Setup) skinsRecorded(copy, key string, b *skinBuild) bool {
	e, ok := s.cacheGet(s.cacheName("skins", copy), key)
	if !ok || !isSum(e.Out) {
		return false
	}
	for _, rel := range append([]string{"game/Data/" + gamecontent.AssetDataSnap}, e.Reads...) {
		if !s.inputOK(copy, rel) {
			return false
		}
	}
	raw, err := os.ReadFile(s.skinsFile(copy, key))
	if err != nil || digest(raw) != e.Out {
		return false
	}
	kept, err := decodeSkinsKept(raw)
	if err != nil {
		return false
	}
	b.built, b.set, b.left, b.skipped, b.kept = &kept.Products, kept.Set, kept.Left, kept.Skipped, true
	return true
}

// recordSkins keeps a build's result under key, unless a package folder changed during the build (sums: skinsKey's)
// or the result doesn't read back as it was written. The kept files of results that fall out of the record go.
func (s *Setup) recordSkins(copy, key string, sums map[string]string, reads []string, kept skinsKept) {
	for d, before := range sums {
		if now, err := hashDir(d); err != nil || now != before {
			return
		}
	}
	raw, err := encodeSkinsKept(kept)
	if err != nil {
		return
	}
	if back, err := decodeSkinsKept(raw); err != nil || !reflect.DeepEqual(back, kept) {
		return
	}
	path := s.skinsFile(copy, key)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	tmp := path + ".partial"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		os.Remove(tmp)
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return
	}
	name := s.cacheName("skins", copy)
	s.cachePut(name, cacheEntry{Key: key, Out: digest(raw), Reads: reads})
	// the kept files the record no longer names go (results that fell out of it, a record that was lost)
	named := map[string]bool{}
	for _, e := range s.cache.entries[name] {
		if isSum(e.Key) {
			named[strings.ToLower(s.skinsFile(copy, e.Key))] = true
		}
	}
	all, _ := filepath.Glob(strings.TrimSuffix(s.skinsFile(copy, strings.Repeat("0", 16)), strings.Repeat("0", 16)+".bin") + "*.bin")
	for _, f := range all {
		if !named[strings.ToLower(f)] {
			os.Remove(f)
		}
	}
}
