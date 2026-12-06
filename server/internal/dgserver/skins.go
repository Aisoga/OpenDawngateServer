package dgserver

import (
	"fmt"
	"path/filepath"
	"strings"

	"dawngate/server/internal/content"
	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/setup/skinc"
	"dawngate/server/internal/setup/skinset"
)

// serverSkins are the skins of a folder of skin packages the server offers (skinc.ServerSkins: the rules that need
// no game, the shaper from the content); a package that fails a rule is an error, one past the five-skin limit is
// left out (its name in the second list). SKINDIST2: when the match-host copy (gmsDir, --gms-dir) has the setup's
// record of its skins (skinset.RecordRel), only the recorded skins are offered, in the record's order (the setup left
// out a package that failed a rule or its build, or that custom_skins doesn't name, and the record is the five-skin
// cap's order): a skin the host copy doesn't hold is never offered. Without a record (a copy set up before the record
// existed, no host copy here) every package of the folder is, as before. note is the start-up line's part.
func serverSkins(dir, gmsDir string, c *content.Content) ([]content.CustomSkin, []string, string, error) {
	dirs, err := skinc.SetDirs(dir)
	if err != nil {
		return nil, nil, "", fmt.Errorf("--skins: %w", err)
	}
	rec, ok, why, err := hostSkins(gmsDir)
	if err != nil {
		return nil, nil, "", fmt.Errorf("--skins: the host copy's record of its skins: %w", err)
	}
	note := "every package of " + dir + " (" + why + ")"
	if ok {
		byName := map[string]string{}
		for _, d := range dirs {
			byName[strings.ToLower(filepath.Base(d))] = d
		}
		var pick []string
		var gone []string
		for _, k := range rec.Skins {
			if d, ok := byName[k.Name]; ok {
				pick = append(pick, d)
			} else {
				gone = append(gone, k.Name)
			}
		}
		dirs = pick
		note = fmt.Sprintf("the host copy's skins: %s", rec.Describe())
		if len(gone) > 0 {
			note += fmt.Sprintf("; not offered (no package in %s now): %s", dir, strings.Join(gone, ", "))
		}
	}
	list, set := skinc.ServerSkins(dirs, c)
	var bad, skipped []string
	for _, s := range set {
		for _, f := range s.Findings {
			switch f.Severity {
			case skinc.Error:
				bad = append(bad, f.String())
			case skinc.Skipped:
				skipped = append(skipped, s.Name)
			}
		}
	}
	if len(bad) > 0 {
		return nil, nil, "", fmt.Errorf("--skins %s: %s", dir, strings.Join(bad, "; "))
	}
	return list, skipped, note, nil
}

// hostSkins reads the match-host copy's record of its skins (gmsDir: --gms-dir, the copy's folder or its game
// folder). ok false with why: no host copy, or no record in it.
func hostSkins(gmsDir string) (rec skinset.Set, ok bool, why string, err error) {
	if gmsDir == "" {
		return rec, false, "no host copy (--gms-dir) to read its record from", nil
	}
	exe, err := gmshost.ResolveExe(gmsDir)
	if err != nil {
		return rec, false, fmt.Sprintf("the host copy: %v", err), nil
	}
	rec, ok, err = skinset.ReadGame(filepath.Dir(exe))
	if err != nil || !ok {
		return rec, false, "the host copy " + gmsDir + " has no record of its skins: set up before it existed", err
	}
	return rec, true, "", nil
}
