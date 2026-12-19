package setup

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/botprofiles"
	"dawngate/server/internal/setup/skinc"
	"dawngate/server/internal/setup/skins"
	"dawngate/server/internal/setup/skinset"
)

// skinBuild is the custom skins' build for one copy: the packages of the setup's set (Setup.SkinSet, else every
// package of Setup.Skins by name) checked by skinc against the copy's own files and built as a set (the catalog
// source, the string tables, the effects), the skins left out on the way, or the error that stops it (the copy's game
// files, never a package's). The copy's record of its skins before this setup comes with it (stepSkinsSet).
type skinBuild struct {
	built   *skinProducts
	set     skinset.Set    // the built skins with their versions, in the set's order (the copy's new record)
	left    []skinset.Left // left out: the selection's, a package's rule or build, the five-skin limit, a version
	skipped []string       // left out by the five-skin limit (the bots line's note)
	err     error
	old     skinset.Set // the copy's record before this setup (stepSkinsSet)
	hadOld  bool
	begun   bool
	kept    bool // taken from the build record instead of built (buildcache.go)
	mark    int  // the setup's line count when stepSkinsSet ran: a FAILED line after it keeps the record out
}

// note is the build's addition to a step's line: the skins left out.
func (b *skinBuild) note() string {
	if len(b.skipped) == 0 {
		return ""
	}
	return fmt.Sprintf(" (left out by the five-skin limit: %s)", strings.Join(b.skipped, ", "))
}

// changed says whether the set differs from the copy's record before this setup (false without a record: the copy
// holds no skin a setup recorded, and the steps' own checks decide).
func (b *skinBuild) changed() bool { return b.hadOld && !b.old.Equal(b.set) }

// customSkins checks and builds the setup's skin packages for a copy, once per copy (without Skins: no skins): the
// game files the compiler reads are the copy's own and must be the build's (docs/file_manifest.csv's SHA-256:
// AssetData.snap and every archive the build reads, such as the hero archive, textures.snap and Effects.package). A
// package that fails a rule or its build, one past the five-skin limit (in the set's order) and a delivered one whose
// build doesn't give the server's version are left out (b.left: the SKIPPED lines); if the set's build as a whole
// fails, every skin is left out, so the copy holds none rather than a part.
func (s *Setup) customSkins(copy string) *skinBuild {
	if b, ok := s.skinBuilds[copy]; ok {
		return b
	}
	b := &skinBuild{}
	if s.skinBuilds == nil {
		s.skinBuilds = map[string]*skinBuild{}
	}
	s.skinBuilds[copy] = b
	if s.Skins == "" {
		b.built = &skinProducts{}
		return b
	}
	sel, err := s.skinSelection()
	if err != nil {
		b.err = err
		return b
	}
	// the build record (skinscache.go): a set built from the same before is taken from its kept result
	key, sums := s.skinsKey(copy, sel)
	if key != "" && s.skinsRecorded(copy, key, b) {
		return b
	}
	if len(sel.Dirs) > 0 && !s.Check { // seconds a skin: say what the wait is for
		s.say("building %d custom skin(s) ...", len(sel.Dirs))
	}
	built, reads, err := s.buildSkins(copy, sel, b)
	if err != nil {
		b.err = err
		return b
	}
	kept := skinsKept{Products: productsOf(built), Set: b.set, Left: b.left, Skipped: b.skipped}
	kept.normalize()
	b.built, b.set, b.left, b.skipped = &kept.Products, kept.Set, kept.Left, kept.Skipped
	if key != "" {
		s.recordSkins(copy, key, sums, reads, kept)
	}
	return b
}

// skinOthers are the catalog sources a custom skin's asset ids must not take (MODFIX2-GO round 2): the release's own
// entries (botprofiles.FixedSources) and the installed folder maps' (id-checked by mapsRead before).
func (s *Setup) skinOthers() []botprofiles.CatalogSource {
	fixed, _ := botprofiles.FixedSources()
	return append(fixed, s.mapCatalogs()...)
}

// skinSelection is the set's packages: Setup.SkinSet, else every package of Setup.Skins by name (the developers'
// mapsetup --skins).
func (s *Setup) skinSelection() (skinset.Selection, error) {
	if s.SkinSet != nil {
		return *s.SkinSet, nil
	}
	dirs, err := skinc.SetDirs(s.Skins)
	if err != nil {
		return skinset.Selection{}, fmt.Errorf("the skins folder: %w", err)
	}
	return skinset.Selection{Dir: s.Skins, Dirs: dirs}, nil
}

