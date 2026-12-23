package modc

import (
	"bytes"
	"fmt"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"dawngate/server/internal/setup/mapc"
	"dawngate/server/internal/setup/skinc"
)

// Finding is one failed rule: its id, error (the mod is refused) or warning, where in the folder or mod.json it is
// (a path such as "levelling.points[4]" or "maps/TM_Own"; empty for the whole mod), and the message.
type Finding struct {
	Rule     string `json:"rule"`
	Severity string `json:"severity"`
	Path     string `json:"path,omitempty"`
	Message  string `json:"message"`
}

// Severities.
const (
	Error   = "error"
	Warning = "warning"
)

func (f Finding) String() string {
	s := f.Severity + " " + f.Rule
	if f.Path != "" {
		s += " (" + f.Path + ")"
	}
	return s + ": " + f.Message
}

// Report is Check's result.
type Report struct {
	Mod           string    `json:"mod"`
	OK            bool      `json:"ok"` // no error
	NeedsRankGate bool      `json:"needsRankGate"`
	Findings      []Finding `json:"findings"`
}

// Errors counts the error findings.
func (r *Report) Errors() int {
	n := 0
	for _, f := range r.Findings {
		if f.Severity == Error {
			n++
		}
	}
	return n
}

// The rules' ids (modc rules lists them with their texts). Each has a failing fixture in
// server/testdata/mods/bad/<id>/ (TestBadFixtures). The rules block's checks keep mapc's ids (rules.*, RulesIDs).
const (
	RuleJSON      = "mod.json"      // mod.json missing, not strict JSON, an unknown member, a wrong type, over 1 MB
	RuleFormat    = "mod.format"    // format isn't 1
	RuleID        = "mod.id"        // the id's syntax, or it differs from the folder's name
	RuleText      = "mod.text"      // the title or the description: length, control characters
	RuleInterface = "mod.interface" // the interface version this modc can't build
	RuleFiles     = "mod.files"     // a file or folder the format doesn't know
	RuleCard      = "mod.card"      // card.png: not a PNG, too big, a side outside 64-1024
	RuleSkins     = "mod.skins"     // a bundled skin fails skinc's own checks
	RuleLimit     = "mod.limit"     // over a count or size the package may have (MODFIX2: checked before anything is compiled)
	RuleNumber    = "mod.number"    // a number of mod.json that isn't finite or doesn't fit a float32 (MODFIX2)

	RuleMapsMode     = "maps.mode"     // the maps block: "all", "own" (with bundled maps) or a non-empty list
	RuleMapsName     = "maps.name"     // a listed map tag or name: syntax, twice
	RuleMapsCheck    = "maps.check"    // a bundled map fails mapc's own checks, or its folder isn't its name
	RuleMapsReserved = "maps.reserved" // a bundled map's name holds _mod_ (the variants' marker, MODFIX2)

	RuleLevellingRanks    = "levelling.ranks"    // a rank count outside 1-8
	RuleLevellingGate     = "levelling.gate"     // the gate's numbers outside their range, a top rank opening after level 20
	RuleLevellingUltimate = "levelling.ultimate" // the ultimate's levels: range, order, count, not expressible by rankgate
	RuleLevellingStart    = "levelling.start"    // a start rank outside 0..ranks or above its level-1 cap
	RuleLevellingPoints   = "levelling.points"   // 20 numbers 0-3, each spendable when granted, the sum = the ranks' need

	RuleShapersHealth   = "shapers.health"   // level1 missing or outside 0.5-3, sameAt outside 2-20, a growth below 0
	RuleShapersMember   = "shapers.member"   // an edit's member unknown or not supported in this version
	RuleShapersEdit     = "shapers.edit"     // an edit without exactly one of set/scale, a value out of range, a bad selector
	RuleShapersConflict = "shapers.conflict" // two edits of one member for one shaper, a health member edited beside health
	RuleShapersRange    = "shapers.range"    // a member's value outside the range a working shaper has (MODFIX2, ranges.go)

	RuleAbilitiesResample  = "abilities.resample"  // a rule other than "linear"; a warning when nothing is resampled
	RuleAbilitiesException = "abilities.exception" // an exception's names, values or keep, or one table twice

	RuleNumberBad   = "abilities.number"       // a single number's names or value
	RuleNumberTwice = "abilities.number-twice" // one single number set twice
	RuleNumberTable = "abilities.number-table" // a single number that is a table: an exception sets it (the build's too)
)

// Rule is one rule's row of the reference table.
type Rule struct{ ID, Text string }

