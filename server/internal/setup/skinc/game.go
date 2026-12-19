package skinc

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/assetdata"
	"dawngate/server/internal/setup/botprofiles"
	"dawngate/server/internal/setup/dbpf"
	"dawngate/server/internal/setup/dds"
	"dawngate/server/internal/setup/gamecontent"
	"dawngate/server/internal/setup/skins"
	"dawngate/server/internal/setup/snap"
)

// Game is what the compiler reads of the player's own untouched game files: AssetData.snap (the base skins'
// assets, the shaper table, the shipped names), the English Locale.package (the shapers' names, the string tables)
// and the hero archives (the base models, textures and cards). Nothing of it is written or kept.
type Game struct {
	Data      string // the game\Data folder
	AssetData []byte
	Content   *content.Content
	Shapers   []Shaper
	// Verify, when set, checks every archive the build reads (its file name in Data and its bytes) before it is used:
	// the setup's check that a copy's files are the build's own (the manifest's SHA-256).
	Verify func(name string, data []byte) error
	// Others are the copy's other catalog sources a skin's entries must not share an asset id with (MODFIX2-GO round
	// 2: the setup's release entries and installed maps; nil: none besides the shipped catalog and the set's skins).
	Others []botprofiles.CatalogSource

	shipped  map[string]bool // shipped asset names (Noun, CollectionItem, ServerEventDef) and base skinNames, lower case
	loc      *assetdata.Locale
	archives map[string]string // an archive's name, lower case -> its file name in Data

	mu      sync.Mutex
	heroes  map[string][]byte // the hero archives read so far, by file name
	bases   map[string][]skins.BaseTexture
	folders map[string]map[string]bool // a shaper's hero folders (heroes/<hero>/<folder>) in its archive, lower case
	bodies  map[string]skins.Body
	// SKINFX: every archive's texture paths by key, and the shapers' effect inventories
	texPaths map[uint64]content.FxFile
	allNames map[string]bool // every archive's file names, lower case
	invs     map[string]*skins.FxInventory
	forms    map[string]partsForm
}

// partsForm is a shaper's body form for pieces (skins.PartsForm), read once.
type partsForm struct {
	form string
	err  error
}

// Shaper is one shaper as a skin's base: its default skin and what the compiler copies from it. Why says why the
// compiler refuses skins of it ("" when it doesn't).
type Shaper struct {
	Key   string `json:"key"`   // the default skinName without "_default", lower case ("shadowassassin")
	Name  string `json:"name"`  // the display name in lower case letters and digits ("kindra"); "" without one
	Title string `json:"title"` // the display name ("Kindra")
	// Alias is the PlayerClass without "PC_" in lower case when it is neither Key nor Name (Salous: "penitent", key
	// salousthepenitent): the server's content knows a shaper by its class (skinc.ServerSkins), so both sides take it.
	Alias       string     `json:"alias,omitempty"`
	Class       string     `json:"class"` // the PlayerClass ("PC_ShadowAssassin")
	Base        string     `json:"base"`  // the default skin Noun, without the class ("shadow_assassin")
	BaseSkin    string     `json:"baseSkin"`
	BaseItem    string     `json:"baseItem,omitempty"` // a shipped skin item whose layout a new item copies
	ModelPath   string     `json:"modelPath"`
	Card        string     `json:"card,omitempty"`    // the default skin's card (iconData.purchaseIcon)
	Archive     string     `json:"archive,omitempty"` // the hero archive with the base model ("ShadowAssassin.snap")
	Tint        [3]float32 `json:"tint"`
	Shipped     int        `json:"shipped"` // the shaper Noun's skins (the default's among them)
	TestingOnly bool       `json:"testingOnly,omitempty"`
	Why         string     `json:"refused,omitempty"`
	// Body and Nouns are filled by Game.Describe (skinc shapers): the model's body (skins.Body: SKINGEO's per-shaper
	// values; diffuse.png and specular.png name its maps) and the per-skin nouns a skin of the shaper gets a copy of
	// (their names for a skin "<skin>").
	Body  *skins.Body      `json:"body,omitempty"`
	Nouns []skins.SkinNoun `json:"nouns,omitempty"`
	// Parts is whether a skin of the shaper may hold parts/ (SKINGEO): its body's form (skins.FormHero32 ...), or
	// "refused: <why>" (rule parts.shaper). Filled by Describe.
	Parts string `json:"parts,omitempty"`
}

