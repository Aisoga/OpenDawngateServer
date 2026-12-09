// Package skins makes a copy's files for the custom skins (content.CustomSkin, read from skin packages by
// setup/skinc): shaper skins of our own, no sound of their own. For each skin, from the copy's own AssetData.snap
// (and its hero archive for a skin with Art):
//
//   - <skin>.Noun: the shaper's default skin Noun with its own skinName, collectionItem and tintColor; its
//     animations and banter stay the default skin's. The skin cache takes a skin's folders from the Noun's modelPath
//     (SkinCache_PreloadNoun 0x004ED930: heroes/<hero>/<skin> from "Heroes/<hero>/<skin>/..."), so without Art the
//     default skin's model and textures load with it; with Art (SKIN2, art.go) modelPath, modelKey and the iconData
//     paths name the skin's own folder, which holds its model copy, recoloured textures and icons (the hero's
//     shared folder, with the shaper's banks, loads either way).
//   - <skin>.CollectionItem: a "shaper skin" item with its own catalogID, the Noun as parentAsset, the default skin's
//     thumbnail (with Art its recoloured copy) and the names of its own string table.
//   - <skin>_DollGhost.Noun: the default skin's ghost, which Doll's ultimate looks up by the target's asset name
//     (modifier_Doll_R_SeverSoulHandler: GetAssetName(target) .. "_DollGhost." .. GetAssetType(target)).
//   - the shaper's ServerEventDefs that list a skinned def for the default skin, each with one more entry {skin: the
//     new skinName, def: the default skin's def}. ServerEvent_GetSkinnedEventDef (0x00924210) looks the Noun's
//     skinName hash (+0x310) up in the event's list and returns the event itself for a skin not listed; the shaper's
//     unskinned events carry no effects or sounds, so without the entry her abilities would be silent and invisible.
//     For an event in the skin's Events (SKIN2b) the entry names the skin's own def instead: the default skin's def
//     with its effect names renamed, the new names exported by EffectsPackage (fx.go, fxown.go) as recoloured copies of
//     the base effects (SKIN2c) or aliases of donor effects (SKIN2b).
//
// The catalog entries and the files go into the copy's one merged catalog archive (botprofiles.Build's source
// Source, zz_BotProfiles.snap); the string table is an added locale package (LocaleRel). Both only when the setup
// has skin packages (mapsetup --skins <dir>, setup/skinc reads them). The art's files are new paths in the same
// archive, so a setup without skins takes them out with the rest.
package skins

import (
	"bytes"
	"fmt"
	"sort"
	"strings"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/assetdata"
	"dawngate/server/internal/setup/botprofiles"
	"dawngate/server/internal/setup/dbpf"
	"dawngate/server/internal/setup/skinset"
	"dawngate/server/internal/setup/snap"
)

// Source is the catalog source's name; LocaleFile the added string table package, LocaleRel its place in a copy
// (beside Locale.package: the client mounts every package of Locale\en-us, 0x00A7A1C0).
const (
	Source     = "custom skins"
	LocaleFile = "DG_CustomSkins.package"
	LocaleRel  = "game/Data/Locale/en-us/" + LocaleFile
)

// The resource key of a string table: {instance = the table id, type, group} (SPString.cpp 210, 0x00A92980).
const (
	tableType  = 0x02FAC0B6
	tableGroup = 0x02FABF01
)

func binPath(asset string) string { return "AssetData/Binary/" + asset + ".bin" }

// sourceOf is the source file name a new skin's Noun and CollectionItem are listed with, in the shipped skins' form
// ("Heroes/shadowAssassin/thenine/models/shadowassassin_thenine.Noun"); the loader keeps one record per source.
func sourceOf(s content.CustomSkin, modelPath string) string {
	parts := strings.Split(SlashPath(modelPath), "/")
	hero := "Heroes"
	if len(parts) > 1 {
		hero = parts[0] + "/" + parts[1]
	}
	return hero + "/" + s.Name + "/models/" + s.Noun()
}

type game struct {
	a      *snap.Archive
	byName map[string]snap.Entry
	ts     *assetdata.Types
	low    map[string][]byte // Nouns' bytes in lower case, read so far (nouns.go)
}

func (g *game) read(asset string) ([]byte, error) {
	e, ok := g.byName[strings.ToLower(binPath(asset))]
	if !ok {
		return nil, fmt.Errorf("skins: AssetData.snap has no %s", binPath(asset))
	}
	return g.a.Read(e)
}