// buildSkins builds the selection sel for a copy into b (its set, the skins left out); reads are the copy's files the
// build read besides AssetData.snap, each checked against the manifest (game/Data/<name>).
func (s *Setup) buildSkins(copy string, sel skinset.Selection, b *skinBuild) (built *skinc.Built, reads []string, err error) {
	b.left = append(b.left, sel.Left...)
	b.set.Server = sel.Server
	if len(sel.Dirs) == 0 {
		return &skinc.Built{}, nil, nil
	}
	g, err := skinc.OpenGame(filepath.Join(copy, "game", "Data"))
	if err != nil {
		return nil, nil, err
	}
	untouched := func(rel string, data []byte) error {
		if h := sha256.Sum256(data); hex.EncodeToString(h[:]) != s.untouched(rel) {
			return fmt.Errorf("%s is not the untouched build-854 file (docs/file_manifest.csv); delete %s and start "+
				"again (it is extracted anew)", s.show(filepath.Join(copy, filepath.FromSlash(rel))), copy)
		}
		return nil
	}
	if err := untouched("game/Data/AssetData.snap", g.AssetData); err != nil {
		return nil, nil, err
	}
	g.Others = s.skinOthers() // MODFIX2-GO round 2: a skin's asset ids against the release's entries and the maps
	g.Verify = func(name string, data []byte) error {
		rel := "game/Data/" + name
		if err := untouched(rel, data); err != nil {
			return err
		}
		if !slices.Contains(reads, rel) {
			reads = append(reads, rel)
		}
		return nil
	}
	var list []skinc.Skin
	for _, sk := range skinc.Check(sel.Dirs, g) {
		why := ""
		for _, f := range sk.Findings {
			switch {
			case f.Severity == skinc.Error && why == "":
				why = "fails a rule: " + f.String() + " (skinc check --copy <copy> --set <folder>)"
			case f.Severity == skinc.Skipped && why == "":
				why = "left out by the five-skin limit: " + f.Message
				b.skipped = append(b.skipped, sk.Name)
			}
		}
		if want := sel.Want[sk.Name]; why == "" && sk.OK() && want != "" && sk.Version != want {
			why = fmt.Sprintf("its build gives version %s, the server's is %s (the game files or the compiler differ): "+
				"left out, as the server would refuse it", sk.Version[:16], want[:min(16, len(want))])
		}
		if why == "" && !sk.OK() {
			why = "not built"
		}
		if why != "" {
			b.left = append(b.left, skinset.Left{Name: sk.Name, Why: why})
			continue
		}
		list = append(list, *sk)
	}
	if len(list) == 0 {
		return &skinc.Built{}, reads, nil
	}
	defs := make([]content.CustomSkin, len(list))
	versions := make([]skinset.Skin, len(list))
	for i, sk := range list {
		defs[i] = sk.Skin
		versions[i] = skinset.Skin{Name: sk.Name, Version: sk.Version}
	}
	built, err = skinc.BuildSet(g, defs)
	if err != nil { // the set as a whole: none rather than a part
		for _, sk := range list {
			b.left = append(b.left, skinset.Left{Name: sk.Name, Why: "the set's build fails: " + err.Error()})
		}
		b.skipped = nil
		return &skinc.Built{}, reads, nil
	}
	b.set.Skins = versions
	return built, reads, nil
}

// stepSkinsSet starts a copy's custom skins (before its bot profiles' archive, which carries them): the set's build
// (customSkins), a SKIPPED line per skin left out, and, when the set differs from the copy's record, the record
// removed first, so a setup that stops before the last skin step leaves a copy that claims no skins
// (stepSkinsRecord writes it again at the end). A build that fails (the copy's game files) fails the step and removes
// the record too.
func (s *Setup) stepSkinsSet(where, copy string) bool {
	step := where + " skins"
	b := s.customSkins(copy)
	if !b.begun {
		b.begun = true
		old, had, err := skinset.ReadCopy(copy)
		if err != nil { // a broken record is no record (the setup writes it anew)
			had = false
			s.say("note: %v", err)
		}
		b.old, b.hadOld = old, had
	}
	b.mark = len(s.lines)
	if b.err != nil {
		if !s.Check {
			skinset.RemoveCopy(copy)
		}
		return s.report(Failed, step, b.err.Error())
	}
	for _, l := range b.left {
		name := l.Name
		if name == "" {
			name = "the skins folder"
		}
		s.report(Skipped, step, name+": "+l.Why)
	}
	line := fmt.Sprintf("%d custom skin(s): %s", len(b.set.Skins), b.set.Describe())
	if b.set.Server != "" {
		line += " (the set of " + b.set.Server + " and your own)"
	}
	if !b.changed() {
		return s.report(OK, step, line)
	}
	if s.Check {
		return s.report(Stale, step, fmt.Sprintf("%s; the copy holds %s", line, b.old.Describe()))
	}
	if err := skinset.RemoveCopy(copy); err != nil {
		return s.report(Failed, step, fmt.Sprintf("%s: %v (is the game running from this copy?)",
			s.show(skinset.RecordPath(copy)), err))
	}
	b.mark = len(s.lines)
	return s.report(Done, step, fmt.Sprintf("%s (was: %s; the copy's record removed until the new set is in)", line,
		b.old.Describe()))
}

