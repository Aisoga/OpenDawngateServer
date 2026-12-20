// Package modctest writes a made-up game copy for the tests of the mods' variant compiler (setup/modc) and of the
// setup's mod steps: synthgame's folder (the setup tests' made-up build) with an AssetData.snap that also holds a
// tuning level (SM_Map_v5's Level and its three tuning assets), two shapers a player picks (PC_Alpha with two skins
// and their Doll ghosts, PC_Doll with its default skin only), a testing-only one, their collection items, a shop of
// four stat items, a spell and a consumable with Alpha's recommended build, the catalog entries, LevelFiles.snap with SM_Map_v5's two tag files, and a ServerData.package with the made-up shapers'
// ability scripts (scripts.go). Nothing in it comes from the game.
package modctest

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"dawngate/server/internal/setup/archive"
	"dawngate/server/internal/setup/assetdata"
	"dawngate/server/internal/setup/botprofiles"
	"dawngate/server/internal/setup/testgame"
	"dawngate/server/internal/setup/testgame/synthgame"
)

// LevelFiles is the made-up archive with SM_Map_v5's tag files.
const LevelFiles = "LevelFiles.snap"

// The made-up shapers' numbers (the tests compare the variants with them).
const (
	AlphaBaseHealth = 450
	AlphaPerLevel   = 67
	AlphaPower      = 5
	AlphaSpeed      = 3.4
	DollBaseHealth  = 500
	DollPerLevel    = 70

	BasicPrice     = 400
	AdvancedPrice  = 900
	LegendaryPrice = 2100
)

func obj(kv ...any) *assetdata.Object {
	o := assetdata.NewObject()
	for i := 0; i < len(kv); i += 2 {
		o.Set(kv[i].(string), kv[i+1])
	}
	return o
}

type asset struct {
	name   string
	o      *assetdata.Object
	source string
	tags   []string
}