// Rules is modc's rules' table (modc rules prints it); the rules block's are mapc's (RulesIDs).
var Rules = []Rule{
	{RuleJSON, "mod.json exists, is one strict JSON object (no unknown member, the right types) of at most 1 MB"},
	{RuleFormat, "format is 1"},
	{RuleID, "id is the folder's name: a-z, 0-9 and _, 2-24 characters, without _mod_ and not starting mod_"},
	{RuleText, "title 1-24 characters, description at most 200, no control characters"},
	{RuleInterface, fmt.Sprintf("interface, when given, is 1 to %d (this modc's)", Interface)},
	{RuleFiles, "the folder holds only mod.json, card.png, maps/<Name>/ (with map.json) and skins/<name>/"},
	{RuleCard, "card.png is a PNG of at most 512 KB, 64-1024 pixels a side"},
	{RuleSkins, "every bundled skin passes skinc's own checks (skinc.Load)"},
	{RuleLimit, fmt.Sprintf("at most %d bundled maps, %d bundled skins, %d files and %d MB in the folder, %d exceptions, "+
		"%d single numbers, %d edits, %d listed maps, %d items: checked before anything else is read", MaxBundledMaps, MaxBundledSkins,
		MaxPackageFiles, MaxPackageBytes>>20, MaxExceptions, MaxNumbers, MaxEdits, MaxMapList, MaxItems)},
	{RuleNumber, "every number in mod.json is finite and fits a float32 (at most 3.4e38 either way)"},
	{RuleMapsMode, `maps is "all", "own" (the mod bundles maps) or a non-empty list`},
	{RuleMapsName, "a listed map is a tag (a-z, 0-9) or a Level name (A-Z, a-z, 0-9, _), at most 80, once"},
	{RuleMapsCheck, "every bundled map passes mapc's own checks (mapc.ReadFolder) and its folder is its name"},
	{RuleMapsReserved, "a bundled map's name doesn't hold _mod_ (the marker of the mods' variant names), in any case"},
	{RuleLevellingRanks, "abilityRanks and ultimateRanks are 1-8 (the engine's 8 slots)"},
	{RuleLevellingGate, "gate.k is 1-20 and gate.every 1-20; Q/W/E's top rank opens by level 20"},
	{RuleLevellingUltimate, "ultimateLevels rise within 1-20, their count is ultimateRanks minus R's start rank, and rankgate can express them"},
	{RuleLevellingStart, "a start rank is 0 to its rank count and open at level 1 (R's too: the game's cap for R by points is 0 until level 6)"},
	{RuleLevellingPoints, "points are 20 numbers 0-3 (the match host's); every point can be spent at the level it is granted; they sum to the ranks' need (fewer: a warning)"},
	{RuleShapersHealth, "health.level1 is 0.5-3, health.sameAt 2-20; a warning when a shipped shaper's growth would fall below 0"},
	{RuleShapersMember, "an edit's member is a ClassAttributes number this version supports"},
	{RuleShapersEdit, `an edit has exactly one of set (-100000..100000) and scale (0..100); shapers is "all" or a list of names (a-z, 0-9, _)`},
	{RuleShapersConflict, "a member is edited once per shaper; baseHealth and healthPerLevel not beside health"},
	{RuleShapersRange, "a set value, or a scale applied to every shipped shaper's value, stays in the member's range " +
		"(the table in docs/development/mod-packages.md); the health block keeps max health at or above the baseHealth " +
		"range's floor at every level 1-20"},
	{RuleAbilitiesResample, `resample is "linear"; a warning when the ranks are classic's and the block sets nothing (nothing to resample)`},
	{RuleAbilitiesException, "an exception names a script and a table and has values (1-8) or keep true, not both; a table once"},
	{RuleNumberBad, "an entry of abilities.numbers names a script and a number and has a value, which isn't 0"},
	{RuleNumberTwice, "a script's single number is set once"},
	{RuleNumberTable, "abilities.numbers sets the numbers a script holds once; one it holds as a table (one a rank) is set by " +
		"abilities.exceptions, never by both (an error, also of the build)"},
	{RuleNeedsInterface, fmt.Sprintf("a mod with an economy or an items block states interface %d or more, one whose "+
		"economy.xp states minions or workers interface %d, one with abilities.numbers interface %d", BlocksInterface,
		XPInterface, NumbersInterface)},
	{RuleEconomyEmpty, "the economy block and its xp, when given, state something"},
	{RuleEconomyXP, "xp.majorCamps, xp.otherCamps, xp.minions, xp.workers and xp.takedowns are factors of 0-10"},
	{RuleEconomyDeath, "deathTimer has shorterBy (1-120 s), until and gone (minutes, 0-90); gone is not before until"},
	{RuleEconomySpeed, "baseSpeed has bonus (0.01-2, 0.5 is +50%), fade and guardian (0-60 s)"},
	{RuleEconomyPower, "powerLevel.vim is 50-5000"},
	{RuleEconomyVim, "takedownVim has base, min and max (0-5000, min at most max), perLevelAbove and perLevelBelow (0-500) " +
		"and shutdown (1-200 levels), and needs powerLevel"},
	{RulePermanent, "permanentStats.price is 1-20000; a warning when it is no multiple of the vim per power level; its stats " +
		"name entries (Life, Resilience, Will, Power, Time, Hunger), each with stats as an item's"},
	{RuleItemsItem, "an items entry names a stat item (Basic_, Advanced_ or Legendary_) and has a price, stats or both; the list isn't empty"},
	{RuleItemsPrice, "an item's price is 1-20000; a warning when it is no multiple of the vim per power level"},
	{RuleItemsStats, "an item's stat is one the game's items have, above 0 and at most 4 times the highest shipped item's"},
	{RuleItemsTwice, "an item is changed once"},
}

