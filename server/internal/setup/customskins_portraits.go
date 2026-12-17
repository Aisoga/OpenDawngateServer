package setup

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/botprofiles"
	"dawngate/server/internal/setup/exepatch"
	"dawngate/server/internal/setup/skins"
	"dawngate/server/internal/setup/snap"
)

// PortraitCache is the client's baked Collection pictures in its Documents folder (Documents\Dawngate<X>).
const PortraitCache = "portraits.snap"

// documentsFolder is the user's Documents folder, the one the game asks for (SHGetFolderPathW CSIDL_PERSONAL);
// tests replace it.
var documentsFolder = userDocuments

// stepSkinsPortraits (COLLSKIN) makes a player copy's client bake its Collection pictures anew when
// they lack a custom skin. A shaper's or skin's Collection card shows no picture file of the skin's but the client's own
// render, baked once into <Documents>\Dawngate<X>\portraits.snap (BakePortrait_Construct 0x0040B3F0: one picture per
// collection item of type shaper skin and ward, "portraits/<Noun>.tga"; read as "userdata/portraits/%s.tga" by
// 0x0087BD80, an empty card when the cache has none). The client bakes only when the cache is missing or from another
// build, so a cache baked before the custom skins were installed keeps their cards empty for good. With Skins the step
// removes a cache that lacks a custom skin's picture or is older than the copy's bot profiles' archive (which carries
// the skins' models: a picture of an older look); the game bakes a new one at its next start (about 25 s in the
// background of the front end). Without Skins it leaves the cache alone (a picture of a removed skin is never asked
// for). The Documents folder's name is the copy's exe's (the client patch's data suffix: Documents\Dawngate<X>).
// SKINDIST2: whenever the set differs from the copy's record (stepSkinsSet: a skin added, removed or of another
// version, also down to none), the cache is removed as well, so the Collection never shows a picture of another set.
func (s *Setup) stepSkinsPortraits(step, copy string) bool {
	sb := s.customSkins(copy)
	if sb.err != nil {
		return s.report(Failed, step, sb.err.Error())
	}
	list := sb.built.Names
	changed := sb.changed()
	if len(list) == 0 && !changed {
		return s.report(OK, step, "nothing to do (no custom skins)")
	}
	exe := filepath.Join(copy, "game", "Dawngate.exe")
	b, err := os.ReadFile(exe)
	if err != nil {
		return s.report(Failed, step, err.Error())
	}
	d, err := exepatch.Describe(b)
	if err != nil || d["documents"] == "" || strings.ContainsAny(d["documents"], `/\:.`) {
		return s.report(Failed, step, fmt.Sprintf("%s: no Documents folder name (%v)", s.show(exe), err))
	}
	docs, err := documentsFolder()
	if err != nil {
		return s.report(OK, step, fmt.Sprintf("no Documents folder (%v): the client bakes its pictures itself", err))
	}
	cache := filepath.Join(docs, d["documents"], PortraitCache)
	if changed {
		if _, err := os.Stat(cache); err != nil {
			return s.report(OK, step, cache+": none; the client bakes it at its next start")
		}
		why := fmt.Sprintf("the custom skins changed: %s, before %s", sb.set.Describe(), sb.old.Describe())
		if s.Check {
			return s.report(Stale, step, cache+": "+why)
		}
		if err := os.Remove(cache); err != nil {
			return s.report(Failed, step, fmt.Sprintf("%s: %v (is the game running?)", cache, err))
		}
		return s.report(Done, step, fmt.Sprintf("%s: removed (%s); the client bakes it anew at its next start", cache, why))
	}
	why := portraitCacheStale(cache, filepath.Join(copy, filepath.FromSlash(botprofiles.Rel)), list)
	if why == "" {
		return s.report(OK, step, fmt.Sprintf("%s: holds the %d custom skin(s)' pictures", cache, len(list)))
	}
	if why == "none" {
		return s.report(OK, step, cache+": none yet; the client bakes it with the custom skins at its next start")
	}
	if s.Check {
		return s.report(Stale, step, cache+": "+why)
	}
	if err := os.Remove(cache); err != nil {
		return s.report(Failed, step, fmt.Sprintf("%s: %v (is the game running?)", cache, err))
	}
	return s.report(Done, step, fmt.Sprintf("%s: removed (%s); the client bakes it anew at its next start", cache, why))
}

// portraitCacheStale says why the cache at path should be baked anew for the custom skins: "" current, "none" no
// cache, else the reason (a skin's picture missing, older than the archive at archive, unreadable).
func portraitCacheStale(path, archive string, list []string) string {
	fi, err := os.Stat(path)
	if err != nil {
		return "none"
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return fmt.Sprintf("unreadable (%v)", err)
	}
	a, err := snap.Parse(b)
	if err != nil {
		return fmt.Sprintf("not a portrait archive (%v)", err)
	}
	have := map[string]bool{}
	for _, e := range a.Entries {
		have[strings.ToLower(e.Name)] = true
	}
	var missing []string
	for _, name := range list {
		if !have[skins.PortraitName(content.CustomSkin{Name: name})] {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return "baked without " + strings.Join(missing, ", ")
	}
	if ai, err := os.Stat(archive); err == nil && fi.ModTime().Before(ai.ModTime()) {
		return "baked before " + filepath.Base(archive) + " was written (the skins' look may have changed)"
	}
	return ""
}
