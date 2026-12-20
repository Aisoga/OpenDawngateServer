package modc

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"dawngate/server/internal/setup/assetdata"
	"dawngate/server/internal/setup/botprofiles"
	"dawngate/server/internal/setup/dbpf"
)

// The permanent stats' records and scripts (economy.permanentStats), all in the mod's own part:
//   - six items, one per Basic item, with that Basic's icon, stats (the mod's own for the entry, else the items block's, else
//     the game's) and none of its passives, at the mod's price. They stand in the shop's consumables list: appended to the
//     variant of every Level's ItemSet, after the game's entries, which keep their places;
//   - the line a player reads when the host refuses a purchase (a ClientFeedbackDef, as the match rules' texts);
//   - the script package game/Data/DG_Mod_<id>-permanent.package: the entries' description, the icon on the buff bar with
//     the number of purchases, and the six counts its tooltip reads.
//
// The texts are localepatch's fixed lines. The match host (gms/core/mods/permanent.h) knows every name by the mod's id; it
// sells the entries itself and no client ever repeats such a purchase, so no slot, no undo and no sale know them.

// PermanentBasics are the Basic items with an entry, in the shop's order; the entry's item is Basic_<name>_permanent's
// variant, its name "Extra <name>".
var PermanentBasics = []string{"Life", "Resilience", "Will", "Power", "Time", "Hunger"}

// The records' and scripts' base names (each gets the mod's suffix), the package's part name and the entries' name lines
// (the HUD table's, in PermanentBasics' order from the first).
const (
	permanentItem     = "_permanent"
	permanentTotal    = "modifier_Permanent"
	permanentText     = "modifier_Permanent_Text"
	permanentPart     = "-permanent"
	permanentGroup    = 0xFC0FF8F5 // FNV-1 of "modifiers": the folder of the modifier scripts
	permanentNameLine = 0x5e70c131

	// PermanentMaxCount is the buff bar's maxStackCount, PermanentMaxCarried a carrier's (two counts of 11 bits): below
	// 2^23, from where on the client's GetStackCount asserts.
	PermanentMaxCount   = 1000000
	PermanentMaxCarried = 1<<22 - 1

	// maxSetItems is the client's kMaxNumShopItems: its shop asserts on a longer set.
	maxSetItems = 128
)

// permanentRefusals are the lines that tell a refused player why: without six Legendary items, without the vim, away
// from the shop.
var permanentRefusals = []botprofiles.FeedbackDef{
	{Name: "Item_NeedsLegendaries", TextKey: "LabsAlerts!0x5e70e004"},
	{Name: "Item_NotEnoughVim", TextKey: "LabsAlerts!0x5e70e005"},
	{Name: "Item_NotAtShop", TextKey: "LabsAlerts!0x5e70e006"},
}

//go:embed permanent_scripts/*.lua
var permanentSources embed.FS

// permanent says whether the mod sells permanent stats.
func (m *Mod) permanent() *PermanentStats {
	if m == nil || m.Economy == nil || m.Economy.PermanentStats == nil || m.Economy.PermanentStats.Price == nil {
		return nil
	}
	return m.Economy.PermanentStats
}

// permanentItems writes the six entries' items and the refusals' lines. The shop's set takes them in itemSet.
func (b *builder) permanentItems() error {
	p := b.m.permanent()
	if p == nil || Errors(b.fs) > 0 {
		return nil
	}
	entry := map[string]int{} // the items block's entries by lower-case item name
	for i, ch := range b.m.Items {
		entry[strings.ToLower(ch.Item)] = i
	}
	t, ta := b.g.ts.Type("Item"), b.g.ts.Type("ItemAttribute")
	for i, n := range PermanentBasics {
		base := "Basic_" + n
		if _, ok := b.g.listing[strings.ToLower(base+".Item")]; !ok {
			return fault(RuleBuildFailed, fmt.Errorf("modc: the copy has no item %s, whose stats economy.permanentStats sells", base))
		}
		o, like, err := b.g.shipped(b.g.assetName(base + ".Item"))
		if err != nil {
			return err
		}
		o = assetdata.CloneObject(o)
		for k, v := range map[string]any{
			"Category": "Consumable", "Consumable": true, "ConsumeOnFullInventory": true, "StackCount": uint64(1),
			"Name": fmt.Sprintf("HUD!0x%08x", permanentNameLine+i), "CheatItem": false, "CooldownTimer": nil,
			"UpgradesFrom": []any{}, "UpgradesInto": []any{}, "AssociatedUniqueItem": []any{},
		} {
			o.Set(k, v)
		}
		passive := assetdata.NewObject()
		passive.Set("PassiveModifier", VariantName(permanentText, b.m.ID))
		passive.Set("PassiveModifierRank", uint64(1))
		o.Set("Passive", []any{passive})
		if err := assetdata.SetNum(t, o, "ItemCost", float64(*p.Price)); err != nil {
			return fault(RuleBuildFailed, err)
		}
		if own := p.Stats[n]; len(own) > 0 {
			list := []any{}
			for _, s := range ItemStats { // the shop's and the tooltip's lines in this order
				v, ok := own[s.Name]
				if !ok {
					continue
				}
				a := assetdata.NewObject()
				a.Set("id", s.Name)
				a.Set("uniqueness", "None") // as every shipped item's
				if err := assetdata.SetNum(ta, a, "value", v); err != nil {
					return fault(RuleBuildFailed, err)
				}
				list = append(list, a)
			}
			o.Set("Attribute", list)
		} else if j, ok := entry[strings.ToLower(base)]; ok {
			for _, a := range objects(mustGet(o, "Attribute")) {
				if v, ok := b.m.Items[j].Stats[text(a, "id")]; ok {
					if err := assetdata.SetNum(ta, a, "value", v); err != nil {
						return fault(RuleBuildFailed, err)
					}
				}
			}
		}
		name := VariantName(base+permanentItem, b.m.ID) + ".Item"
		data, err := b.g.write(name, o, like)
		if err != nil {
			return err
		}
		src, tags := b.g.source(nil, base+".Item")
		b.core.add(name, data, ownSource(src, name), tags)
		b.permanent = append(b.permanent, name)
		b.counts.PermanentItems++
	}
	ft := b.g.ts.Type(botprofiles.FeedbackClass)
	if ft == nil {
		return errors.New("modc: no " + botprofiles.FeedbackClass + " table")
	}
	for _, d := range permanentRefusals {
		d.Name = VariantName(d.Name, b.m.ID)
		data, err := b.g.ts.Write(ft, botprofiles.FeedbackValue(d), assetdata.WriteOptions{})
		if err != nil {
			return err
		}
		b.core.add(d.Name+"."+botprofiles.FeedbackClass, data, botprofiles.FeedbackSource(d.Name), nil)
	}
	return nil
}