// RulesIDs are the rules block's ids, mapc's own (mapc/rules.go).
var RulesIDs = []string{"rules.victory", "rules.start-level", "rules.respawn", "rules.minions", "rules.gold", "rules.xp",
	"rules.bindings", "rules.wells", "rules.surrender", "rules.lobby-preset"}

// The limits.
const (
	MinIDLen, MaxIDLen = 2, 24
	MaxTitle           = 24
	MaxDescription     = 200
	MaxCardBytes       = 512 << 10
	MinCardSide        = 64
	MaxCardSide        = 1024
	MaxGateK           = 20
	MaxGateEvery       = 20
	MaxPointsALevel    = 3 // the match host's (MODFIX2 R10: schedule.h's CheckLevelling)
	MinHealthFactor    = 0.5
	MaxHealthFactor    = 3.0
	MaxSetValue        = 100000.0
	MaxScale           = 100.0
	MaxMapNameLen      = 80 // mapc's MaxNameLen
	MaxScriptLen       = 96
	MaxShaperNameLen   = 48
)

// The package's limits (MODFIX2, mod.limit): Check measures them before it reads anything else (the folder's walk stops
// at the first count past a limit; mod.json's own counts right after it reads), so no package makes the compiler do
// unbounded work on a player's PC (docs/development/mod-packages.md *The limits*).
const (
	MaxBundledMaps  = 16       // maps/<Name>/ folders
	MaxBundledSkins = 16       // skins/<name>/ folders
	MaxPackageFiles = 512      // files and folders in the whole package folder, at any depth
	MaxPackageBytes = 64 << 20 // the files' bytes together
	MaxExceptions   = 1024     // abilities.exceptions
	MaxNumbers      = 1024     // abilities.numbers
	MaxEdits        = 1024     // shapers.edits
	MaxMapList      = 64       // a maps list's entries
)

// The shipped shapers' health extremes (the wiki export: bases 440-540, growth 65-83): the health block's
// warning compares the adjusted growth with them.
const (
	shippedMaxBaseHealth = 540.0
	shippedMinGrowth     = 65.0
)

// ClassAttributesNumbers are the ClassAttributes members an edit may change in version 1: the plain numbers
// (float members of the reflection table, docs/data/assetdata_types.txt). ClassAttributesRefused are the others:
// an enum, two arrays and a count, "not supported in this version".
var (
	ClassAttributesNumbers = []string{"baseHealth", "baseResourcePoints", "baseHealthRegen", "baseResourcePointRegen",
		"baseResourcePointPercentRegen", "healthPerLevel", "resourcePointsPerLevel", "healthRegenPerLevel",
		"resourcePointRegenPerLevel", "resourcePointPercentRegenPerLevel", "basePower", "powerPerLevel", "baseHaste",
		"hastePerLevel", "baseMovementSpeed", "baseRageDecayRate", "baseRageDecayTimer", "basicReductionPerLevel",
		"abilityReductionPerLevel", "basePhysicalDamageReduction", "baseMagicalDamageReduction",
		"physicalDamageReductionPerLevel", "magicalDamageReductionPerLevel", "attackSpeedPercentPerLevel",
		"basicAttackDamagePerLevel", "deathTimeBeforeFadeOut", "healthBarOffset"}
	ClassAttributesRefused = []string{"characterResourceType", "tieredHealth", "tieredHealthPerLevel", "resourceChunks"}
)

var (
	idRE     = regexp.MustCompile(`\A[a-z0-9_]{2,24}\z`)
	tagRE    = regexp.MustCompile(`\A[a-z0-9]+\z`)
	nameRE   = regexp.MustCompile(`\A[A-Za-z0-9_]+\z`)
	shaperRE = regexp.MustCompile(`\A[a-z0-9_]+\z`)
	scriptRE = regexp.MustCompile(`\A[A-Za-z][A-Za-z0-9_]*\z`)
	fieldRE  = regexp.MustCompile(`\A[A-Za-z_][A-Za-z0-9_]*\z`)
)

type checker struct {
	m         *Mod
	dir       string
	fs        []Finding
	overLimit bool // counts found mod.json past a limit
}

func (c *checker) add(rule, sev, path, format string, args ...any) {
	c.fs = append(c.fs, Finding{Rule: rule, Severity: sev, Path: path, Message: fmt.Sprintf(format, args...)})
}