// assets are the made-up records, in the archive's order.
func assets() []asset {
	f := func(v float64) any { return float32(v) }
	var levels []any
	for i := 0; i <= 20; i++ {
		pts := uint64(1)
		if i == 0 || i == 10 || i == 20 {
			pts = 0
		}
		levels = append(levels, obj("xpRequired", f(float64(i*100)), "abilityPointsGranted", pts,
			"spellPointsGranted", uint64(0)))
	}
	noun := func(pc, ca, parent, skinName, item string) *assetdata.Object {
		return obj("nounType", "creature", "playerClassData", pc, "classAttributeData", ca, "collectionItem", item,
			"skinName", skinName, "parentNoun", parent, "modelPath", "Heroes/made/made.bmdl")
	}
	ref := func(names ...string) []any {
		var out []any
		for _, n := range names {
			out = append(out, obj("asset", n+".Item"))
		}
		return out
	}
	stat := func(tier string, cost uint64, power float64, from, into []any) *assetdata.Object {
		return obj("Category", "Stat", "Tier", tier, "ItemCost", cost, "SellPercent", f(0.5), "StackCount", uint64(1),
			"Attribute", []any{obj("id", "Power", "value", f(power)), obj("id", "Haste", "value", f(2))},
			"UpgradesFrom", from, "UpgradesInto", into)
	}
	return []asset{
		{"Basic_Test.Item", stat("Basic", BasicPrice, 5, ref(), ref("Advanced_Test")), "Items/Basic_Test.Item", nil},
		{"Basic_Other.Item", stat("Basic", BasicPrice, 6, ref(), ref("Advanced_Test")), "Items/Basic_Other.Item", nil},
		{"Advanced_Test.Item", stat("Advanced", AdvancedPrice, 15, ref("Basic_Test", "Basic_Other"), ref("Legendary_Test")),
			"Items/Advanced_Test.Item", nil},
		{"Legendary_Test.Item", stat("Legendary", LegendaryPrice, 40, ref("Advanced_Test"), ref()),
			"Items/Legendary_Test.Item", nil},
		{"Consumable_Test.Item", obj("Category", "Consumable", "ItemCost", uint64(40), "Consumable", true, "StackCount",
			uint64(5)), "Items/Consumable_Test.Item", nil},
		{"Spell_Test.Item", obj("Category", "Ability"), "Items/Spell_Test.Item", nil},
		{"Made_Up.ItemSet", obj("Item", ref("Spell_Test", "Consumable_Test", "Basic_Test", "Legendary_Test", "Advanced_Test",
			"Basic_Other")), "Items/Made_Up.ItemSet", nil},
		{"RecommendedItemBuild_Alpha.ItemBuild", obj("category", []any{
			obj("item", ref("Basic_Test", "Consumable_Test"), "name", "Items!0x00000001"),
			obj("item", ref("Legendary_Test"), "name", "Items!0x00000002")}),
			"Items/RecommendedItemBuild_Alpha.ItemBuild", nil},
		{"SM_Map_v5.Level", obj("levelSize", []any{f(500), f(500)}, "navMeshPathPlayer",
			"levels/SM_Map_v5/SM_Map_v5_Player.bfx", "tagMap", "images/32bit/SM_Map_v5_Tags.tga",
			"activeItems", "Made_Up.ItemSet", "levelUpTuning", "Tuning.LevelUpTuning", "rewardsTuning",
			"Tuning.RewardsTuning", "gameplayTuning", "Tuning.LevelGameplayTuning"), "Levels/SM_Map_v5/SM_Map_v5.Level", nil},
		{"Tuning.LevelUpTuning", obj("Level", levels, "maxAbilityRank", uint64(5), "maxUltimateRank", uint64(3),
			"abilityRankFrequency", uint64(2), "ultimateRankFrequency", uint64(5)), "Tuning/Tuning.LevelUpTuning", nil},
		{"Tuning.LevelGameplayTuning", obj("deathTimeBase", f(15), "deathTimePerLevel", f(0.5), "minionSpawnDelay1",
			f(60), "minionSpawnInterval1", f(30)), "Tuning/Tuning.LevelGameplayTuning", nil},
		{"Tuning.RewardsTuning", obj("startingGold", f(500), "passiveGold", f(100)), "Tuning/Tuning.RewardsTuning", nil},
		{"PC_Alpha.PlayerClass", obj("basicAbility", "ability_Alpha_Basic", "specialAbility1", "ability_Alpha_Q",
			"specialAbility2", "ability_Alpha_W", "specialAbility3", "ability_Alpha_E", "specialAbility4", "ability_Alpha_R",
			"passiveAbility", "modifier_Alpha_Passive"), "Heroes/alpha/PC_Alpha.PlayerClass", nil},
		{"PC_Alpha.ClassAttributes", obj("baseHealth", f(AlphaBaseHealth), "healthPerLevel", f(AlphaPerLevel),
			"basePower", f(AlphaPower), "baseMovementSpeed", f(AlphaSpeed)), "Heroes/alpha/PC_Alpha.ClassAttributes", nil},
		{"PC_Alpha.Noun", obj("nounType", "creature", "playerClassData", "PC_Alpha.PlayerClass", "classAttributeData",
			"PC_Alpha.ClassAttributes", "skin", []any{"alpha.Noun", "alpha_nine.Noun"}, "recommendedItems",
			[]any{obj("build", "RecommendedItemBuild_Alpha.ItemBuild")}), "Heroes/alpha/PC_Alpha.Noun",
			[]string{"pc"}},
		{"alpha.Noun", noun("PC_Alpha.PlayerClass", "PC_Alpha.ClassAttributes", "PC_Alpha.Noun", "alpha_default",
			"alpha.CollectionItem"), "Heroes/alpha/models/alpha.Noun", []string{"pc", "creature", "skin"}},
		{"alpha_nine.Noun", noun("PC_Alpha.PlayerClass", "PC_Alpha.ClassAttributes", "PC_Alpha.Noun", "alpha_nine",
			"alpha_nine.CollectionItem"), "Heroes/alpha/nine/models/alpha_nine.Noun", []string{"pc", "creature", "skin"}},
		{"alpha_DollGhost.Noun", obj("nounType", "creature", "modelPath", "Heroes/made/ghost.bmdl"),
			"Heroes/alpha/models/alpha_DollGhost.Noun", []string{"creature", "npc"}},
		{"alpha_nine_DollGhost.Noun", obj("nounType", "creature", "modelPath", "Heroes/made/ghost9.bmdl"),
			"Heroes/alpha/nine/models/alpha_nine_DollGhost.Noun", []string{"creature", "npc"}},
		{"alpha.CollectionItem", obj("type", "shaper", "catalogID", uint64(0x10600001), "parentAsset", "alpha.Noun",
			"longName", "Alpha!0x00000001"), "Collection/alpha.CollectionItem", nil},
		{"alpha_nine.CollectionItem", obj("type", "shaper skin", "catalogID", uint64(0x10600002), "parentAsset",
			"alpha_nine.Noun", "longName", "alpha_nine!0x00000001", "shortName", "alpha_nine!0x00000002",
			"descriptionString", "alpha_nine!0x00000003"), "Collection/alpha_nine.CollectionItem", []string{"alpha"}},
		{"PC_Doll.PlayerClass", obj("basicAbility", "ability_Doll_Basic", "specialAbility1", "ability_Doll_Q"),
			"Heroes/doll/PC_Doll.PlayerClass", nil},
		{"PC_Doll.ClassAttributes", obj("baseHealth", f(DollBaseHealth), "healthPerLevel", f(DollPerLevel),
			"basePower", f(4)), "Heroes/doll/PC_Doll.ClassAttributes", nil},
		{"PC_Doll.Noun", obj("nounType", "creature", "playerClassData", "PC_Doll.PlayerClass", "skin",
			[]any{"doll.noun"}), "Heroes/doll/PC_Doll.Noun", []string{"pc"}},
		{"doll.Noun", noun("PC_Doll.PlayerClass", "PC_Doll.ClassAttributes", "PC_Doll.Noun", "doll_default",
			"doll.CollectionItem"), "Heroes/doll/models/doll.Noun", []string{"pc", "creature", "skin"}},
		{"doll.CollectionItem", obj("type", "shaper", "catalogID", uint64(0x10600003), "parentAsset", "doll.Noun",
			"longName", "Doll!0x00000001"), "Collection/doll.CollectionItem", nil},
		{"PC_Proto.PlayerClass", obj("testingOnly", true), "Heroes/proto/PC_Proto.PlayerClass", nil},
		{"PC_Proto.ClassAttributes", obj("baseHealth", f(100)), "Heroes/proto/PC_Proto.ClassAttributes", nil},
		{"proto.Noun", noun("PC_Proto.PlayerClass", "PC_Proto.ClassAttributes", "", "proto_default", ""),
			"Heroes/proto/proto.Noun", []string{"pc", "creature", "skin"}},
		{"proto.CollectionItem", obj("type", "shaper", "catalogID", uint64(0x10600004), "parentAsset", "proto.Noun"),
			"Collection/proto.CollectionItem", nil},
	}
}

