package skinc

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/botprofiles"
	"dawngate/server/internal/setup/skins"
	"dawngate/server/internal/setup/skinset"
	"dawngate/server/internal/setup/snap"
)

// Skin is one package of a set as the compiler checked it.
type Skin struct {
	Package  *Package           `json:"-"`
	Name     string             `json:"name"`
	Shaper   string             `json:"shaper,omitempty"` // the shaper's key
	Skin     content.CustomSkin `json:"-"`
	Version  string             `json:"version,omitempty"` // the SHA-256 of its build alone; "" when not built
	Findings []Finding          `json:"findings"`
	// Skipped: valid but left out of the set (the five-skin limit)
	Skipped bool `json:"skipped,omitempty"`

	source botprofiles.CatalogSource // its build alone's catalog entries (checkSet's asset ids)
}

// OK says whether the skin is in the set's build: no error and not skipped.
func (s *Skin) OK() bool { return Errors(s.Findings) == 0 && !s.Skipped && s.Version != "" }

// Check loads every package; with the game (g not nil) it resolves each, builds it alone (its version) and checks
// the set: unique names, catalog ids and folders, then the five-skin limit (in the order of dirs: SetDirs' is by
// name, a server's custom_skins list gives its own, SKINDIST2). Without the game only the
// rules that need none run, and no skin is OK.
func Check(dirs []string, g *Game) []*Skin {
	var out []*Skin
	for _, d := range dirs {
		p, fs := Load(d)
		s := &Skin{Package: p, Name: p.Name, Findings: fs}
		out = append(out, s)
		if g == nil && Errors(fs) == 0 { // the packed textures' alpha (with the game: Resolve's, after their sizes)
			for _, f := range p.Drops {
				if isDelta(f) {
					s.Findings = append(s.Findings, checkDelta(p, f)...)
				}
			}
		}
		if g == nil || Errors(fs) > 0 {
			continue
		}
		cs, rfs := Resolve(p, g)
		s.Findings = append(s.Findings, rfs...)
		s.Skin = cs
		if sh, ok := g.shaperOfClass(cs.Shaper); ok {
			s.Shaper = sh.Key
		}
		if Errors(s.Findings) > 0 {
			continue
		}
		b, err := BuildSet(g, []content.CustomSkin{cs})
		if err != nil {
			s.Findings = append(s.Findings, Finding{Rule: RuleBuild, Severity: Error, Skin: p.Name, Message: err.Error()})
			continue
		}
		if fs := refsCheck(g, p.Name, b); len(fs) > 0 { // SKINFX: every texture and model a copy names resolves
			s.Findings = append(s.Findings, fs...)
			if Errors(fs) > 0 {
				continue
			}
		}
		// SKINFX: what the rule form's copies add; SKINSEC: format 1's too (its copies were bounded only by
		// 64 events x 32 effects, each distinct rate a copy of a whole tree: about 100 MB a skin)
		if p.Rules != nil || (p.Effects != nil && len(p.Effects.Events) > 0) {
			if fs := fxLimits(g, p.Name, b); len(fs) > 0 {
				s.Findings = append(s.Findings, fs...)
				continue
			}
		}
		s.Version = b.digest()
		s.source = botprofiles.CatalogSource{Name: "skin " + p.Name, Entries: b.Source.Entries}
	}
	checkSet(out, g)
	return out
}