func (c *checker) errorf(rule, path, format string, args ...any) {
	c.add(rule, Error, path, format, args...)
}
func (c *checker) warnf(rule, path, format string, args ...any) {
	c.add(rule, Warning, path, format, args...)
}

// Check runs every rule on the mod folder dir: the files, card.png, mod.json and its blocks, the bundled maps and
// skins (their compilers' own checks). The mod is nil when mod.json doesn't read.
func Check(dir string) (*Report, *Mod) {
	c := &checker{dir: dir}
	folder := filepath.Base(filepath.Clean(dir))
	var m *Mod
	if c.limits() { // MODFIX2: past a limit nothing else is read
		c.files()
		var err error
		m, err = Load(dir)
		if err != nil {
			c.errorf(RuleJSON, FileName, "%s doesn't read: %v", FileName, err)
		} else if c.m = m; c.counts() {
			c.numbers()
			c.mod(folder)
			c.maps()
			c.rules()
			c.levelling()
			c.shapers()
			c.abilities()
			c.needsInterface()
			c.economy()
			c.items()
		}
		if !c.overLimit {
			c.bundledSkins()
		}
	}
	r := &Report{Mod: folder, Findings: c.fs}
	if r.Findings == nil {
		r.Findings = []Finding{}
	}
	if m != nil {
		r.Mod = m.ID
		r.NeedsRankGate = m.NeedsRankGate()
	}
	r.OK = r.Errors() == 0
	return r, m
}

// NeedsRankGate tells whether a game with the mod needs the exe patch rankgate in the client's and the host's copy:
// every mod with a levelling block (its tuning words carry rankgate's numbers; an unpatched exe caps Q/W/E at 0).
func (m *Mod) NeedsRankGate() bool { return m != nil && m.Levelling != nil }

// files: only mod.json, card.png, maps/<Name>/ with a map.json and skins/<name>/ (mod.files), card.png (mod.card).
func (c *checker) files() {
	ents, err := os.ReadDir(c.dir)
	if err != nil {
		c.errorf(RuleJSON, "", "the mod's folder can't be read: %v", err)
		return
	}
	for _, e := range ents {
		n := e.Name()
		switch {
		case n == FileName && e.Type().IsRegular():
		case n == CardName && e.Type().IsRegular():
			c.card(filepath.Join(c.dir, n))
		case (n == MapsDir || n == SkinsDir) && e.IsDir():
			subs, err := os.ReadDir(filepath.Join(c.dir, n))
			if err != nil {
				c.errorf(RuleFiles, n, "can't be read: %v", err)
				continue
			}
			for _, s := range subs {
				p := n + "/" + s.Name()
				if !s.IsDir() {
					c.errorf(RuleFiles, p, "a file in %s/: it holds only package folders", n)
					continue
				}
				if n == MapsDir {
					if _, err := os.Stat(filepath.Join(c.dir, n, s.Name(), mapc.FileName)); err != nil {
						c.errorf(RuleFiles, p, "a folder in maps/ without map.json: maps/ holds only map packages")
					}
				}
			}
		default:
			c.errorf(RuleFiles, n, "a file or folder a mod doesn't know: a mod holds only mod.json, card.png, maps/ "+
				"and skins/ (version 1 mods are declarative: no scripts, code or game files)")
		}
	}
}

// card: a PNG of at most 512 KB, 64-1024 a side (mod.card).
func (c *checker) card(path string) {
	b, err := os.ReadFile(path)
	if err != nil {
		c.errorf(RuleCard, CardName, "can't be read: %v", err)
		return
	}
	if len(b) > MaxCardBytes {
		c.errorf(RuleCard, CardName, "the card is %d KB: at most %d KB", (len(b)+1023)>>10, MaxCardBytes>>10)
		return
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		c.errorf(RuleCard, CardName, "the card isn't a PNG picture (%v)", err)
		return
	}
	if cfg.Width < MinCardSide || cfg.Height < MinCardSide || cfg.Width > MaxCardSide || cfg.Height > MaxCardSide {
		c.errorf(RuleCard, CardName, "the card is %d x %d pixels: each side %d to %d", cfg.Width, cfg.Height,
			MinCardSide, MaxCardSide)
	}
}

func hasControl(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7F || (r >= 0x80 && r < 0xA0) }) >= 0
}