// Room is how many custom skins the shaper can take: the Collection shows skins.MaxShaperSkins skins a shaper.
func (s Shaper) Room() int { return max(0, skins.MaxShaperSkins-s.Shipped) }

// OpenGame reads a game folder (the Dawngate folder, its game folder or game\Data).
func OpenGame(dir string) (*Game, error) {
	data, err := gamecontent.DataDir(dir)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(data, gamecontent.AssetDataSnap))
	if err != nil {
		return nil, err
	}
	pkg, err := dbpf.Open(filepath.Join(data, gamecontent.LocalePackage))
	if err != nil {
		return nil, fmt.Errorf("skinc: %w", err)
	}
	loc, err := assetdata.LoadLocale(pkg)
	if err != nil {
		return nil, fmt.Errorf("skinc: %w", err)
	}
	ents, err := os.ReadDir(data)
	if err != nil {
		return nil, err
	}
	archives := map[string]string{}
	for _, e := range ents {
		if !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), ".snap") {
			archives[strings.ToLower(e.Name())] = e.Name()
		}
	}
	return newGame(data, raw, loc, archives)
}

func newGame(data string, raw []byte, loc *assetdata.Locale, archives map[string]string) (*Game, error) {
	a, err := snap.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("skinc: AssetData.snap: %w", err)
	}
	set, err := assetdata.FromSnap(a)
	if err != nil {
		return nil, fmt.Errorf("skinc: %w", err)
	}
	ts, err := assetdata.Embedded()
	if err != nil {
		return nil, err
	}
	c, err := content.BuildFrom(gamecontent.Source(set, ts, loc))
	if err != nil {
		return nil, err
	}
	g := &Game{Data: data, AssetData: raw, Content: c, shipped: map[string]bool{}, loc: loc, archives: archives,
		heroes: map[string][]byte{}, bases: map[string][]skins.BaseTexture{}, folders: map[string]map[string]bool{},
		bodies: map[string]skins.Body{}, invs: map[string]*skins.FxInventory{}}
	files := map[string]assetdata.File{} // "name.class", lower case
	for _, class := range []string{"Noun", "CollectionItem", "ServerEventDef"} {
		for _, f := range set.Files(class) {
			g.shipped[strings.ToLower(f.Name)] = true
			files[strings.ToLower(f.Name+"."+class)] = f
		}
	}
	nt := ts.Type("Noun")
	parse := func(name string) (*assetdata.Object, error) {
		f, ok := files[strings.ToLower(name)]
		if !ok {
			return nil, fmt.Errorf("AssetData.snap has no %s", name)
		}
		b, err := a.Read(f.Entry)
		if err != nil {
			return nil, err
		}
		return ts.ParseExact(nt, b)
	}
	skinItems := map[string][]content.Item{} // a shaper's shipped skin items
	baseNoun := map[string]string{}          // a shaper's item's Noun: its default skin
	for _, it := range c.Items {
		switch it.Type {
		case "shaper skin":
			skinItems[it.Shaper] = append(skinItems[it.Shaper], it)
		case "shaper":
			if it.Shaper != "" {
				baseNoun[it.Shaper] = strings.TrimSuffix(it.Asset, ".Noun")
			}
		}
	}
	for _, sh := range c.Shapers {
		base := baseNoun[sh.Name]
		if base == "" {
			continue // no shaper item: not a shaper a player picks
		}
		s := Shaper{Class: sh.Name, Title: sh.Title, Name: displayKey(sh.Title), Base: base, Card: sh.Card,
			TestingOnly: sh.TestingOnly}
		n, err := parse(base + ".Noun")
		if err != nil {
			return nil, fmt.Errorf("skinc: %s: %w", sh.Name, err)
		}
		s.BaseSkin = str(n, "skinName")
		s.Key = strings.ToLower(strings.TrimSuffix(strings.ToLower(s.BaseSkin), "_default"))
		if a := strings.ToLower(strings.TrimPrefix(sh.Name, "PC_")); a != s.Key && a != s.Name {
			s.Alias = a
		}
		s.ModelPath = str(n, "modelPath")
		if v, ok := n.Get("tintColor"); ok {
			if l, ok := v.([]any); ok && len(l) == 3 {
				for k := range l {
					s.Tint[k] = float32(num(l[k]))
				}
			}
		}
		g.shipped[strings.ToLower(s.BaseSkin)] = true
		if parent := str(n, "parentNoun"); parent != "" {
			if p, err := parse(parent); err == nil {
				if l, ok := mustGet(p, "skin").([]any); ok {
					s.Shipped = len(l)
				}
			}
		}
		// the layout of a new skin item: the shaper's shipped skin item with the highest catalogID (Kindra's The
		// Nine); every member the build doesn't set is the same in all of them [checked for Kindra's two only]
		items := skinItems[sh.Name]
		sort.Slice(items, func(i, j int) bool { return items[i].CatalogID > items[j].CatalogID })
		if len(items) > 0 {
			s.BaseItem = items[0].Name
		}
		// SKINPKG3: four default skins name their model with backslashes (Gunman, HighHuntress, TidalQueen,
		// WarlockKnight); the client reads them as slashes and so does the build (skins.SlashPath)
		if parts := strings.Split(skins.SlashPath(s.ModelPath), "/"); len(parts) >= 4 && strings.EqualFold(parts[0], "heroes") {
			if f, ok := archives[strings.ToLower(parts[1]+".snap")]; ok {
				s.Archive = f
			}
		}
		switch {
		case s.TestingOnly:
			s.Why = "a testing-only shaper (no player picks it)"
		case s.BaseSkin == "" || s.ModelPath == "":
			s.Why = "its default skin Noun has no skinName or modelPath"
		case s.Archive == "":
			s.Why = "no hero archive holds its model " + s.ModelPath + " (a shaper without art in this build)"
		case s.BaseItem == "":
			s.Why = "no shipped skin item to copy the collection item's layout from"
		case s.Title == "":
			s.Why = "no display name (not a released shaper)"
		case s.Shipped == 0:
			s.Why = "its shaper Noun lists no skins"
		}
		g.Shapers = append(g.Shapers, s)
	}
	sort.Slice(g.Shapers, func(i, j int) bool { return g.Shapers[i].Key < g.Shapers[j].Key })
	return g, nil
}