func (g *game) parse(class, asset string) (*assetdata.Type, *assetdata.Object, []byte, error) {
	t := g.ts.Type(class)
	if t == nil {
		return nil, nil, nil, fmt.Errorf("skins: no %s table", class)
	}
	b, err := g.read(asset)
	if err != nil {
		return nil, nil, nil, err
	}
	v, err := g.ts.ParseExact(t, b)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("skins: %s: %w", asset, err)
	}
	return t, v, b, nil
}

// CatalogSource is the custom skins' catalog source, made from a copy's AssetData.snap (the whole file): the three new
// assets of each skin (entries and files) and the shaper's rewritten ServerEventDefs (files only: they are listed).
// A skin with Art (SKIN2) also carries its model copy, textures and icons (art.go), made from the shipped archive
// that archive(name) reads from the same copy (e.g. "ShadowAssassin.snap"; nil when no skin has Art).
func CatalogSource(assetData []byte, skins []content.CustomSkin, archive func(name string) ([]byte, error)) (botprofiles.CatalogSource, error) {
	src, _, err := Build(assetData, skins, archive)
	return src, err
}

// Build is CatalogSource with the set's fallback table (SKINFALL, fallback.go): per skin (in the set's order) every
// asset its build adds that a match can name by id and the shipped twin a client that lacks the skin is shown, checked
// complete against the files the build writes (checkFallback). The versions in it are left empty (the setup's).
func Build(assetData []byte, skins []content.CustomSkin, archive func(name string) ([]byte, error)) (botprofiles.CatalogSource, []skinset.FallbackSkin, error) {
	g, err := openGame(assetData)
	if err != nil {
		return botprofiles.CatalogSource{}, nil, err
	}
	src, table, err := g.build(skins, archive)
	if err != nil {
		return botprofiles.CatalogSource{}, nil, err
	}
	if err := g.checkFallback(src, table); err != nil {
		return botprofiles.CatalogSource{}, nil, err
	}
	return src, table, nil
}

func (g *game) build(skins []content.CustomSkin, archive func(name string) ([]byte, error)) (botprofiles.CatalogSource, []skinset.FallbackSkin, error) {
	src := botprofiles.CatalogSource{Name: Source}
	var defs []defEdit
	var table []skinset.FallbackSkin
	for _, s := range skins {
		files, entries, err := g.skinAssets(s, archive)
		if err != nil {
			return botprofiles.CatalogSource{}, nil, err
		}
		src.Files = append(src.Files, files...)
		src.Entries = append(src.Entries, entries...)
		fb, err := g.fallbackNouns(s)
		if err != nil {
			return botprofiles.CatalogSource{}, nil, err
		}
		ed := defEdit{from: s.BaseSkin, to: s.Name, own: map[string]string{}}
		for _, ev := range s.Events { // SKIN2b: the skin's own defs, their effects renamed (aliased in EffectsPackage)
			file, entry, err := g.skinEventDef(s, ev)
			if err != nil {
				return botprofiles.CatalogSource{}, nil, err
			}
			src.Files = append(src.Files, file)
			src.Entries = append(src.Entries, entry)
			ed.own[strings.ToLower(ev.Event+".ServerEventDef")] = ev.Def + ".ServerEventDef"
			fb.Pairs = append(fb.Pairs, skinset.NewFallbackPair(s.Name, entry.Name, entry.Base)) // the default skin's def
		}
		defs = append(defs, ed)
		table = append(table, fb)
	}
	evs, err := g.skinnedEvents(defs)
	if err != nil {
		return botprofiles.CatalogSource{}, nil, err
	}
	src.Files = append(src.Files, evs...)
	lists, err := g.shaperSkinLists(skins) // COLLSKIN: the Collection details' row of skins (collection.go)
	if err != nil {
		return botprofiles.CatalogSource{}, nil, err
	}
	src.Files = append(src.Files, lists...)
	nouns, err := g.nounFiles(skins) // SKINPKG3: the per-skin nouns (nouns.go)
	if err != nil {
		return botprofiles.CatalogSource{}, nil, err
	}
	src.Files = append(src.Files, nouns.Files...)
	src.Entries = append(src.Entries, nouns.Entries...)
	return src, table, nil
}