// mod: format, id, texts, interface.
func (c *checker) mod(folder string) {
	m := c.m
	if m.Format == nil || *m.Format != Format {
		got := "missing"
		if m.Format != nil {
			got = fmt.Sprint(*m.Format)
		}
		c.errorf(RuleFormat, "format", "format is %s: this modc reads format %d", got, Format)
	}
	switch {
	case !idRE.MatchString(m.ID):
		c.errorf(RuleID, "id", "id %q: a-z, 0-9 and _, %d to %d characters", m.ID, MinIDLen, MaxIDLen)
	case strings.Contains(m.ID, VariantSep) || strings.HasPrefix(m.ID, "mod_"):
		c.errorf(RuleID, "id", "id %q: it may not hold %q or start \"mod_\" (the variants' names end %s<id>, which must "+
			"name one mod)", m.ID, VariantSep, VariantSep)
	case m.ID != folder:
		c.errorf(RuleID, "id", "id %q differs from the folder's name %q: a mod's folder is mods/<id>", m.ID, folder)
	}
	if n := utf8.RuneCountInString(m.Title); n == 0 || n > MaxTitle || hasControl(m.Title) ||
		strings.TrimSpace(m.Title) != m.Title {
		c.errorf(RuleText, "title", "the title (%d characters) is 1 to %d characters, without control characters or "+
			"spaces at its ends", n, MaxTitle)
	}
	if n := utf8.RuneCountInString(m.Description); n > MaxDescription || hasControl(m.Description) {
		c.errorf(RuleText, "description", "the description (%d characters) is at most %d characters, one paragraph "+
			"without control characters", n, MaxDescription)
	}
	if m.Interface != nil && (*m.Interface < 1 || *m.Interface > Interface) {
		c.errorf(RuleInterface, "interface", "interface %d: this modc builds interface 1 to %d (a newer modc may build "+
			"it)", *m.Interface, Interface)
	}
}

// maps: the block's mode and names, the bundled maps' own checks.
func (c *checker) maps() {
	m := c.m
	dir := filepath.Join(c.dir, MapsDir)
	pkgs, errs := mapc.ReadFolder(dir)
	for _, err := range errs {
		c.errorf(RuleMapsCheck, MapsDir, "a bundled map fails its own checks: %v", err)
	}
	for _, p := range pkgs {
		if base := filepath.Base(p.Dir); base != p.Map.Name {
			c.errorf(RuleMapsCheck, MapsDir+"/"+base, "the map's folder %q isn't its name %q", base, p.Map.Name)
		}
		if strings.Contains(strings.ToLower(p.Map.Name), VariantSep) {
			c.errorf(RuleMapsReserved, MapsDir+"/"+p.Map.Name, "the map's name %s holds %q, the marker of the mods' "+
				"variant names (%s<id>): a bundled map's name never does", p.Map.Name, VariantSep, VariantSep)
		}
	}
	s := m.Maps
	if s == nil {
		return
	}
	switch s.Mode {
	case MapsAll:
	case MapsOwn:
		if len(pkgs) == 0 && len(errs) == 0 {
			c.errorf(RuleMapsMode, "maps", `maps "own" needs bundled maps: the folder has no maps/<Name>/map.json`)
		}
	case MapsList:
		if len(s.List) == 0 {
			c.errorf(RuleMapsMode, "maps", `the maps list is empty: name a map tag or name, or use "all"`)
		}
		seen := map[string]bool{}
		for i, n := range s.List {
			p := fmt.Sprintf("maps[%d]", i)
			if !(tagRE.MatchString(n) || nameRE.MatchString(n)) || len(n) > MaxMapNameLen {
				c.errorf(RuleMapsName, p, "%q is no map tag (a-z, 0-9) or Level name (A-Z, a-z, 0-9, _; at most %d)", n,
					MaxMapNameLen)
			} else if seen[strings.ToLower(n)] {
				c.errorf(RuleMapsName, p, "map %q is listed twice", n)
			}
			seen[strings.ToLower(n)] = true
		}
	default:
		c.errorf(RuleMapsMode, "maps", `maps %q: "all", "own" or a list of map tags and names`, s.Mode)
	}
}

// rules: mapc's checks of the block, on SM_Map_v5's tuning (the map's own are checked again on the merged rules,
// MergeFor).
func (c *checker) rules() {
	if c.m.Rules == nil {
		return
	}
	for _, f := range mapc.CheckRules(&mapc.Map{Tuning: "SM_Map_v5", Rules: c.m.Rules}) {
		c.fs = append(c.fs, Finding{Rule: f.Rule, Severity: f.Severity, Path: f.Path, Message: f.Message})
	}
}

func joinInts(v []int) string {
	s := make([]string, len(v))
	for i, n := range v {
		s[i] = fmt.Sprint(n)
	}
	return strings.Join(s, ", ")
}

// levelling: the ranks, the gate, the ultimate's levels, the start ranks, the points; then, when they pass, the match
// host's own check of the block HostMod writes (MODFIX2 R10, HostLevellingCheck): modc never accepts a block the host
// refuses.
func (c *checker) levelling() {
	if c.m.Levelling == nil {
		return
	}
	n := Errors(c.fs)
	c.levellingRules()
	if Errors(c.fs) > n {
		return
	}
	if rule, why := HostLevellingCheck(c.m.HostMod().Levelling); rule != "" {
		c.errorf(rule, "levelling", "the match host can't play this block: %s", why)
	}
}