// checkSet is the set's rules over the skins without errors: set.unique (names, catalog ids, folders and, MODFIX2-GO
// round 2, the asset ids of the catalog entries: none of the game's, of Game.Others' or of an earlier skin's), then
// limit.shaper.
func checkSet(set []*Skin, g *Game) {
	names, ids, folders := map[string]string{}, map[uint32]string{}, map[string]string{}
	var before []botprofiles.CatalogSource
	if g != nil {
		before = append(before, g.Others...)
	}
	for _, s := range set {
		if Errors(s.Findings) > 0 {
			continue
		}
		bad := func(format string, a ...any) {
			s.Findings = append(s.Findings, Finding{Rule: RuleSetUnique, Severity: Error, Skin: s.Name, Message: fmt.Sprintf(format, a...)})
		}
		low := strings.ToLower(s.Name)
		if o, ok := names[low]; ok {
			bad("the name is %s's too", o)
			continue
		}
		names[low] = s.Name
		if g == nil {
			continue
		}
		if o, ok := ids[s.Skin.CatalogID]; ok {
			bad("its catalog id %#08x is %s's too (rename one of them)", s.Skin.CatalogID, o)
			continue
		}
		ids[s.Skin.CatalogID] = s.Name
		if sh, ok := g.Shaper(s.Shaper); ok {
			f := sh.Key + "/" + Folder(s.Name, sh)
			if o, ok := folders[f]; ok {
				bad("its folder heroes/.../%s is %s's too", Folder(s.Name, sh), o)
				continue
			}
			folders[f] = s.Name
		}
		if s.Version == "" {
			continue
		}
		if cs := botprofiles.ClashesOf(botprofiles.ShippedIDs(), before, s.source); len(cs) > 0 {
			bad("%s (rename the skin)", cs[0])
			continue
		}
		before = append(before, s.source)
	}
	if g == nil {
		return
	}
	byShaper := map[string][]*Skin{}
	for _, s := range set {
		if Errors(s.Findings) == 0 && s.Version != "" {
			byShaper[s.Shaper] = append(byShaper[s.Shaper], s)
		}
	}
	for key, list := range byShaper {
		sh, _ := g.Shaper(key)
		for i, s := range list { // in the set's order (dirs)
			if i >= sh.Room() {
				s.Skipped = true
				s.Findings = append(s.Findings, Finding{Rule: RuleShaperLimit, Severity: Skipped, Skin: s.Name, Message: fmt.Sprintf(
					"%s shows at most %d skins and has %d of its own: %d custom skin(s) fit, this is number %d in the set's order",
					sh.Title, skins.MaxShaperSkins, sh.Shipped, sh.Room(), i+1)})
			}
		}
	}
}

func (g *Game) shaperOfClass(class string) (Shaper, bool) {
	for _, s := range g.Shapers {
		if strings.EqualFold(s.Class, class) {
			return s, true
		}
	}
	return Shaper{}, false
}

// Built is a set's build: the catalog source (the files and entries that go into the copy's merged catalog,
// zz_BotProfiles.snap), the string table package (game\Data\Locale\en-us\DG_CustomSkins.package) and the effect
// package (game\Data\DG_CustomSkinsEffects.package; nil when no skin has effects of its own).
type Built struct {
	Source  botprofiles.CatalogSource
	Locale  []byte
	Effects []byte
	Skins   []content.CustomSkin

	// Fallback (SKINFALL) is the set's fallback table, a skin's in the set's order: every asset its build adds that a
	// match can name and the shipped twin, checked complete against Source's files (skins.Build); the versions empty
	// (the setup's record has them). Not part of a skin's version: it follows from the same build.
	Fallback []skinset.FallbackSkin
}

// BuildSet builds skins together from the game.
func BuildSet(g *Game, list []content.CustomSkin) (*Built, error) {
	src, table, err := skins.Build(g.AssetData, list, g.Archive)
	if err != nil {
		return nil, err
	}
	if err := checkBuiltNames(src.Files); err != nil {
		return nil, err
	}
	b := &Built{Source: src, Locale: skins.LocalePackage(list), Skins: list, Fallback: table}
	if skins.EffectCount(list) > 0 { // SKINPKG2: effects.json, made from the game's own effect package
		eff, err := g.Archive(path.Base(skins.EffectsSource))
		if err != nil {
			return nil, err
		}
		if b.Effects, err = skins.EffectsPackage(eff, list); err != nil {
			return nil, err
		}
	}
	return b, nil
}

// OKSkins are the custom skins of the set's OK skins.
func OKSkins(set []*Skin) []content.CustomSkin {
	var out []content.CustomSkin
	for _, s := range set {
		if s.OK() {
			out = append(out, s.Skin)
		}
	}
	return out
}

// SkinVersion is a skin's version: the SHA-256 over what its build alone writes (every file by name, its catalog
// entries, its string table), so a server and a client can compare one skin.
func SkinVersion(g *Game, s content.CustomSkin) (string, error) {
	b, err := BuildSet(g, []content.CustomSkin{s})
	if err != nil {
		return "", err
	}
	return b.digest(), nil
}

