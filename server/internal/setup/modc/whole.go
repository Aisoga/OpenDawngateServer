package modc

import (
	"errors"
	"fmt"
	"path"
	"sort"
)

// The whole build (MODGLUE): one mod's ability scripts (MOD3, GameScripts.Build) plugged into the variant compiler
// (MOD2, Build).

// BuildRules are the findings only a build on a copy gives (Check has no game files), in modc rules' table after
// Rules: the ability scripts', the variant compiler's and the copy's set's (BuildSet) that the setup logs as warnings
// or reports with a SKIPPED line. Rules, RulesIDs and BuildRules are the one table of every id a finding can carry:
// TestRuleTableCoversFindings reads this package's sources and fails on a finding whose id isn't in it.
var BuildRules = []Rule{
	{RuleShapersUnknown, "an edit names a shaper the copy doesn't have (an error: the mod is left out)"},
	{RuleSkinsUnbuilt, "a warning: this version doesn't build a mod's bundled skins (they are left out)"},
	{RuleItemsUnknown, "an item the copy has no stat item for, or a stat the item lacks in the game (an error: the mod is left out)"},
	{RuleItemsPriceTree, "a component costs more than an item built from it, with the mod's and the game's prices (an error: the mod is left out)"},
	{RuleItemsPriceStep, "a warning: stat item prices of the game that are no multiples of the mod's vim per power level"},
	{RuleExceptionUnused, "a warning: an exception settles nothing (a keep on a table the rule leaves, or a script no shaper starts)"},
	{RuleExceptionUnknown, "a warning: an exception names no script of the game, or no number table of its script"},
	{RuleNumberUnknown, "an entry of abilities.numbers names no script of the game, one no shaper starts, or no single number of its " +
		"script (an error)"},
	{RuleNumberRange, fmt.Sprintf("an entry of abilities.numbers has a value outside a quarter to %v times the game's (an error)", RangeFactor)},
	{RuleNumberRefused, "an entry of abilities.numbers sets a number that can't be changed: it is 0 in the game, counts things, " +
		"switches something, or isn't shown to do anything (an error; the reason is in the finding)"},
	{RuleOutsideReference, "a warning: a script no shaper starts names a script with a variant (it keeps naming the base)"},
	{RuleBuildShipped, "a record or file the build writes is the game's own, is written twice or lacks the mod's name (an error)"},
	{RuleBuildSuffix, "a file of the game already ends in the mod's _mod_<id> (an error: rename the mod)"},
	{RuleBuildBundled, "a bundled map has the name of a map the copy or another mod already has (an error)"},
	{RuleBuildLimit, "over a limit of one mod's build: Levels, Nouns, bytes, extra files (an error)"},
	{RuleBuildExtra, "an extra file's name, or one given twice: the compiler's own check, a mod can't cause it (an error)"},
	{RuleBuildMaps, "the mod may be played on no map of the copy (an error)"},
	{RuleBuildCollision, "a variant's catalog id is another installed mod's or a custom skin's (an error: rename the mod)"},
	{RuleBuildIDCollision, "an asset id (FNV-1 of name.class, how the client finds a record) the game, the copy's maps, skins, " +
		"bot profiles or rules texts, or another installed mod already has (an error: rename the mod or the map)"},
	{RuleBuildScriptKey, "a script package key or script id the game, another installed mod or a leftover mod package " +
		"already has (an error: rename the mod)"},
	{RuleBuildPath, "a file the build writes has the path key (FNV-1 of the lower-cased path, how the game's depot finds a " +
		"file) of a shipped file, of another archive of the copy or of another installed mod's file (an error: rename the mod or the map)"},
	{RuleBuildFailed, "the mod's content can't be compiled on this copy: a bundled map's build, the rules or the " +
		"levelling on a tuning, a number a chunk or a record can't hold (an error)"},
}