func mustGet(o *assetdata.Object, k string) any {
	v, _ := o.Get(k)
	return v
}

func str(o *assetdata.Object, k string) string {
	s, _ := mustGet(o, k).(string)
	return s
}

func num(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case float32:
		return float64(x)
	case int64:
		return float64(x)
	case int:
		return float64(x)
	}
	return 0
}

// displayKey is a display name as a name prefix: its letters and digits in lower case ("King of Masks" is
// "kingofmasks").
func displayKey(title string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(title) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Shaper finds a shaper by its key or display name (any case).
func (g *Game) Shaper(name string) (Shaper, bool) {
	n := strings.ToLower(name)
	for _, s := range g.Shapers {
		if s.Key == n || (s.Name != "" && s.Name == n) || (s.Alias != "" && s.Alias == n) {
			return s, true
		}
	}
	return Shaper{}, false
}

// ShaperOfName finds the shaper a skin's name starts with ("<key or display name>_..."; the longest prefix).
func (g *Game) ShaperOfName(name string) (Shaper, bool) {
	best, n := Shaper{}, 0
	for _, s := range g.Shapers {
		for _, p := range []string{s.Key, s.Name, s.Alias} {
			if p != "" && len(p) > n && strings.HasPrefix(name, p+"_") {
				best, n = s, len(p)
			}
		}
	}
	return best, n > 0
}

// Shipped says whether a name is a shipped asset's (a Noun, CollectionItem or ServerEventDef) or a default skin's.
func (g *Game) Shipped(name string) bool { return g.shipped[strings.ToLower(name)] }

// Table says whether the English Locale.package has a string table of that id.
func (g *Game) Table(id uint32) bool { return g.loc.HasTable(id) }

// Archive reads a shipped archive of game\Data by name (any case).
func (g *Game) Archive(name string) ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	f, ok := g.archives[strings.ToLower(name)]
	if !ok {
		f = name
	}
	if b, ok := g.heroes[f]; ok {
		return b, nil
	}
	b, err := os.ReadFile(filepath.Join(g.Data, f))
	if err != nil {
		return nil, err
	}
	if g.Verify != nil {
		if err := g.Verify(f, b); err != nil {
			return nil, err
		}
	}
	if strings.EqualFold(filepath.Ext(f), ".snap") && g.archives[strings.ToLower(f)] != "" {
		g.heroes[f] = b
	}
	return b, nil
}