// openGame reads a copy's AssetData.snap (the whole file).
func openGame(assetData []byte) (*game, error) {
	a, err := snap.Parse(assetData)
	if err != nil {
		return nil, err
	}
	ts, err := assetdata.Embedded()
	if err != nil {
		return nil, err
	}
	g := &game{a: a, byName: map[string]snap.Entry{}, ts: ts}
	for _, e := range a.Entries {
		g.byName[strings.ToLower(e.Name)] = e
	}
	return g, nil
}

// nounFiles are the per-skin nouns' files and entries (none for a set without such a shaper: Kindra has none, so the
// catalog isn't read for her skins).
func (g *game) nounFiles(skins []content.CustomSkin) (botprofiles.CatalogSource, error) {
	var out botprofiles.CatalogSource
	need := false
	for _, s := range skins {
		sn, err := g.skinNouns(s.Name, s.Base, s.BaseSkin)
		if err != nil {
			return out, err
		}
		need = need || len(sn) > 0
	}
	if !need {
		return out, nil
	}
	cat, err := g.read(strings.TrimSuffix(strings.TrimPrefix(botprofiles.Catalog, "AssetData/Binary/"), ".bin"))
	if err != nil {
		return out, err
	}
	listing, err := botprofiles.CatalogListing(cat)
	if err != nil {
		return out, err
	}
	out.Files, out.Entries, err = g.perSkinNouns(skins, listing)
	return out, err
}