// basics are made-up records with the names of the game's six Basic items (the permanent stats' tests), each with one
// stat, an icon and a passive; the made-up shop doesn't sell them.
func basics() []asset {
	var out []asset
	for i, n := range []string{"Life", "Resilience", "Will", "Power", "Time", "Hunger"} {
		name := "Basic_" + n + ".Item"
		out = append(out, asset{name, obj("Category", "Stat", "Tier", "Basic", "ItemCost", uint64(BasicPrice), "SellPercent",
			float32(0.5), "Name", "Items!0x00000003", "IconSmall", "UI/made/"+n+".dds", "IconLarge", "UI/made/"+n+".dds",
			"StackCount", uint64(1), "Attribute", []any{obj("id", "Power", "value", float32(i+1))}, "Passive",
			[]any{obj("PassiveModifier", "modifier_Made_"+n, "PassiveModifierRank", uint64(1))}, "UpgradesInto",
			[]any{obj("asset", "Advanced_Test.Item")}), "Items/" + name, nil})
	}
	return out
}

// AssetData is the made-up AssetData.snap: synthgame's files without its raw SM_Map_v5 Level, with the made-up
// records and the catalog listing them after synthgame's.
func AssetData() ([]byte, error) { return assetData(assets()) }

func assetData(records []asset) ([]byte, error) {
	ts, err := assetdata.Embedded()
	if err != nil {
		return nil, err
	}
	base, err := synthgame.Files(ts)
	if err != nil {
		return nil, err
	}
	var files []testgame.SnapFile
	var cat []byte
	for _, f := range base {
		switch f.Name {
		case "AssetData/Binary/SM_Map_v5.Level.bin":
		case botprofiles.Catalog:
			cat = f.Data
		default:
			files = append(files, f)
		}
	}
	src := botprofiles.CatalogSource{Name: "made up"}
	for _, a := range records {
		class := a.name[strings.LastIndex(a.name, ".")+1:]
		b, err := ts.Write(ts.Type(class), a.o, assetdata.WriteOptions{})
		if err != nil {
			return nil, fmt.Errorf("modctest: %s: %w", a.name, err)
		}
		if _, err := ts.ParseExact(ts.Type(class), b); err != nil {
			return nil, fmt.Errorf("modctest: %s doesn't read back: %w", a.name, err)
		}
		files = append(files, testgame.SnapFile{Name: "AssetData/Binary/" + a.name + ".bin", Data: b})
		src.Entries = append(src.Entries, botprofiles.CatalogEntry{Name: a.name, Source: a.source, Tags: a.tags})
	}
	merged, err := botprofiles.MergeCatalog(cat, []botprofiles.CatalogSource{src})
	if err != nil {
		return nil, err
	}
	files = append(files, testgame.SnapFile{Name: botprofiles.Catalog, Data: merged})
	return testgame.Snap(files), nil
}

