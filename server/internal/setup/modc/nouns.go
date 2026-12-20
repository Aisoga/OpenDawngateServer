package modc

import (
	"bytes"
	"fmt"
	"strings"

	"dawngate/server/internal/setup/assetdata"
	"dawngate/server/internal/setup/depot"
	"dawngate/server/internal/setup/mapc"
)

// AbilityMembers are the PlayerClass members that name an ability or modifier script by its key (the reflection
// table's Key members, docs/data/assetdata_types.txt): a variant PlayerClass names the variant script of each one
// the script hook gives.
var AbilityMembers = []string{"basicAbility", "specialAbility1", "specialAbility2", "specialAbility3",
	"specialAbility4", "alternateBasic", "alternateAbility1", "alternateAbility2", "alternateAbility3",
	"alternateAbility4", "passiveAbility", "wardAbility", "emoteAbility"}

// GhostSuffix is the Doll ghost's name after a creature's Noun name: Doll's ultimate looks the ghost up by the
// target's asset name (modifier_Doll_R_SeverSoulHandler, modifier_Doll_R_DamageAmp: GetAssetName(target) ..
// "_DollGhost." .. GetAssetType(target)), so a variant Noun's ghost is <variant>_DollGhost.Noun: the one name form
// besides <base>_mod_<id> a build writes.
const GhostSuffix = "_DollGhost"

// shaperVariant is one shaper's variant records (none when the mod changes nothing of it).
type shaperVariant struct {
	pc, ca string // the PlayerClass and ClassAttributes the variant Nouns name (a variant's or the base's)
}

// shaperRecords builds a shaper's variant PlayerClass (when the mod has an abilities block or the script hook gives a
// variant of one of its scripts) and ClassAttributes (when the shapers block changes its numbers) into part. ok
// false: neither and no items block, so the shaper gets no variant Noun (an items block needs one of every shaper: the
// Recommended Items panel reads the deployed Noun's parentNoun).
func (b *builder) shaperRecords(s shaper, part *part) (shaperVariant, bool, error) {
	g := b.g
	pcName := s.Class + ".PlayerClass"
	out := shaperVariant{pc: pcName, ca: s.Attributes}
	made := b.items != nil
	// ClassAttributes: the health rule, then the edits
	if sh := b.m.Shapers; sh != nil {
		ca, caBytes, err := g.shipped(s.Attributes)
		if err != nil {
			return out, false, err
		}
		c := assetdata.CloneObject(ca)
		t := g.ts.Type("ClassAttributes")
		if h := sh.Health; h != nil {
			base, per := assetdata.Num(mustGet(c, "baseHealth")), assetdata.Num(mustGet(c, "healthPerLevel"))
			nb, np := h.HealthOf(base, per)
			if err := assetdata.SetNum(t, c, "baseHealth", nb); err != nil {
				return out, false, fault(RuleBuildFailed, err) // MODFIX2: the mod's numbers
			}
			if err := assetdata.SetNum(t, c, "healthPerLevel", np); err != nil {
				return out, false, fault(RuleBuildFailed, err)
			}
		}
		for _, e := range sh.Edits {
			if !e.everyShaper() && !selects(e.Shapers, s.Name) {
				continue
			}
			v := assetdata.Num(mustGet(c, e.Member))
			switch {
			case e.Set != nil:
				v = *e.Set
			case e.Scale != nil:
				v *= *e.Scale
			}
			if err := assetdata.SetNum(t, c, e.Member, v); err != nil {
				return out, false, fault(RuleBuildFailed, err)
			}
		}
		if !bytes.Equal(assetdata.AppendJSON(nil, ca), assetdata.AppendJSON(nil, c)) {
			name := VariantName(strings.TrimSuffix(s.Attributes, ".ClassAttributes"), b.m.ID) + ".ClassAttributes"
			data, err := g.write(name, c, caBytes)
			if err != nil {
				return out, false, err
			}
			src, tags := g.source(nil, s.Attributes)
			part.add(name, data, ownSource(src, name), tags)
			out.ca, made = name, true
			b.counts.ClassAttributes++
		}
	}
	// PlayerClass: the script hook's variant keys
	pc, pcBytes, err := g.shipped(pcName)
	if err != nil {
		return out, false, err
	}
	c := assetdata.CloneObject(pc)
	hooked := false
	for _, k := range AbilityMembers {
		key := text(c, k)
		if key == "" || b.opt.Scripts == nil {
			continue
		}
		if v, ok := b.opt.Scripts(key); ok && v != "" && v != key {
			c.Set(k, v)
			hooked = true
			b.counts.ScriptKeys++
		}
	}
	if b.m.Abilities != nil || hooked {
		name := VariantName(s.Class, b.m.ID) + ".PlayerClass"
		data, err := g.write(name, c, pcBytes)
		if err != nil {
			return out, false, err
		}
		src, tags := g.source(nil, pcName)
		part.add(name, data, ownSource(src, name), tags)
		out.pc, made = name, true
		b.counts.PlayerClasses++
	}
	return out, made, nil
}

// selects tells whether a selector lists the shaper's name.
func selects(sel *Selector, name string) bool {
	if sel == nil || sel.All {
		return true
	}
	for _, n := range sel.Names {
		if n == name {
			return true
		}
	}
	return false
}