// Textures are a shaper's base textures (the ones a skin can replace).
func (g *Game) Textures(s Shaper) ([]skins.BaseTexture, error) {
	if s.Archive == "" {
		return nil, fmt.Errorf("skinc: %s: %s", s.Key, s.Why)
	}
	g.mu.Lock()
	t, ok := g.bases[s.Key]
	g.mu.Unlock()
	if ok {
		return t, nil
	}
	raw, err := g.Archive(s.Archive)
	if err != nil {
		return nil, err
	}
	t, err = skins.BaseTextures(raw, s.ModelPath)
	if err != nil {
		return nil, err
	}
	g.mu.Lock()
	g.bases[s.Key] = t
	g.mu.Unlock()
	return t, nil
}

// HeroFolder says whether the shaper's hero archive has a folder heroes/<hero>/<folder> (any case); a shaper without
// an archive has every folder.
func (g *Game) HeroFolder(s Shaper, folder string) bool {
	g.mu.Lock()
	m, ok := g.folders[s.Key]
	g.mu.Unlock()
	if !ok {
		m = map[string]bool{}
		raw, err := g.Archive(s.Archive)
		parts := strings.Split(skins.SlashPath(s.ModelPath), "/")
		if err != nil || s.Archive == "" || len(parts) < 2 {
			return true
		}
		names, err := skins.ArchiveNames(raw)
		if err != nil {
			return true
		}
		pre := strings.ToLower(parts[0] + "/" + parts[1] + "/")
		for _, n := range names {
			if rest, ok := strings.CutPrefix(strings.ToLower(n), pre); ok {
				if f, _, ok := strings.Cut(rest, "/"); ok {
					m[f] = true
				}
			}
		}
		g.mu.Lock()
		g.folders[s.Key] = m
		g.mu.Unlock()
	}
	return m[strings.ToLower(folder)]
}

// DefaultAudio says whether the shaper's default skin keeps banks in its own folder (heroes/<hero>/<default>/audio/):
// the skin cache loads a skin's own folder and shared, not the default's (SkinCache_LoadSkin 0x00525C40), so a skin
// with art of its own would lose those sounds. Build 854 has none (every shaper's banks are in shared/audio; the 21
// skins with banks of their own keep them in their own folders), so this guards a future data set only.
func (g *Game) DefaultAudio(s Shaper) bool {
	raw, err := g.Archive(s.Archive)
	parts := strings.Split(skins.SlashPath(s.ModelPath), "/")
	if err != nil || s.Archive == "" || len(parts) < 3 {
		return false
	}
	names, err := skins.ArchiveNames(raw)
	if err != nil {
		return false
	}
	pre := strings.ToLower(strings.Join(parts[:3], "/") + "/audio/")
	for _, n := range names {
		if strings.HasPrefix(strings.ToLower(n), pre) {
			return true
		}
	}
	return false
}

// CardInfo is the size of a shaper's default card.
func (g *Game) CardInfo(s Shaper) (dds.Info, error) {
	b, err := g.CardFile(s)
	if err != nil {
		return dds.Info{}, err
	}
	return dds.ReadInfo(b)
}

