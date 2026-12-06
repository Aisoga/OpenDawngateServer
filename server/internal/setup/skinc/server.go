package skinc

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/skins"
)

// SetDirs are the packages of a skins folder: its sub-folders whose names don't start with a dot, by name (files
// beside them, such as the README, are no packages).
func SetDirs(dir string) ([]string, error) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range ents {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = filepath.Join(dir, n)
	}
	return out, nil
}

// ServerSkins is a set as the server offers it (dgserver --skins): what the server needs of a skin (its name,
// shaper, catalog id and title) without the game files. Each package is loaded and checked by the rules that need no
// game; its shaper is the content's shaper whose display name's letters and digits ("kindra") or PlayerClass without
// "PC_" ("shadowassassin"), in lower case, are the name's prefix or skin.json's shaper [the second equals the
// compiler's key, the default skinName's, for Kindra; assumed for the others: a shaper it doesn't find is refused,
// never guessed]; the title without skin.json's is the compiler's default. The set's rules: names and catalog ids
// unique, and the five-skin limit in the order of dirs as the setup applies it (the shaper's shipped skins: its skin items and
// the default). The returned list holds the skins to offer; every package's findings are in the second.
func ServerSkins(dirs []string, c *content.Content) ([]content.CustomSkin, []*Skin) {
	var set []*Skin
	for _, d := range dirs {
		p, fs := Load(d)
		s := &Skin{Package: p, Name: p.Name, Findings: fs}
		set = append(set, s)
		if Errors(fs) > 0 {
			continue
		}
		sh, ok := contentShaper(c, p)
		if !ok {
			s.Findings = append(s.Findings, Finding{Rule: RuleNameShaper, Severity: Error, Skin: p.Name,
				Message: "no shaper of the server's content has this prefix (or skin.json's shaper)"})
			continue
		}
		s.Shaper = sh.Name
		title := p.Spec.Title
		if title == "" {
			title = sh.Title + " (" + p.Name + ")"
		}
		s.Skin = content.CustomSkin{Name: p.Name, Shaper: sh.Name, CatalogID: content.SkinCatalogID(p.Name), Title: title,
			Short: p.Spec.Short, About: p.Spec.About}
	}
	names, ids := map[string]string{}, map[uint32]string{}
	byShaper := map[string][]*Skin{}
	for _, s := range set {
		if Errors(s.Findings) > 0 {
			continue
		}
		bad := func(format string, a ...any) {
			s.Findings = append(s.Findings, Finding{Rule: RuleSetUnique, Severity: Error, Skin: s.Name, Message: fmt.Sprintf(format, a...)})
		}
		if o, ok := names[s.Name]; ok {
			bad("the name is %s's too", o)
			continue
		}
		names[s.Name] = s.Name
		if o, ok := ids[s.Skin.CatalogID]; ok {
			bad("its catalog id %#08x is %s's too (rename one of them)", s.Skin.CatalogID, o)
			continue
		}
		ids[s.Skin.CatalogID] = s.Name
		byShaper[s.Shaper] = append(byShaper[s.Shaper], s)
	}
	for class, list := range byShaper {
		shipped := 1 // the default skin
		for _, it := range c.Items {
			if it.ItemType == content.ItemShaperSkin && it.Shaper == class {
				shipped++
			}
		}
		room := max(0, skins.MaxShaperSkins-shipped)
		for i, s := range list[min(room, len(list)):] { // in the order of dirs
			s.Skipped = true
			s.Findings = append(s.Findings, Finding{Rule: RuleShaperLimit, Severity: Skipped, Skin: s.Name, Message: fmt.Sprintf(
				"%s shows at most %d skins and has %d of its own: this is custom skin number %d in the set's order", class,
				skins.MaxShaperSkins, shipped, room+i+1)})
		}
	}
	var out []content.CustomSkin
	for _, s := range set {
		if Errors(s.Findings) == 0 && !s.Skipped {
			out = append(out, s.Skin)
		}
	}
	return out, set
}

// contentShaper is the content's shaper a package names (skin.json's shaper, else the name's prefix).
// heroKey is the hero folder of a hero path in lower case ("shadowassassin" of "Heroes/ShadowAssassin/default/..."),
// "" for another path.
func heroKey(p string) string {
	parts := strings.Split(skins.SlashPath(p), "/")
	if len(parts) < 3 || !strings.EqualFold(parts[0], "heroes") {
		return ""
	}
	return strings.ToLower(parts[1])
}

func contentShaper(c *content.Content, p *Package) (content.Shaper, bool) {
	best, n := content.Shaper{}, 0
	for _, sh := range c.Shapers {
		if sh.TestingOnly { // the compiler refuses them (and Sloth's card is the Warden's: heroKey would take warden_)
			continue
		}
		// the display name, the class without PC_ and the hero folder of its card (Heroes/<hero>/...: the compiler's
		// key, the default skinName without _default, for every shaper of build 854; SKINPKG3,
		// TestServerShaperMatchGame)
		for _, k := range []string{displayKey(sh.Title), strings.ToLower(strings.TrimPrefix(sh.Name, "PC_")), heroKey(sh.Card)} {
			if k == "" {
				continue
			}
			if p.Spec.Shaper != "" {
				if strings.EqualFold(p.Spec.Shaper, k) {
					return sh, true
				}
				continue
			}
			if len(k) > n && strings.HasPrefix(p.Name, k+"_") {
				best, n = sh, len(k)
			}
		}
	}
	return best, n > 0
}