func (c *checker) levellingRules() {
	l := c.m.Levelling
	if l == nil {
		return
	}
	ok := true
	for _, r := range []struct {
		p    *int
		path string
	}{{l.AbilityRanks, "levelling.abilityRanks"}, {l.UltimateRanks, "levelling.ultimateRanks"}} {
		if r.p != nil && (*r.p < 1 || *r.p > MaxRanks) {
			c.errorf(RuleLevellingRanks, r.path, "%d ranks: 1 to %d (the engine keeps 8 per-rank slots of an ability)",
				*r.p, MaxRanks)
			ok = false
		}
	}
	k, every := l.gate()
	if k < 1 || k > MaxGateK {
		c.errorf(RuleLevellingGate, "levelling.gate.k", "gate.k %d: 1 to %d (1 is classic's)", k, MaxGateK)
		ok = false
	}
	if every < 1 || every > MaxGateEvery {
		c.errorf(RuleLevellingGate, "levelling.gate.every", "gate.every %d: 1 to %d (2 is classic's)", every, MaxGateEvery)
		ok = false
	}
	if !ok {
		return
	}
	ranks, ultRanks := intv(l.AbilityRanks, ClassicAbilityRanks), intv(l.UltimateRanks, ClassicUltimateRanks)
	if lv := openLevel(ranks, k, every); lv > Levels {
		c.errorf(RuleLevellingGate, "levelling.gate", "Q/W/E's rank %d would open at level %d, after level %d: a gate "+
			"that opens it by level %d (a smaller every or a larger k)", ranks, lv, Levels, Levels)
		ok = false
	}
	start := l.starts()
	for i, n := range []string{"q", "w", "e", "r"} {
		top := ranks
		if i == 3 {
			top = ultRanks
		}
		if start[i] < 0 || start[i] > top {
			c.errorf(RuleLevellingStart, "levelling.startRanks."+n, "start rank %d: 0 to %d", start[i], top)
			ok = false
		} else if i < 3 && start[i] > abilityCap(ranks, k, every, 1) {
			c.errorf(RuleLevellingStart, "levelling.startRanks."+n, "start rank %d is above the gate's cap at level 1 "+
				"(%d): the game would show a rank-up it can't take; the gate must open rank %d at level 1", start[i],
				abilityCap(ranks, k, every, 1), start[i])
			ok = false
		}
	}
	if lv := l.UltimateLevels; lv != nil {
		bad := false
		for i, v := range lv {
			if v < 1 || v > Levels || (i > 0 && v <= lv[i-1]) {
				c.errorf(RuleLevellingUltimate, "levelling.ultimateLevels", "the ultimate's levels %s: rising, each 1 to %d",
					joinInts(lv), Levels)
				bad = true
				break
			}
		}
		if !bad && start[3] >= 0 && len(lv) != ultRanks-start[3] {
			c.errorf(RuleLevellingUltimate, "levelling.ultimateLevels", "%d levels for %d ultimate ranks from rank %d: "+
				"one level for each rank the ultimate takes by itself (%d)", len(lv), ultRanks, start[3], ultRanks-start[3])
			bad = true
		}
		if !bad && start[3] >= 0 {
			if _, _, can := UltimateGate(ultRanks, start[3], lv); !can {
				c.errorf(RuleLevellingUltimate, "levelling.ultimateLevels", "the ultimate's levels %s can't be expressed "+
					"by rankgate (its rank must be min(ranks, (level - 1 + kR) / every) at every level: evenly spread "+
					"levels such as 5, 10, 15, 20 or 4, 8, 12, 16)", joinInts(lv))
				bad = true
			}
		}
		if bad {
			ok = false
		}
	}
	if l.Points != nil {
		if len(l.Points) != Levels {
			c.errorf(RuleLevellingPoints, "levelling.points", "%d numbers: the points list has one for each level 1 to %d",
				len(l.Points), Levels)
			return
		}
		for i, p := range l.Points {
			if p < 0 || p > MaxPointsALevel {
				c.errorf(RuleLevellingPoints, fmt.Sprintf("levelling.points[%d]", i), "%d points at level %d: 0 to %d",
					p, i+1, MaxPointsALevel)
				ok = false
			}
		}
	}
	if !ok {
		return
	}
	s := l.Schedule()
	need, total, cum := s.Need(), s.TotalPoints(), 0
	for lv := 1; lv <= Levels; lv++ {
		cum += s.Points[lv-1]
		if open := s.Open(lv); cum > open && cum <= need {
			c.errorf(RuleLevellingPoints, fmt.Sprintf("levelling.points[%d]", lv-1), "at level %d a player has had %d "+
				"points but the gate opens only %d ranks by then: a point that can't be spent at the level it is "+
				"granted (a bot then asserts in the game, LabsPlayer.cpp 1054); grant it later or open the gate earlier",
				lv, cum, open)
			break
		}
	}
	switch {
	case total > need:
		c.errorf(RuleLevellingPoints, "levelling.points", "the points sum to %d but the ranks need %d: %d point(s) can "+
			"never be spent (a bot's would make the game assert); grant %d", total, need, total-need, need)
	case total < need:
		c.warnf(RuleLevellingPoints, "levelling.points", "the points sum to %d but the ranks need %d: %d rank(s) stay out "+
			"of reach", total, need, need-total)
	}
}