// CardFile is a shaper's default card (the DDS).
func (g *Game) CardFile(s Shaper) ([]byte, error) {
	if s.Archive == "" || s.Card == "" {
		return nil, fmt.Errorf("skinc: %s has no card", s.Key)
	}
	raw, err := g.Archive(s.Archive)
	if err != nil {
		return nil, err
	}
	return skins.ReadHeroFile(raw, s.Card)
}

// Body is a shaper's body (skins.BodyOf of its default model), read once.
func (g *Game) Body(s Shaper) (skins.Body, error) {
	if s.Archive == "" {
		return skins.Body{}, fmt.Errorf("skinc: %s: %s", s.Key, s.Why)
	}
	g.mu.Lock()
	b, ok := g.bodies[s.Key]
	g.mu.Unlock()
	if ok {
		return b, nil
	}
	raw, err := g.Archive(s.Archive)
	if err != nil {
		return skins.Body{}, err
	}
	if b, err = skins.BodyOf(raw, s.ModelPath); err != nil {
		return skins.Body{}, err
	}
	g.mu.Lock()
	if g.bodies == nil {
		g.bodies = map[string]skins.Body{}
	}
	g.bodies[s.Key] = b
	g.mu.Unlock()
	return b, nil
}

// PartsForm is the form a shaper's body takes pieces in (skins.PartsForm), or why its skins can't hold parts/: the
// body can't take them, or its form isn't proven in the game yet (ProvenForms).
func (g *Game) PartsForm(s Shaper) (string, error) {
	if s.Archive == "" {
		return "", fmt.Errorf("%s", s.Why)
	}
	g.mu.Lock()
	f, ok := g.forms[s.Key]
	g.mu.Unlock()
	if !ok {
		raw, err := g.Archive(s.Archive)
		if err != nil {
			return "", err
		}
		f.form, f.err = skins.PartsForm(raw, s.ModelPath)
		g.mu.Lock()
		if g.forms == nil {
			g.forms = map[string]partsForm{}
		}
		g.forms[s.Key] = f
		g.mu.Unlock()
	}
	if f.err == nil && !ProvenForms[f.form] {
		return f.form, fmt.Errorf("its body's form %s isn't proven in the game yet", f.form)
	}
	return f.form, f.err
}

// ProvenForms are the body forms whose pieces were seen in matches (SKINGEO's live runs): hero32 since SKIN5b
// (Kindra), hero32pal and hero36pal by SKINGEO's runs (SKINGEO). A form that isn't is
// refused (parts.shaper) rather than guessed.
var ProvenForms = map[string]bool{skins.FormHero32: true, skins.FormHero32Pal: true, skins.FormHero36Pal: true}

// Describe is the shaper table with every usable shaper's Body and per-skin nouns filled in (skinc shapers).
func (g *Game) Describe() ([]Shaper, error) {
	out := append([]Shaper(nil), g.Shapers...)
	for i, s := range out {
		if s.Archive == "" {
			continue
		}
		b, err := g.Body(s)
		if err != nil {
			return nil, err
		}
		out[i].Body = &b
		if form, err := g.PartsForm(s); err != nil {
			out[i].Parts = "refused: " + err.Error()
		} else {
			out[i].Parts = form
		}
		if s.BaseSkin == "" {
			continue
		}
		if out[i].Nouns, err = skins.SkinNounsOf(g.AssetData, "<skin>", s.Base, s.BaseSkin); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// BodyPair are the textures diffuse.png and specular.png stand for: the body material's diffuse and specular maps
// (SKINPKG3: the material of the body mesh's largest submesh, skins.Body; SKINPKG1 took material 0's, which is
// Zeri's brush, Planeswalker's foliage, Zalgus' books and Moya's eel).
func (g *Game) BodyPair(s Shaper) (diffuse, specular string, err error) {
	b, err := g.Body(s)
	return b.Diffuse, b.Specular, err
}

// textureByStem finds a base texture by its file name without the extension (any case).
func textureByStem(ts []skins.BaseTexture, stem string) (skins.BaseTexture, bool) {
	for _, t := range ts {
		if strings.EqualFold(strings.TrimSuffix(t.Name, path.Ext(t.Name)), stem) {
			return t, true
		}
	}
	return skins.BaseTexture{}, false
}