// skinAssets are one skin's three new files and their catalog entries.
func (g *game) skinAssets(s content.CustomSkin, archive func(string) ([]byte, error)) ([]snap.File, []botprofiles.CatalogEntry, error) {
	// the Noun
	nt, noun, nounLike, err := g.parse("Noun", s.Base+".Noun")
	if err != nil {
		return nil, nil, err
	}
	if v, _ := noun.Get("skinName"); !strings.EqualFold(fmt.Sprint(v), s.BaseSkin) {
		return nil, nil, fmt.Errorf("skins: %s.Noun's skinName is %v, want %s", s.Base, v, s.BaseSkin)
	}
	modelPath, _ := noun.Get("modelPath")
	mp, _ := modelPath.(string)
	// the default skin's item is the one its Noun names (SKINPKG3: Basko's Enforcer_default.Noun names
	// Enforcer.CollectionItem; every other default Noun an item of its own name)
	defItem := s.Base + ".CollectionItem"
	if v, _ := noun.Get("collectionItem"); v != nil {
		if n, ok := v.(string); ok && n != "" {
			defItem = n
		}
	}
	noun.Set("skinName", s.Name)
	noun.Set("collectionItem", s.CollectionItem())
	noun.Set("tintColor", []any{s.Tint[0], s.Tint[1], s.Tint[2]})
	_, def, _, err := g.parse("CollectionItem", defItem)
	if err != nil {
		return nil, nil, err
	}
	thumb, _ := def.Get("thumbnailIcon")
	var made *art
	if s.Art != nil { // SKIN2: the skin's own model, textures and icons
		if archive == nil {
			return nil, nil, fmt.Errorf("skins: %s has art of its own but no archive to make it from", s.Name)
		}
		raw, err := archive(s.Art.Archive)
		if err != nil {
			return nil, nil, err
		}
		hero, err := openHero(raw)
		if err != nil {
			return nil, nil, fmt.Errorf("skins: %s: %w", s.Art.Archive, err)
		}
		// the skin's one picture of its own is its card (iconData.purchaseIcon, also the item's thumbnail). The
		// portrait (largeIcon) and the minimap icon stay the default skin's, as for every shipped skin: Kindra's The
		// Nine and Alchemist name the default's portrait and minimap icon and only their own purchase picture (the
		// user, 2026-12-05: "All skins should always stick to their default portrait and default mini map icon").
		iconData, _ := noun.Get("iconData")
		icons := cardPaths(iconData)
		if p, ok := thumb.(string); ok && p != "" {
			icons = append(icons, p)
		}
		if made, err = makeArt(s, hero, mp, icons); err != nil {
			return nil, nil, err
		}
		if s.Fire != nil { // SKIN2h: the fire effects' textures and models
			fx, err := fireArt(s, hero, archive, made.files)
			if err != nil {
				return nil, nil, err
			}
			made.files = append(made.files, fx...)
			if len(s.Fire.Maps) > 0 { // SKINFX: the maps' textures and models
				mx, err := mapArt(s, hero, archive, made.files)
				if err != nil {
					return nil, nil, err
				}
				made.files = append(made.files, mx...)
			}
		}
		noun.Set("modelPath", made.modelPath)
		noun.Set("modelKey", made.modelKey)
		if o, ok := iconData.(*assetdata.Object); ok {
			for _, k := range o.Keys() {
				if v, _ := o.Get(k); v != nil {
					if p, ok := v.(string); ok && made.icons[strings.ToLower(p)] != "" {
						o.Set(k, made.icons[strings.ToLower(p)])
					}
				}
			}
		}
		if p, ok := thumb.(string); ok && made.icons[strings.ToLower(p)] != "" {
			thumb = made.icons[strings.ToLower(p)]
		}
	}
	nounBin, err := g.ts.Write(nt, noun, assetdata.WriteOptions{Like: nounLike})
	if err != nil {
		return nil, nil, fmt.Errorf("skins: %s: %w", s.Noun(), err)
	}
	// the collection item: the base skin item's layout and tags, our own id, parent, names and the default thumbnail
	ct, item, itemLike, err := g.parse("CollectionItem", s.BaseItem+".CollectionItem")
	if err != nil {
		return nil, nil, err
	}
	if typ, _ := item.Get("type"); typ != "shaper skin" {
		return nil, nil, fmt.Errorf("skins: %s.CollectionItem is a %v, want a shaper skin", s.BaseItem, typ)
	}
	item.Set("catalogID", s.CatalogID)
	item.Set("parentAsset", s.Noun())
	item.Set("longName", fmt.Sprintf("%s!0x%08x", s.Name, content.SkinTitleID))
	item.Set("shortName", fmt.Sprintf("%s!0x%08x", s.Name, content.SkinShortID))
	item.Set("descriptionString", fmt.Sprintf("%s!0x%08x", s.Name, content.SkinAboutID))
	item.Set("thumbnailIcon", thumb)
	tags, _ := def.Get("tag") // the default's first (the shaper's own tag) and its archetype
	if tl, ok := tags.([]any); ok && len(tl) >= 1 {
		item.Set("tag", skinTags(tl))
	}
	itemBin, err := g.ts.Write(ct, item, assetdata.WriteOptions{Like: itemLike})
	if err != nil {
		return nil, nil, fmt.Errorf("skins: %s: %w", s.CollectionItem(), err)
	}
	// the Doll ghost: the default skin's, byte for byte
	ghost, err := g.read(s.Base + "_DollGhost.Noun")
	if err != nil {
		return nil, nil, err
	}
	source := sourceOf(s, mp)
	files := []snap.File{
		{Name: binPath(s.Noun()), Data: nounBin},
		{Name: binPath(s.CollectionItem()), Data: itemBin},
		{Name: binPath(s.Ghost()), Data: ghost},
	}
	if made != nil {
		files = append(files, made.files...)
	}
	entries := []botprofiles.CatalogEntry{
		{Name: s.Noun(), Source: source, Tags: []string{"pc", "creature", "skin"}},
		{Name: s.CollectionItem(), Source: source},
		{Name: s.Ghost(), Tags: []string{"creature", "npc"}},
	}
	return files, entries, nil
}

// archetypes are the Collection's archetype tags and their kinds (build 854's shaper items: each of the 37 player
// shapers has one archetype, its second tag for 31, after a region or faction for DeepOne, Doll, Enforcer,
// Planeswalker and SkyCaptain; Outlaw has only Ranged_Carry; a kind always follows its archetype).
var archetypes = map[string]bool{"assassin.collectiontag": true, "bruiser.collectiontag": true, "carry.collectiontag": true,
	"mage.collectiontag": true, "support.collectiontag": true, "tank.collectiontag": true,
	"ability_bruiser.collectiontag": true, "carry_bruiser.collectiontag": true, "ranged_carry.collectiontag": true,
	"burst_mage.collectiontag": true, "control_mage.collectiontag": true, "sustain_mage.collectiontag": true,
	"melee_support.collectiontag": true, "ranged_support.collectiontag": true}

// skinTags is a new skin item's tags from its default item's: the shaper's own (the first) and its archetype (Kindra:
// ShadowAssassin, Assassin, as the first two; SKINPKG3: Viridian DeepOne, Assassin rather than DeepOne, East).
func skinTags(def []any) []any {
	out := []any{def[0]}
	for _, t := range def[1:] {
		if s, ok := t.(string); ok && archetypes[strings.ToLower(s)] {
			return append(out, t)
		}
	}
	return out
}