func (b *Built) digest() string {
	h := sha256.New()
	files := append([]skinsFile(nil), filesOf(b)...)
	sort.Slice(files, func(i, j int) bool { return files[i].name < files[j].name })
	var n [8]byte
	for _, f := range files {
		h.Write([]byte("file\x00" + f.name + "\x00"))
		binary.LittleEndian.PutUint64(n[:], uint64(len(f.data)))
		h.Write(n[:])
		h.Write(f.data)
	}
	for _, e := range b.Source.Entries {
		j, _ := json.Marshal(e)
		h.Write([]byte("entry\x00"))
		h.Write(j)
	}
	h.Write([]byte("locale\x00"))
	h.Write(b.Locale)
	if b.Effects != nil { // SKINPKG2 (a skin without effects keeps SKINPKG1's version)
		h.Write([]byte("effects\x00"))
		h.Write(b.Effects)
	}
	return hex.EncodeToString(h.Sum(nil))
}

type skinsFile struct {
	name string
	data []byte
}

// builtNameRE is an archive entry's name the build may write: the characters of the game's own paths.
var builtNameRE = regexp.MustCompile(`\A[A-Za-z0-9_][A-Za-z0-9_./-]*\z`)

// checkBuiltNames is the rule every file the build writes keeps (SKINSEC): a relative path of the game's characters
// (no "..", "." or empty part, no NUL, no backslash), at most 255 bytes, each name once in any case. A name comes
// from the skin's name and from parts.json's mesh (the atlas textures <mesh>_D.dds): before the mesh's own rule a
// mesh "Shadow_Assassin" wrote a second copy of the body's texture, which the setup's archive refuses (every skin of
// the set, and the step's other archives with it, at every start), and "../../x" wrote outside skinc build's folder.
func checkBuiltNames(files []snap.File) error {
	seen := map[string]bool{}
	for _, f := range files {
		ok := len(f.Name) <= 255 && builtNameRE.MatchString(f.Name)
		for _, part := range strings.Split(f.Name, "/") {
			ok = ok && part != "" && part != "." && part != ".."
		}
		if !ok {
			return fmt.Errorf("skinc: the build would write a file named %.80q", f.Name)
		}
		if seen[strings.ToLower(f.Name)] {
			return fmt.Errorf("skinc: the build would write %s twice", f.Name)
		}
		seen[strings.ToLower(f.Name)] = true
	}
	return nil
}

func filesOf(b *Built) []skinsFile {
	var out []skinsFile
	for _, f := range b.Source.Files {
		out = append(out, skinsFile{f.Name, f.Data})
	}
	return out
}

// Write puts a build into an empty or new folder: files/<path> for each file, DG_CustomSkins.package,
// DG_CustomSkinsEffects.package (when the set has effects), catalog.json
// (the entries) and skins.json (each skin's name, catalog id and version).
func (b *Built) Write(dir string, versions map[string]string) error {
	if ents, err := os.ReadDir(dir); err == nil && len(ents) > 0 {
		return fmt.Errorf("skinc: %s isn't empty", dir)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := checkBuiltNames(b.Source.Files); err != nil {
		return err
	}
	for _, f := range b.Source.Files {
		if !filepath.IsLocal(filepath.FromSlash(f.Name)) {
			return fmt.Errorf("skinc: %q leaves the build's folder", f.Name)
		}
		p := filepath.Join(dir, "files", filepath.FromSlash(f.Name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, f.Data, 0o644); err != nil {
			return err
		}
	}
	if err := os.WriteFile(filepath.Join(dir, skins.LocaleFile), b.Locale, 0o644); err != nil {
		return err
	}
	if b.Effects != nil {
		if err := os.WriteFile(filepath.Join(dir, skins.EffectsFile), b.Effects, 0o644); err != nil {
			return err
		}
	}
	cat, _ := json.MarshalIndent(b.Source.Entries, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "catalog.json"), append(cat, '\n'), 0o644); err != nil {
		return err
	}
	type row struct {
		Name      string `json:"name"`
		CatalogID uint32 `json:"catalogID"`
		Version   string `json:"version"`
	}
	var rows []row
	for _, s := range b.Skins {
		rows = append(rows, row{s.Name, s.CatalogID, versions[s.Name]})
	}
	j, _ := json.MarshalIndent(rows, "", "  ")
	return os.WriteFile(filepath.Join(dir, "skins.json"), append(j, '\n'), 0o644)
}
