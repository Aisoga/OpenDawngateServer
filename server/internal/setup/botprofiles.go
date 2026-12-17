package setup

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"

	"dawngate/server/internal/setup/botprofiles"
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
	maps := s.mapCatalogs()
	rules, err := botprofiles.RulesFeedback()
	if err != nil {
		return s.report(Failed, step, err.Error())
	}
	zap, err := botprofiles.LocusZapSound(data)
	if err != nil {
		return s.report(Failed, step, err.Error())
	}
	srcs := append(maps, rules, zap)
	var sb *skinBuild
	if s.Skins != "" { // the custom skins' assets, art and skinned events (setup/skinc, setup/skins)
		if sb = s.customSkins(copy); sb.err != nil {
			return s.report(Failed, step, sb.err.Error())
		}
		if len(sb.built.Names) > 0 {
			srcs = append(srcs, sb.built.Source)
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