// stepSkinsRecord ends a copy's custom skins: the copy's record of its skins (skinset.RecordRel: names and versions,
// in order; an empty set is a record too), written when every skin step since stepSkinsSet went through, so it names
// exactly what the copy holds. dgserver offers a host copy's recorded skins; the tunnel's hello names a player copy's
// (SKINGUARD).
func (s *Setup) stepSkinsRecord(where, copy string) bool {
	step := where + " skins record"
	b := s.customSkins(copy)
	if b.err != nil {
		return s.needs(step, "the custom skins' build")
	}
	if b.begun {
		for _, l := range s.lines[b.mark:] {
			if l.Status == Failed {
				return s.needs(step, l.Step)
			}
		}
	}
	path := skinset.RecordPath(copy)
	want := b.set.Text(skinset.RecordComment...)
	line := fmt.Sprintf("%s: %d custom skin(s)", s.show(path), len(b.set.Skins))
	have, err := os.ReadFile(path)
	if err == nil && bytes.Equal(have, want) {
		return s.report(OK, step, line)
	}
	if s.Check {
		if err != nil {
			return s.report(Missing, step, s.show(path))
		}
		return s.report(Stale, step, s.show(path)+": another set")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return s.report(Failed, step, err.Error())
	}
	if err := skinset.WriteCopy(copy, b.set); err != nil {
		return s.report(Failed, step, fmt.Sprintf("%s: %v (is the game running from this copy?)", s.show(path), err))
	}
	return s.report(Done, step, line)
}

// stepSkinsFallback writes a match-host copy's fallback table (SKINFALL, skinset.FallbackRel): per skin of the set
// every asset its build adds that a match can name, with the shipped twin a client that lacks the skin is shown (the
// build's table, checked complete against its files), bound to the record's versions. Written before the record
// (stepSkinsRecord, which a FAILED line here keeps away, so a copy never claims skins without their table) and
// removed with it (skinset.RemoveCopy); an empty set writes an empty table. dgserver reads it with the record.
func (s *Setup) stepSkinsFallback(where, copy string) bool {
	step := where + " skins fallback"
	b := s.customSkins(copy)
	if b.err != nil {
		return s.needs(step, "the custom skins' build")
	}
	if b.begun {
		for _, l := range s.lines[b.mark:] {
			if l.Status == Failed {
				return s.needs(step, l.Step)
			}
		}
	}
	var table skinset.Fallback
	for _, k := range b.set.Skins {
		var fb *skinset.FallbackSkin
		if b.built != nil {
			for i := range b.built.Fallback {
				if b.built.Fallback[i].Name == k.Name {
					fb = &b.built.Fallback[i]
				}
			}
		}
		if fb == nil {
			return s.report(Failed, step, "the build gave no fallback table for "+k.Name)
		}
		one := *fb
		one.Version = k.Version
		table.Skins = append(table.Skins, one)
	}
	if err := table.Check(); err != nil {
		return s.report(Failed, step, "the fallback table: "+err.Error())
	}
	path := skinset.FallbackPath(copy)
	want := table.Text(skinset.FallbackComment...)
	pairs := 0
	for _, k := range table.Skins {
		pairs += len(k.Pairs)
	}
	line := fmt.Sprintf("%s: %d pair(s) of %d custom skin(s)", s.show(path), pairs, len(table.Skins))
	have, err := os.ReadFile(path)
	if err == nil && bytes.Equal(have, want) {
		return s.report(OK, step, line)
	}
	if s.Check {
		if err != nil {
			return s.report(Missing, step, s.show(path))
		}
		return s.report(Stale, step, s.show(path)+": another table")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return s.report(Failed, step, err.Error())
	}
	if err := skinset.WriteFallback(copy, table); err != nil {
		return s.report(Failed, step, fmt.Sprintf("%s: %v (is the game running from this copy?)", s.show(path), err))
	}
	return s.report(Done, step, line)
}