// shapers: the health block and the edits.
func (c *checker) shapers() {
	s := c.m.Shapers
	if s == nil {
		return
	}
	if h := s.Health; h != nil {
		ok := true
		if h.Level1 == nil || *h.Level1 < MinHealthFactor || *h.Level1 > MaxHealthFactor {
			got := "missing"
			if h.Level1 != nil {
				got = num(*h.Level1)
			}
			c.errorf(RuleShapersHealth, "shapers.health.level1", "the level-1 health factor is %s: %s to %s", got,
				num(MinHealthFactor), num(MaxHealthFactor))
			ok = false
		}
		if h.SameAt != nil && (*h.SameAt < 2 || *h.SameAt > Levels) {
			c.errorf(RuleShapersHealth, "shapers.health.sameAt", "sameAt %d: the level with classic's max health is 2 to "+
				"%d", *h.SameAt, Levels)
			ok = false
		}
		if ok {
			if low, lv := h.lowestHealth(); low < HealthFloor() { // MODFIX2 R8
				c.errorf(RuleShapersRange, "shapers.health", "a shipped shaper would have %s max health at level %d: the "+
					"health block keeps it at least %s at every level 1-%d (a smaller level1 or a later sameAt)", num(low),
					lv, num(HealthFloor()), Levels)
			}
			if _, g := h.HealthOf(shippedMaxBaseHealth, shippedMinGrowth); g < 0 {
				c.warnf(RuleShapersHealth, "shapers.health", "a shaper with %s base health and %s a level (the shipped "+
					"extremes) would lose %s health a level: max health falls as the shaper levels", num(shippedMaxBaseHealth),
					num(shippedMinGrowth), num(-g))
			}
		}
	}
	supported := map[string]bool{}
	for _, n := range ClassAttributesNumbers {
		supported[n] = true
	}
	refused := map[string]bool{}
	for _, n := range ClassAttributesRefused {
		refused[n] = true
	}
	type key struct{ member, shaper string }
	seen := map[key]int{}
	for i, e := range s.Edits {
		p := fmt.Sprintf("shapers.edits[%d]", i)
		switch {
		case refused[e.Member]:
			c.errorf(RuleShapersMember, p+".member", "%s is not supported in this version (only plain numbers: %s ...)",
				e.Member, strings.Join(ClassAttributesNumbers[:4], ", "))
			continue
		case !supported[e.Member]:
			c.errorf(RuleShapersMember, p+".member", "ClassAttributes has no number %q (modc rules lists them)", e.Member)
			continue
		}
		switch {
		case (e.Set == nil) == (e.Scale == nil):
			c.errorf(RuleShapersEdit, p, "an edit has exactly one of set and scale")
		case e.Set != nil && (math.IsNaN(*e.Set) || math.Abs(*e.Set) > MaxSetValue):
			c.errorf(RuleShapersEdit, p+".set", "set %s: -%s to %s", num(*e.Set), num(MaxSetValue), num(MaxSetValue))
		case e.Scale != nil && (math.IsNaN(*e.Scale) || *e.Scale < 0 || *e.Scale > MaxScale):
			c.errorf(RuleShapersEdit, p+".scale", "scale %s: 0 to %s", num(*e.Scale), num(MaxScale))
		default: // MODFIX2 R8: the value a working shaper can have (ranges.go)
			r, _ := memberRange(e.Member)
			switch {
			case r.ZeroEverywhere && e.Set != nil && *e.Set != 0:
				c.errorf(RuleShapersRange, p+".set", "%s is 0 in every shipped record, so nothing shows what it does: "+
					"format 1 can't set it", e.Member)
			case e.Set != nil && !r.holds(*e.Set):
				c.errorf(RuleShapersRange, p+".set", "%s set to %s: its range is %s to %s", e.Member, num(*e.Set),
					num(r.Min), num(r.Max))
			case e.Scale != nil && !r.ZeroEverywhere && (!r.holds(*e.Scale*r.ShippedMin) || !r.holds(*e.Scale*r.ShippedMax)):
				c.errorf(RuleShapersRange, p+".scale", "%s scaled by %s: the shapers' %s to %s become %s to %s, outside "+
					"its range %s to %s", e.Member, num(*e.Scale), num(r.ShippedMin), num(r.ShippedMax),
					num(*e.Scale*r.ShippedMin), num(*e.Scale*r.ShippedMax), num(r.Min), num(r.Max))
			}
		}
		targets := []string{"*"}
		if sel := e.Shapers; sel != nil && !sel.All {
			switch {
			case sel.Bad != "":
				c.errorf(RuleShapersEdit, p+".shapers", `shapers %q: "all" or a list of shaper names`, sel.Bad)
				continue
			case len(sel.Names) == 0:
				c.errorf(RuleShapersEdit, p+".shapers", `the shapers list is empty: name a shaper or use "all"`)
				continue
			}
			targets = nil
			for _, n := range sel.Names {
				if !shaperRE.MatchString(n) || len(n) > MaxShaperNameLen {
					c.errorf(RuleShapersEdit, p+".shapers", "shaper %q: a shaper's name is its PlayerClass's internal "+
						"name, a-z, 0-9 and _ (e.g. alpha), at most %d", n, MaxShaperNameLen)
					continue
				}
				targets = append(targets, n)
			}
		}
		if s.Health != nil && (e.Member == "baseHealth" || e.Member == "healthPerLevel") {
			c.errorf(RuleShapersConflict, p+".member", "%s is the health block's: edit it there or drop the health block",
				e.Member)
			continue
		}
		for _, t := range targets {
			clash := -1
			if j, ok := seen[key{e.Member, t}]; ok {
				clash = j
			} else if j, ok := seen[key{e.Member, "*"}]; ok {
				clash = j
			} else if t == "*" {
				for k, j := range seen {
					if k.member == e.Member {
						clash = j
					}
				}
			}
			if clash >= 0 {
				c.errorf(RuleShapersConflict, p, "%s is edited by shapers.edits[%d] too for the same shaper: one edit per "+
					"member and shaper", e.Member, clash)
				break
			}
			seen[key{e.Member, t}] = i
		}
	}
}