// permanentSet appends the six entries to a shop's set.
func (b *builder) permanentSet(set *assetdata.Object) error {
	if len(b.permanent) == 0 {
		return nil
	}
	list, _ := mustGet(set, "Item").([]any)
	if n := len(list) + len(b.permanent); n > maxSetItems {
		return fault(RuleBuildLimit, fmt.Errorf("the shop would have %d entries with the permanent stats, more than %d", n,
			maxSetItems))
	}
	for _, n := range b.permanent {
		e := assetdata.NewObject()
		e.Set("asset", n)
		list = append(list, e)
	}
	set.Set("Item", list)
	return nil
}

// permanentPairs names the carriers of the six counts, two entries each in PermanentBasics' order.
func permanentPairs() []string {
	var out []string
	for i := 0; i+1 < len(PermanentBasics); i += 2 {
		out = append(out, PermanentBasics[i]+PermanentBasics[i+1])
	}
	return out
}

// permanentScriptBases are the scripts' names before the mod's suffix: the description, the buff bar's, then the counts'
// carriers. The package and the check for names the game holds both take them from here.
func permanentScriptBases() []string {
	out := []string{permanentText, permanentTotal}
	for _, n := range permanentPairs() {
		out = append(out, permanentTotal+"_"+n)
	}
	return out
}

// PermanentScripts are the names of a mod's permanent stats' scripts.
func PermanentScripts(id string) []string {
	var out []string
	for _, n := range permanentScriptBases() {
		out = append(out, VariantName(n, id))
	}
	return out
}

// permanentSource is a script's source: a template of permanent_scripts with the mod's suffix, ASCII with LF line ends on
// every system.
func permanentSource(file, pair, id string) ([]byte, error) {
	b, err := permanentSources.ReadFile("permanent_scripts/" + file + ".lua")
	if err != nil {
		return nil, err
	}
	b = bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
	most := PermanentMaxCount
	if pair != "" {
		most = PermanentMaxCarried
	}
	s := strings.NewReplacer("@MOD@", VariantSep+id, "@PAIR@", pair, "@MAX@", strconv.Itoa(most)).Replace(string(b))
	for i := 0; i < len(s); i++ {
		if c := s[i]; c >= 0x80 || (c < 0x20 && c != '\n') {
			return nil, fmt.Errorf("modc: %s.lua: byte 0x%02X at %d is not printable ASCII", file, c, i)
		}
	}
	return []byte(s), nil
}

// permanentPackage is the mod's extra file with the scripts (ok false: the mod sells no permanent stats).
func permanentPackage(m *Mod) (x ExtraFile, ok bool, err error) {
	if m.permanent() == nil {
		return ExtraFile{}, false, nil
	}
	names := PermanentScripts(m.ID)
	files := []string{"text", "total"}
	pairs := []string{"", ""}
	for _, n := range permanentPairs() {
		files, pairs = append(files, "count"), append(pairs, n)
	}
	var entries []dbpf.NewEntry
	for i, n := range names {
		src, err := permanentSource(files[i], pairs[i], m.ID)
		if err != nil {
			return ExtraFile{}, false, err
		}
		entries = append(entries, dbpf.NewEntry{Type: ScriptType, Group: permanentGroup, Instance: uint64(ScriptKey(n)), Data: src})
	}
	data := dbpf.WritePackage(entries)
	if err := dbpf.CheckRoundTrip(data, entries); err != nil {
		return ExtraFile{}, false, fmt.Errorf("modc: the permanent stats' package: %w", err)
	}
	return ExtraFile{Rel: gameDataDir + "/" + ScriptPackagePrefix + m.ID + permanentPart + ScriptPackageSuffix, Data: data}, true, nil
}

// checkPermanent refuses a mod whose permanent stats' scripts have a name or key the game holds (the mod's id chooses
// them).
func (g *GameScripts) checkPermanent(m *Mod) error {
	x, ok, err := permanentPackage(m)
	if err != nil || !ok {
		return err
	}
	p, err := dbpf.Parse(x.Data)
	if err != nil {
		return err
	}
	var entries []dbpf.NewEntry
	for _, e := range p.Entries {
		entries = append(entries, dbpf.NewEntry{Type: e.Type, Group: e.Group, Instance: e.Instance})
	}
	return fault(RuleBuildScriptKey, g.checkNames(entries, permanentScriptBases(), m.ID))
}