// TagImage and Tags are SM_Map_v5's made-up tag files.
var (
	TagImage = []byte("made-up tag image of SM_Map_v5")
	Tags     = []byte("made-up tags of SM_Map_v5")
)

// Manifest is the manifest of a made-up copy's files (every one the build's, as the setup's checks want them), for a
// setup run on the copy (setup.Setup.Manifest).
func Manifest(dir string) (*archive.Manifest, error) {
	var files []archive.File
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		h := sha256.Sum256(b)
		files = append(files, archive.File{Path: archive.Top + "/" + filepath.ToSlash(rel), Size: int64(len(b)),
			SHA256: hex.EncodeToString(h[:])})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return archive.NewManifest(files), nil
}

// Write makes a made-up copy in dir (dir\game\Data\...): synthgame's folder, the made-up AssetData.snap,
// LevelFiles.snap and ServerData.package (the made-up ability scripts, scripts.go).
func Write(dir string) error { return write(dir, assets()) }

// WriteBasics is Write with six more records: items with the names of the game's Basic items.
func WriteBasics(dir string) error { return write(dir, append(assets(), basics()...)) }

func write(dir string, records []asset) error {
	if err := synthgame.Write(dir); err != nil {
		return err
	}
	ad, err := assetData(records)
	if err != nil {
		return err
	}
	data := filepath.Join(dir, "game", "Data")
	if err := os.WriteFile(filepath.Join(data, "AssetData.snap"), ad, 0o644); err != nil {
		return err
	}
	lf := testgame.Snap([]testgame.SnapFile{{Name: "images/32bit/SM_Map_v5_Tags.tga", Data: TagImage},
		{Name: "levels/SM_Map_v5/SM_Map_v5.tags", Data: Tags}})
	if err := os.WriteFile(filepath.Join(data, LevelFiles), lf, 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(data, ServerData), ServerDataPackage(), 0o644)
}