// abilities: the resampling rule and the exceptions.
func (c *checker) abilities() {
	a := c.m.Abilities
	if a == nil {
		if l := c.m.Levelling; l != nil && (intv(l.AbilityRanks, ClassicAbilityRanks) != ClassicAbilityRanks ||
			intv(l.UltimateRanks, ClassicUltimateRanks) != ClassicUltimateRanks) {
			c.warnf(RuleAbilitiesResample, "abilities", "the rank counts change but there is no abilities block: the "+
				"ability tables keep classic's entries (a rank past a table's end reads its last entry)")
		}
		return
	}
	if a.Resample != nil && *a.Resample != ResampleLinear {
		c.errorf(RuleAbilitiesResample, "abilities.resample", "resample %q: version 1 knows %q", *a.Resample,
			ResampleLinear)
	}
	if classicRanks(c.m.Levelling) && len(a.Exceptions)+len(a.Numbers) == 0 {
		c.warnf(RuleAbilitiesResample, "abilities", "the rank counts are classic's: nothing to resample")
	}
	seen := map[string]int{}
	for i, e := range a.Exceptions {
		p := fmt.Sprintf("abilities.exceptions[%d]", i)
		switch {
		case !scriptRE.MatchString(e.Script) || len(e.Script) > MaxScriptLen:
			c.errorf(RuleAbilitiesException, p+".script", "script %q: an ability's or modifier's name (A-Z, a-z, 0-9, _, "+
				"a letter first, at most %d), not a file", e.Script, MaxScriptLen)
			continue
		case !fieldRE.MatchString(e.Table) || len(e.Table) > MaxScriptLen:
			c.errorf(RuleAbilitiesException, p+".table", "table %q: a table field's name (A-Z, a-z, 0-9, _)", e.Table)
			continue
		}
		keep := e.Keep != nil && *e.Keep
		switch {
		case e.Keep != nil && !*e.Keep:
			c.errorf(RuleAbilitiesException, p+".keep", "keep is true or left out")
		case keep == (e.Values != nil):
			c.errorf(RuleAbilitiesException, p, "an exception has values or keep true, one of the two")
		case !keep && (len(e.Values) < 1 || len(e.Values) > MaxRanks):
			c.errorf(RuleAbilitiesException, p+".values", "%d values: 1 to %d (one per rank)", len(e.Values), MaxRanks)
		}
		k := e.Script + "." + e.Table
		if j, ok := seen[k]; ok {
			c.errorf(RuleAbilitiesException, p, "%s is settled by abilities.exceptions[%d] too", k, j)
		}
		seen[k] = i
	}
	c.abilityNumbers(a)
}

// bundledSkins runs skinc's own checks on every skins/<name>/ (mod.skins).
func (c *checker) bundledSkins() {
	for _, n := range subDirs(filepath.Join(c.dir, SkinsDir)) {
		_, fs := skinc.Load(filepath.Join(c.dir, SkinsDir, n))
		var errs []string
		for _, f := range fs {
			if f.Severity == skinc.Error {
				errs = append(errs, f.Rule+": "+f.Message)
			}
		}
		if len(errs) > 0 {
			sort.Strings(errs)
			c.errorf(RuleSkins, SkinsDir+"/"+n, "the bundled skin fails %d of its own rule(s), first: %s", len(errs),
				errs[0])
		}
	}
}