// cardPaths is the path of the skin card an iconData struct names (purchaseIcon), the one picture a skin has of its
// own; the portrait (largeIcon) and the minimap icon are the default skin's for every skin.
func cardPaths(v any) []string {
	o, ok := v.(*assetdata.Object)
	if !ok {
		return nil
	}
	if p, _ := o.Get("purchaseIcon"); p != nil {
		if s, ok := p.(string); ok && s != "" {
			return []string{s}
		}
	}
	return nil
}

// defEdit: every skinned list with an entry for skin from gets one for skin to with the same def, or for the events
// in own (lower-cased "<event>.ServerEventDef") the skin's own def.
type defEdit struct {
	from, to string
	own      map[string]string
}

// skinEventDef is a skin's own def for one skinned event (SKIN2b): the base skin's def of that event, written over
// its own layout with every effect name of ev.Effects renamed (name and the per-viewer names alike), each effect name
// of the def renamed exactly once; its catalog entry copies the base def's (source file, compile time, status).
func (g *game) skinEventDef(s content.CustomSkin, ev content.SkinEvent) (snap.File, botprofiles.CatalogEntry, error) {
	t := g.ts.Type("ServerEventDef")
	if t == nil {
		return snap.File{}, botprofiles.CatalogEntry{}, fmt.Errorf("skins: no ServerEventDef table")
	}
	_, event, _, err := g.parse("ServerEventDef", ev.Event+".ServerEventDef")
	if err != nil {
		return snap.File{}, botprofiles.CatalogEntry{}, err
	}
	base := ""
	raw, _ := event.Get("SkinnedEvent")
	list, _ := raw.([]any)
	for _, el := range list {
		if o, ok := el.(*assetdata.Object); ok {
			if sk, _ := o.Get("skin"); strings.EqualFold(fmt.Sprint(sk), s.BaseSkin) {
				d, _ := o.Get("def")
				base, _ = d.(string)
			}
		}
	}
	if base == "" {
		return snap.File{}, botprofiles.CatalogEntry{}, fmt.Errorf("skins: %s lists no def for %s", ev.Event, s.BaseSkin)
	}
	_, def, like, err := g.parse("ServerEventDef", base)
	if err != nil {
		return snap.File{}, botprofiles.CatalogEntry{}, err
	}
	rename := map[string]string{}
	used := map[string]bool{}
	for _, a := range ev.Effects {
		rename[strings.ToLower(a.From)] = a.Name
	}
	for _, k := range ev.Keep { // SKINFX: a name left as it is (the entry draws the shipped effect)
		if _, ok := rename[strings.ToLower(k)]; ok {
			return snap.File{}, botprofiles.CatalogEntry{}, fmt.Errorf("skins: %s: %s is both kept and renamed", ev.Def, k)
		}
		rename[strings.ToLower(k)] = k
	}
	fx, _ := def.Get("effects")
	effects, _ := fx.([]any)
	for _, el := range effects {
		o, ok := el.(*assetdata.Object)
		if !ok {
			continue
		}
		for _, k := range o.Keys() {
			if !strings.HasSuffix(k, "ame") { // name, friendlyName, enemyName, selfName, ... (the per-viewer names)
				continue
			}
			v, _ := o.Get(k)
			name, ok := v.(string)
			if !ok || name == "" {
				continue
			}
			to, ok := rename[strings.ToLower(name)]
			if !ok {
				return snap.File{}, botprofiles.CatalogEntry{}, fmt.Errorf("skins: %s's effect %s has no new name", base, name)
			}
			o.Set(k, to)
			used[strings.ToLower(name)] = true
		}
	}
	for _, a := range ev.Effects {
		if !used[strings.ToLower(a.From)] {
			return snap.File{}, botprofiles.CatalogEntry{}, fmt.Errorf("skins: %s names no effect %s", base, a.From)
		}
	}
	for _, k := range ev.Keep {
		if !used[strings.ToLower(k)] {
			return snap.File{}, botprofiles.CatalogEntry{}, fmt.Errorf("skins: %s names no effect %s (kept)", base, k)
		}
	}
	b, err := g.ts.Write(t, def, assetdata.WriteOptions{Like: like})
	if err != nil {
		return snap.File{}, botprofiles.CatalogEntry{}, fmt.Errorf("skins: %s: %w", ev.Def, err)
	}
	name := ev.Def + ".ServerEventDef"
	return snap.File{Name: binPath(name), Data: b}, botprofiles.CatalogEntry{Name: name, Base: base}, nil
}