// stepPlayerSkins are a player copy's custom skin steps after its bot profiles' archive: the string tables, the
// effects, the portrait cache and last the copy's record.
func (s *Setup) stepPlayerSkins(where, copy string) {
	s.stepSkinsLocale(where+" skins' names", copy)    // SKIN1: with skin packages written, else removed
	s.stepSkinsEffects(where+" skins' effects", copy) // SKIN2b/SKIN2c: the same for the skins' effects
	s.stepSkinsPortraits(where+" skins' cards", copy) // COLLSKIN: the client's baked Collection pictures anew
	s.stepSkinsRecord(where, copy)                    // SKINDIST2: what the copy holds, last
}

// InstalledSkins is the set this setup built into a copy (its record's content; empty without skins or before the
// copy's steps ran).
func (s *Setup) InstalledSkins(copy string) skinset.Set {
	if b, ok := s.skinBuilds[copy]; ok && b.err == nil {
		return b.set
	}
	return skinset.Set{}
}

// stepSkinsLocale installs a player copy's added string table package game\Data\Locale\en-us\DG_CustomSkins.package
// with the custom skins' names (setup/skins), when the setup has Skins; the collection lists a skin only when its
// table exists (Collection_GetAllAssetsOfType 0x0087B730). Without skins it removes the package again (our own file),
// so a copy set up anew without them has no trace of the skins' text; their assets leave with the bot profiles'
// archive, which stepBotProfiles writes without them.
func (s *Setup) stepSkinsLocale(step, copy string) bool {
	added := filepath.Join(copy, filepath.FromSlash(skins.LocaleRel))
	var want []byte
	n := 0
	if s.Skins != "" {
		sb := s.customSkins(copy)
		if sb.err != nil {
			return s.report(Failed, step, sb.err.Error())
		}
		if n = len(sb.built.Names); n > 0 {
			want = sb.built.Locale
		}
	}
	h := sha256.Sum256(want)
	line := fmt.Sprintf("%s: the string tables of %d custom skin(s) (%s)", s.show(added), n, hex.EncodeToString(h[:])[:16])
	return s.addedFile(step, added, want, line, "no custom skins")
}

// stepSkinsEffects installs a player copy's added effect package game\Data\DG_CustomSkinsEffects.package (setup/skins
// EffectsPackage: the shipped effect directories with the custom skins' effects appended: recoloured copies of the
// base skin's effects, fire copies of whole trees or aliases of donor effects), made from the copy's own
// Effects.package, when the setup has skins with effects; without them it removes the package again (our own file).
// The host draws no effects, so only player copies.
func (s *Setup) stepSkinsEffects(step, copy string) bool {
	added := filepath.Join(copy, filepath.FromSlash(skins.EffectsRel))
	var want []byte
	n := 0
	if s.Skins != "" {
		sb := s.customSkins(copy)
		if sb.err != nil {
			return s.report(Failed, step, sb.err.Error())
		}
		want, n = sb.built.Effects, sb.built.EffectCount
	}
	h := sha256.Sum256(want)
	line := fmt.Sprintf("%s: %d custom skin effect(s) (%s)", s.show(added), n, hex.EncodeToString(h[:])[:16])
	return s.addedFile(step, added, want, line, "no custom skin effects")
}

// addedFile makes an added file of ours hold want (nil: not there), reporting line (or none's reason).
func (s *Setup) addedFile(step, added string, want []byte, line, none string) bool {
	have, err := os.ReadFile(added)
	if want == nil {
		if err != nil {
			return s.report(OK, step, s.show(added)+": not there ("+none+")")
		}
		if s.Check {
			return s.report(Stale, step, s.show(added)+": there with "+none)
		}
		if err := os.Remove(added); err != nil {
			return s.report(Failed, step, fmt.Sprintf("%s: %v (is the game running from this copy?)", s.show(added), err))
		}
		return s.report(Done, step, s.show(added)+": removed ("+none+")")
	}
	if err == nil && bytes.Equal(have, want) {
		return s.report(OK, step, line)
	}
	why := "an older one"
	if err != nil {
		why = "not there"
	}
	if s.Check {
		st := Stale
		if err != nil {
			st = Missing
		}
		return s.report(st, step, s.show(added)+": "+why)
	}
	if err := os.MkdirAll(filepath.Dir(added), 0o755); err != nil {
		return s.report(Failed, step, err.Error())
	}
	tmp := added + ".partial"
	err = os.WriteFile(tmp, want, 0o644)
	if err == nil {
		err = os.Rename(tmp, added)
	}
	if err != nil {
		os.Remove(tmp)
		return s.report(Failed, step, fmt.Sprintf("%s: %v (is the game running from this copy?)", s.show(added), err))
	}
	return s.report(Done, step, fmt.Sprintf("%s (was: %s)", line, why))
}