// nounSource is where a base Noun's bytes and catalog listing come from: AssetData.snap or a package skin's build.
type nounSource struct {
	data      []byte
	source    string
	tags      []string
	ghost     []byte // its Doll ghost's bytes (nil: none)
	ghostSrc  string
	ghostTags []string
}

// shippedNoun is a shipped Noun's source.
func (g *Game) shippedNoun(noun string) (nounSource, error) {
	b, err := g.assetFile(mapc.AssetEntry(noun))
	if err != nil {
		return nounSource{}, err
	}
	ns := nounSource{data: b}
	ns.source, ns.tags = g.source(nil, noun)
	ghost := stem(noun) + GhostSuffix + ".Noun"
	if g.hasAsset(ghost) {
		if ns.ghost, err = g.assetFile(mapc.AssetEntry(ghost)); err != nil {
			return ns, err
		}
		ns.ghostSrc, ns.ghostTags = g.source(nil, ghost)
	}
	return ns, nil
}

// skinNouns are the package skins' Nouns (their catalog entries tagged "skin") with their sources, by PlayerClass
// (lower case), each class's in the build's order.
func (g *Game) skinNouns() (map[string][]string, map[string]nounSource, error) {
	by, srcs := map[string][]string{}, map[string]nounSource{}
	if g.Skins == nil {
		return by, srcs, nil
	}
	files := map[string][]byte{}
	for _, f := range g.Skins.Files {
		files[depot.Key(f.Name)] = f.Data
	}
	entries := map[string]int{}
	for i, e := range g.Skins.Entries {
		entries[strings.ToLower(e.Name)] = i
	}
	for _, e := range g.Skins.Entries {
		if !strings.EqualFold(classOf(e.Name), "Noun") || !hasTag(e.Tags, "skin") {
			continue
		}
		data, ok := files[depot.Key(mapc.AssetEntry(e.Name))]
		if !ok {
			return nil, nil, fmt.Errorf("modc: the custom skins' build has no file for %s", e.Name)
		}
		o, err := g.parse(e.Name, data)
		if err != nil {
			return nil, nil, err
		}
		pc := strings.ToLower(text(o, "playerClassData"))
		ns := nounSource{data: data, source: e.Source, tags: e.Tags}
		ghost := stem(e.Name) + GhostSuffix + ".Noun"
		if gb, ok := files[depot.Key(mapc.AssetEntry(ghost))]; ok {
			ns.ghost = gb
			if i, ok := entries[strings.ToLower(ghost)]; ok {
				ns.ghostSrc, ns.ghostTags = g.Skins.Entries[i].Source, g.Skins.Entries[i].Tags
			}
		}
		by[pc] = append(by[pc], e.Name)
		srcs[strings.ToLower(e.Name)] = ns
	}
	return by, srcs, nil
}

func hasTag(tags []string, t string) bool {
	for _, x := range tags {
		if strings.EqualFold(x, t) {
			return true
		}
	}
	return false
}

// nounVariant writes one Noun's variant into part: the base's record naming the shaper's variant PlayerClass and
// ClassAttributes, its Doll ghost's copy (when the base has one) and its hidden CollectionItem (a copy of the shaper's
// shipped skin item with the variant's catalog id, the variant as parentAsset and the names of a string table that
// exists nowhere, so the Collection never lists it: MOD0, CollectionData.cpp 1113).
func (b *builder) nounVariant(s shaper, sv shaperVariant, noun string, ns nounSource, part *part) (string, error) {
	g := b.g
	base := stem(noun)
	variant := VariantName(base, b.m.ID)
	o, err := g.parse(noun, ns.data)
	if err != nil {
		return "", err
	}
	o.Set("playerClassData", sv.pc)
	o.Set("classAttributeData", sv.ca)
	if b.items != nil {
		if err := b.itemNoun(o); err != nil {
			return "", err
		}
	}
	data, err := g.write(variant+".Noun", o, ns.data)
	if err != nil {
		return "", err
	}
	part.add(variant+".Noun", data, ownSource(ns.source, variant+".Noun"), ns.tags)
	b.counts.Nouns++
	if ns.ghost != nil {
		ghost := variant + GhostSuffix + ".Noun"
		part.add(ghost, ns.ghost, ownSource(ns.ghostSrc, ghost), ns.ghostTags)
		b.counts.Ghosts++
	}
	it, itBytes, err := g.shipped(s.BaseItem)
	if err != nil {
		return "", err
	}
	it.Set("catalogID", uint64(VariantCatalogID(variant)))
	it.Set("parentAsset", variant+".Noun")
	for _, k := range []string{"longName", "shortName", "descriptionString", "unownedDescriptionString"} {
		if ref, ok := mustGet(it, k).(string); ok {
			if _, id, ok := strings.Cut(ref, "!"); ok {
				it.Set(k, variant+"!"+id) // the table <variant> exists nowhere
			}
		}
	}
	item := variant + ".CollectionItem"
	itemData, err := g.write(item, it, itBytes)
	if err != nil {
		return "", err
	}
	src, tags := g.source(nil, s.BaseItem)
	part.add(item, itemData, ownSource(src, item), tags)
	b.counts.Items++
	return variant, nil
}