// NeedsScripts says whether a mod's whole build needs the copy's game scripts (OpenGameScripts): it has an
// abilities block, or permanent stats, whose scripts' names the game must not hold.
func NeedsScripts(m *Mod) bool { return m != nil && (m.Abilities != nil || m.permanent() != nil) }

// errNoScripts is BuildMod's answer to a mod with an abilities block and no game scripts.
var errNoScripts = errors.New("modc: the mod has an abilities block or permanent stats and the build was given no game scripts (OpenGameScripts)")

// BuildMod is one mod's whole build on one copy: the one entry point through which every machine builds a mod (the
// setup's install on a player's and a match host's copy, the lanes' mapsetup, MOD6's verifier), so a client and
// its host can't build a mod differently.
//
// A mod with an abilities block (NeedsScripts) builds its ability scripts first (gs.Build, gs the copy's
// OpenGameScripts). Then the variant compiler (Build) runs with ScriptVariant as its PlayerClass hook and, when there
// are variants, their Lua package as its extra file game/Data/DG_Mod_<id>.package, so the version covers the
// package and the manifest lists it. An error among the scripts' findings (an entry of abilities.numbers the game's
// scripts refuse) builds nothing. The scripts' findings (abilities.exception-unused, abilities.exception-unknown,
// abilities.outside-reference) follow Build's in Built.Findings. ServerData.package joins Built.Reads.
//
// A mod with permanent stats has its scripts' names checked against the game's (checkPermanent); their package is Build's.
//
// A mod with neither is Build with no options, byte for byte (gs is not read and may be nil; sb is
// nil). err is a fault of the copy's files or of this code, as Build's and GameScripts.Build's.
func BuildMod(m *Mod, g *Game, gs *GameScripts) (built *Built, sb *ScriptBuild, err error) {
	if !NeedsScripts(m) {
		built, err = Build(m, g, Options{})
		return built, nil, err
	}
	if gs == nil {
		return nil, nil, errNoScripts
	}
	if sb, err = gs.Build(m); err != nil {
		if f, ok := asFault(err); ok { // MODFIX2: the mod's content: its finding, no build
			return failedBuild(m, nil, Counts{}, f), nil, nil
		}
		return nil, nil, err
	}
	if Errors(sb.Findings) > 0 { // MODED2: a single number that can't be set
		return &Built{ID: m.ID, Title: m.Title, NeedsRankGate: m.NeedsRankGate(), Findings: sb.Findings}, nil, nil
	}
	if err = gs.checkPermanent(m); err != nil {
		if f, ok := asFault(err); ok {
			return failedBuild(m, nil, Counts{}, f), nil, nil
		}
		return nil, nil, err
	}
	opt := Options{Scripts: sb.ScriptVariant}
	if len(sb.Package) > 0 {
		opt.Extra = []ExtraFile{{Rel: path.Join(gameDataDir, sb.PackageName), Data: sb.Package}}
	}
	if built, err = Build(m, g, opt); err != nil {
		return nil, nil, err
	}
	built.Findings = append(built.Findings, sb.Findings...)
	if Errors(built.Findings) == 0 {
		built.Reads = append(built.Reads, path.Base(serverDataPath))
		sort.Strings(built.Reads)
	}
	return built, sb, nil
}

// BuildModSet is BuildSet with every mod built by BuildMod: the copy's mods for its shared archive and its game\Data
// (gs: the copy's OpenGameScripts; nil only when no package NeedsScripts).
func BuildModSet(pkgs []Package, g *Game, gs *GameScripts) ([]*Built, []Left, error) {
	var disk map[[3]uint64]string
	if gs != nil { // MODFIX2 R6: the copy's mod packages of no mod in the set, while they are on disk
		var ids []string
		for _, p := range pkgs {
			ids = append(ids, p.Mod.ID)
		}
		disk = gs.LeftoverKeys(ids)
	}
	return buildSet(pkgs, g, disk, func(m *Mod) (*Built, error) {
		b, _, err := BuildMod(m, g, gs)
		return b, err
	})
}