// skinnedEvents are the ServerEventDefs whose SkinnedEvent list names a base skin, each with the new skins' entries
// appended, written over the shipped file's layout. In build 854 Kindra has 38 (shadowassassin_default).
func (g *game) skinnedEvents(edits []defEdit) ([]snap.File, error) {
	t := g.ts.Type("ServerEventDef")
	if t == nil {
		return nil, fmt.Errorf("skins: no ServerEventDef table")
	}
	var names []string
	for _, e := range g.a.Entries {
		if strings.HasSuffix(strings.ToLower(e.Name), ".servereventdef.bin") {
			names = append(names, e.Name)
		}
	}
	sort.Strings(names)
	var out []snap.File
	ownUsed := map[string]bool{}
	for _, name := range names {
		b, err := g.a.Read(g.byName[strings.ToLower(name)])
		if err != nil {
			return nil, err
		}
		low := bytes.ToLower(b)
		hit := false
		for _, ed := range edits {
			hit = hit || bytes.Contains(low, []byte(strings.ToLower(ed.from)))
		}
		if !hit {
			continue
		}
		v, err := g.ts.ParseExact(t, b)
		if err != nil {
			return nil, fmt.Errorf("skins: %s: %w", name, err)
		}
		raw, _ := v.Get("SkinnedEvent")
		list, _ := raw.([]any)
		added := false
		for _, ed := range edits {
			for _, el := range list {
				o, ok := el.(*assetdata.Object)
				if !ok {
					continue
				}
				skin, _ := o.Get("skin")
				if sk, ok := skin.(string); ok && strings.EqualFold(sk, ed.to) {
					return nil, fmt.Errorf("skins: %s lists skin %s already", name, ed.to)
				}
			}
			for _, el := range list {
				o, ok := el.(*assetdata.Object)
				if !ok {
					continue
				}
				skin, _ := o.Get("skin")
				if sk, ok := skin.(string); !ok || !strings.EqualFold(sk, ed.from) {
					continue
				}
				d, _ := o.Get("def")
				if own, ok := ed.own[strings.ToLower(strings.TrimSuffix(name[strings.LastIndex(name, "/")+1:], ".bin"))]; ok {
					d = own // SKIN2b: the skin's own def for this event
					ownUsed[own] = true
				}
				n := assetdata.NewObject()
				n.Set("skin", ed.to)
				n.Set("def", d)
				list = append(list, n)
				added = true
				break
			}
		}
		if !added {
			continue
		}
		v.Set("SkinnedEvent", list)
		nb, err := g.ts.Write(t, v, assetdata.WriteOptions{Like: b})
		if err != nil {
			return nil, fmt.Errorf("skins: %s: %w", name, err)
		}
		out = append(out, snap.File{Name: name, Data: nb})
	}
	for _, ed := range edits {
		for ev, own := range ed.own {
			if !ownUsed[own] {
				return nil, fmt.Errorf("skins: %s isn't a skinned event of %s (for %s)", ev, ed.from, own)
			}
		}
	}
	return out, nil
}

// TableText is a skin's string table: the shipped tables' form (CRLF, a comment line, "0x<id> <text>" lines).
func TableText(s content.CustomSkin) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "# Localization for %s (a custom skin of this server)\r\n", s.Name)
	fmt.Fprintf(&b, "0x%08x %s\r\n", content.SkinTitleID, s.Title)
	fmt.Fprintf(&b, "0x%08x %s\r\n", content.SkinShortID, s.Short)
	fmt.Fprintf(&b, "0x%08x %s\r\n", content.SkinAboutID, s.About)
	return []byte(b.String())
}

// LocalePackage is the added string table package: one table per skin, stored uncompressed.
func LocalePackage(skins []content.CustomSkin) []byte {
	var entries []dbpf.NewEntry
	for _, s := range skins {
		entries = append(entries, dbpf.NewEntry{Type: tableType, Group: tableGroup, Instance: uint64(s.Table()), Data: TableText(s)})
	}
	return dbpf.WritePackage(entries)
}
