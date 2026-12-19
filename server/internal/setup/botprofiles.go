package setup

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"dawngate/server/internal/setup/botprofiles"
	"dawngate/server/internal/setup/modc"
)

// botProfilesBuild makes the archive; the build record's tests count its calls.
var botProfilesBuild = botprofiles.Build

// stepBotProfiles installs a copy's added archive game\Data\zz_BotProfiles.snap (setup_all.py's step_bot_profiles with
// re/scripts/bot_profiles.py): the project's own bot profiles (a Warden with the Predator role), made from the copy's
// own AssetData.snap, which must be the build's. Current means byte for byte what botprofiles makes now, so a copy set
// up before a profile was added gets the new archive. Every client and match-host copy: the host gives its bots these
// profiles, and each client reads a bot's role from the profile its player update names. The archive also lists and
// carries the match rules' ClientFeedbackDefs (botprofiles.RulesFeedback): the host finds them by name, and the
// client shows their texts (the locale patch's LabsAlerts lines). And it carries the Locus's two impact defs changed to
// play a sound of their own (botprofiles.LocusZapSound: the Guardian's laser blast hit instead of Salous's ultimate's).
func (s *Setup) stepBotProfiles(step, copy string) bool {
	src := filepath.Join(copy, filepath.FromSlash(botprofiles.Source))
	added := filepath.Join(copy, filepath.FromSlash(botprofiles.Rel))
	data, err := os.ReadFile(src)
	if err != nil {
		if s.Check {
			return s.report(Missing, step, fmt.Sprintf("%s (the copy is incomplete)", s.show(src)))
		}
		return s.report(Failed, step, err.Error())
	}
	if h := sha256.Sum256(data); hex.EncodeToString(h[:]) != s.untouched(botprofiles.Source) {
		return s.report(Failed, step, fmt.Sprintf("%s is not the untouched build-854 file (docs/file_manifest.csv); "+
			"delete %s and start again (it is extracted anew)", s.show(src), copy))
	}
	shared, err := s.sharedSources(copy, data)
	if err != nil {
		return s.report(Failed, step, err.Error())
	}
	maps, rules, sb := shared.maps, shared.rules, shared.skins
	srcs := append([]botprofiles.CatalogSource(nil), shared.srcs...)
	var mb *modsBuild
	if s.Mods != "" { // MOD2: the mods' variant records (setup/modc, mods.go)
		// MODFIX2 R4: when the mods' build failed as a whole, the archive is built without them (classic, the maps,
		// the skins and the bot profiles keep working); stepModsSet reports the failure
		if mb = s.customMods(copy); mb.err == nil {
			srcs = append(srcs, mb.sources()...)
		}
	}
	lineOf := func(sum string) string {
		line := fmt.Sprintf("%s: %d bot profile(s), %d match rules text(s), the Locus zap's sound (%s)", s.show(added),
			len(botprofiles.Profiles), len(rules.Entries), sum[:16])
		if len(maps) > 0 {
			line = fmt.Sprintf("%s: %d bot profile(s), %d match rules text(s), the Locus zap's sound and the catalog entries of %d map(s) (%s)",
				s.show(added), len(botprofiles.Profiles), len(rules.Entries), len(maps), sum[:16])
		}
		if sb != nil {
			line += fmt.Sprintf(", with %d custom skin(s)%s", len(sb.built.Names), sb.note())
		}
		switch {
		case mb != nil && mb.failed() != "":
			line += ", without mods (they could not be built)"
		case mb != nil:
			line += fmt.Sprintf(", with %d mod(s)", len(mb.built))
		}
		return line
	}
	// the build record (buildcache.go): the archive is made from AssetData.snap (the build's, checked above) and the
	// sources alone, so one built from the same before that is still in the copy isn't built again
	name, key := s.cacheName("bot profiles", added), ""
	if s.cacheOn() {
		key = newKey("bot profiles", buildID(), s.untouched(botprofiles.Source), hashSources(srcs)).sum()
		if e, ok := s.cacheGet(name, key); ok && isSum(e.Out) {
			if sum, err := fileSum(added); err == nil && sum == e.Out {
				return s.report(OK, step, lineOf(sum))
			}
		}
	}
	want, err := botProfilesBuild(data, srcs...)
	if err != nil && mb != nil && mb.err == nil && len(mb.built) > 0 {
		// MODFIX2 R4, the last line of defence: the archive refuses the mods' records (a clash the mods' build didn't
		// find): every mod is left out and the archive is built without them; the mods' files and manifest follow
		why := "the mods could not be built into the game: " + err.Error()
		for _, m := range mb.built {
			s.report(Skipped, strings.TrimSuffix(step, " bots")+" mods", m.ID+": "+why)
		}
		mb.leaveAllOut(why)
		if !s.Check { // MODFIX2-GO round 2 (F2): the copy claims no mod from here on (stepModsFiles takes their files)
			modc.RemoveManifest(copy)
		}
		return s.stepBotProfiles(step, copy)
	}
	if err != nil {
		return s.report(Failed, step, err.Error())
	}
	h := sha256.Sum256(want)
	line := lineOf(hex.EncodeToString(h[:]))
	have, err := os.ReadFile(added)
	if err == nil && bytes.Equal(have, want) {
		if key != "" {
			s.cachePut(name, cacheEntry{Key: key, Out: hex.EncodeToString(h[:])})
		}
		return s.report(OK, step, line)
	}
	why := "older profiles"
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
	tmp := added + ".partial"
	err = os.WriteFile(tmp, want, 0o644)
	if err == nil {
		err = os.Rename(tmp, added)
	}
	if err != nil {
		os.Remove(tmp)
		return s.report(Failed, step, fmt.Sprintf("%s: %v (is the game running from this copy?)", s.show(added), err))
	}
	if key != "" {
		s.cachePut(name, cacheEntry{Key: key, Out: hex.EncodeToString(h[:])})
	}
	return s.report(Done, step, fmt.Sprintf("%s (was: %s)", line, why))
}

// sharedParts are a copy's shared archive's catalog sources besides the mods (the bot profiles come with
// botprofiles.Build): the folder maps' entries, the match rules' texts, the Locus zap and the custom skins.
type sharedParts struct {
	maps  []botprofiles.CatalogSource
	rules botprofiles.CatalogSource
	skins *skinBuild // nil without Setup.Skins
	srcs  []botprofiles.CatalogSource
}

// sharedSources are the sources stepBotProfiles merges besides the mods; the mods' build compares its asset ids with
// the same list (modc.Game.Others, MODFIX2 R1: modGame), so the two can't differ. err is the copy's or the skins'.
func (s *Setup) sharedSources(copy string, assetData []byte) (sharedParts, error) {
	var p sharedParts
	p.maps = s.mapCatalogs()
	var err error
	if p.rules, err = botprofiles.RulesFeedback(); err != nil {
		return p, err
	}
	zap, err := botprofiles.LocusZapSound(assetData)
	if err != nil {
		return p, err
	}
	p.srcs = append(append([]botprofiles.CatalogSource(nil), p.maps...), p.rules, zap)
	if s.Skins != "" { // the custom skins' assets, art and skinned events (setup/skinc, setup/skins)
		if p.skins = s.customSkins(copy); p.skins.err != nil {
			return p, p.skins.err
		}
		if len(p.skins.built.Names) > 0 {
			p.srcs = append(p.srcs, p.skins.built.Source)
		}
	}
	return p, nil
}
