// Package modc reads, checks and describes a mod package (format 1): a folder mods/<id>/ with a mod.json that
// states only how a game played with the mod differs from classic.
//
// A package holds no game bytes and no code: mod.json (strict JSON, declarative only), an optional card.png, and
// bundled map packages (maps/<Name>/, mapc format 1) and skin packages (skins/<name>/, skinc format 1). Load reads
// one folder, ReadFolder the installed mods, Check runs every rule (Finding, one rule id each, in mapc's style),
// DescribeMod gives the one text players read, HostMod the match host's block (createGame.mod). Compiling the
// variant records is the later packages' (MOD2, MOD3).
package modc

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"dawngate/server/internal/setup/mapc"
)

// Format is the mod package format this compiler reads.
const Format = 1

// Interface is the modc interface version this compiler offers: a mod whose "interface" is higher needs a newer
// modc (mod.interface). 2 added the economy and items blocks, whose mods must state it (mod.needs-interface); 3 added
// economy.xp's minions and workers, whose mods must state 3 (M41); 4 added abilities.numbers, whose mods must state 4
// (MODED2).
const Interface = 4

// The package's own names.
const (
	FileName  = "mod.json"
	CardName  = "card.png"
	MapsDir   = "maps"  // bundled map packages, mapc format 1
	SkinsDir  = "skins" // bundled skin packages, skinc format 1
	FolderDir = "mods"  // the installed mods' folder beside the server's maps/ and skins/
)

// Mod is a package's mod.json. Every block is optional: an absent block changes nothing. Pointers tell an absent
// member from a 0 (as mapc's rules types do).
type Mod struct {
	Format      *int   `json:"format"`
	ID          string `json:"id"`                    // the folder's name: [a-z0-9_], 2-24 characters
	Title       string `json:"title"`                 // shown to players: at most 24 characters
	Description string `json:"description,omitempty"` // at most 200 characters
	Interface   *int   `json:"interface,omitempty"`   // the modc interface version a build needs (default 1)

	Maps      *MapSet      `json:"maps,omitempty"`      // where the mod may be played (default: every map)
	Rules     *mapc.Rules  `json:"rules,omitempty"`     // the match rules, map.json's block (they win over a map's)
	Levelling *Levelling   `json:"levelling,omitempty"` // ranks, the level gate, points, start ranks, the ultimate
	Shapers   *Shapers     `json:"shapers,omitempty"`   // the shapers' attributes (ClassAttributes)
	Abilities *Abilities   `json:"abilities,omitempty"` // how the ability numbers follow new rank counts
	Economy   *Economy     `json:"economy,omitempty"`   // experience, death timer, base speed, takedown vim (interface 2)
	Items     []ItemChange `json:"items,omitempty"`     // prices and stats of the stat items (interface 2)

	// Dir is the package's folder (Load sets it); Bundled the packages found in it (Load lists them).
	Dir     string  `json:"-"`
	Bundled Bundled `json:"-"`
}

// Bundled are the packages a mod folder carries: the maps' names and display names, the skins' names (folder
// order).
type Bundled struct {
	Maps     []string // the map.json names
	Displays []string // their display names, in the same order
	Skins    []string // the skins' folder names
}

// MapSet is the maps block: "all" (every map the server offers), "own" (only the mod's bundled maps) or a list of
// map tags ("sm", "mm", a package's tag) and Level names ("SM_Map_v5", a package's name).
type MapSet struct {
	Mode string   // "all", "own" or "list"
	List []string // Mode "list"
}

// The map modes.
const (
	MapsAll  = "all"
	MapsOwn  = "own"
	MapsList = "list"
)

// UnmarshalJSON reads "all", "own" or a list of strings; another string is kept for the check (maps.mode).
func (s *MapSet) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) > 0 && b[0] == '[' {
		var l []string
		if err := json.Unmarshal(b, &l); err != nil {
			return fmt.Errorf("maps: a list of map tags or names: %v", err)
		}
		s.Mode, s.List = MapsList, l
		if s.List == nil {
			s.List = []string{}
		}
		return nil
	}
	var m string
	if err := json.Unmarshal(b, &m); err != nil {
		return fmt.Errorf(`maps: "all", "own" or a list of map tags or names`)
	}
	s.Mode, s.List = m, nil
	return nil
}

// MarshalJSON writes the block as it is read.
func (s MapSet) MarshalJSON() ([]byte, error) {
	if s.Mode == MapsList {
		l := s.List
		if l == nil {
			l = []string{}
		}
		return json.Marshal(l)
	}
	return json.Marshal(s.Mode)
}

// Levelling is the levelling block: a member left out keeps classic's value (5 Q/W/E ranks, 3 ultimate ranks, the
// gate k 1 every 2, the ultimate by points, no start rank, the default points).
type Levelling struct {
	AbilityRanks   *int        `json:"abilityRanks,omitempty"`   // Q/W/E's rank count, 1-8
	UltimateRanks  *int        `json:"ultimateRanks,omitempty"`  // R's rank count, 1-8
	Gate           *Gate       `json:"gate,omitempty"`           // when Q/W/E's ranks open
	UltimateLevels []int       `json:"ultimateLevels,omitempty"` // the levels where R ranks by itself (absent: by points)
	StartRanks     *StartRanks `json:"startRanks,omitempty"`     // the ranks at deploy
	Points         []int       `json:"points,omitempty"`         // ability points granted at levels 1-20 (20 numbers)
}

// Gate is the Q/W/E level gate as rankgate expresses it: rank r is open at level L when r <= (L + K) / Every
// (integer division), so the cap is min(ranks, (L + K) / Every). Classic: K 1, Every 2.
type Gate struct {
	K     *int `json:"k,omitempty"`
	Every *int `json:"every,omitempty"`
}

// StartRanks are the ranks each ability has when the shaper deploys (0 when left out).
type StartRanks struct {
	Q *int `json:"q,omitempty"`
	W *int `json:"w,omitempty"`
	E *int `json:"e,omitempty"`
	R *int `json:"r,omitempty"`
}

// Shapers is the shapers block: every shaper's health at level 1 and edits of ClassAttributes members.
type Shapers struct {
	Health *Health `json:"health,omitempty"`
	Edits  []Edit  `json:"edits,omitempty"`
}

// Health: every shaper's max health at level 1 times Level1, the growth adjusted so that the max health at level
// SameAt (default 20) is classic's: base' = f x base, perLevel' = perLevel - (f - 1) x base / (SameAt - 1).
type Health struct {
	Level1 *float64 `json:"level1,omitempty"`
	SameAt *int     `json:"sameAt,omitempty"`
}

// Edit changes one ClassAttributes member of the selected shapers: Set gives it a value, Scale multiplies it
// (exactly one of the two).
type Edit struct {
	Shapers *Selector `json:"shapers,omitempty"` // "all" (the default) or a list of shaper names (e.g. "alpha")
	Member  string    `json:"member"`
	Set     *float64  `json:"set,omitempty"`
	Scale   *float64  `json:"scale,omitempty"`
}

// Selector is "all" or a list of shapers' names: the PlayerClass's internal name, lower case (alpha is Fenmore).
type Selector struct {
	All   bool
	Names []string
	Bad   string // a string other than "all", kept for the check (shapers.edit)
}

// UnmarshalJSON reads "all" or a list of strings.
func (s *Selector) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) > 0 && b[0] == '[' {
		var l []string
		if err := json.Unmarshal(b, &l); err != nil {
			return fmt.Errorf(`shapers: "all" or a list of shaper names: %v`, err)
		}
		s.All, s.Names = false, l
		if s.Names == nil {
			s.Names = []string{}
		}
		return nil
	}
	var v string
	if err := json.Unmarshal(b, &v); err != nil {
		return fmt.Errorf(`shapers: "all" or a list of shaper names`)
	}
	s.All, s.Names = v == "all", nil
	if !s.All {
		s.Bad = v
	}
	return nil
}

// MarshalJSON writes the selector as it is read.
func (s Selector) MarshalJSON() ([]byte, error) {
	switch {
	case s.All:
		return json.Marshal("all")
	case s.Bad != "":
		return json.Marshal(s.Bad)
	}
	l := s.Names
	if l == nil {
		l = []string{}
	}
	return json.Marshal(l)
}

// everyShaper tells whether the edit applies to every shaper.
func (e Edit) everyShaper() bool { return e.Shapers == nil || e.Shapers.All }

// Abilities is the abilities block: how every per-rank table follows the new rank counts, the exceptions, and the
// numbers a script holds once.
type Abilities struct {
	Resample   *string     `json:"resample,omitempty"` // "linear" (the default)
	Exceptions []Exception `json:"exceptions,omitempty"`

	Numbers []NumberChange `json:"numbers,omitempty"` // single numbers (interface 4)
}

// ResampleLinear: new rank k of R' takes the classic table at position (k-1)/(R'-1), linear between neighbours; the
// first and last entries exact; a table of whole numbers stays whole.
const ResampleLinear = "linear"

// Exception settles one table of one script by hand: Values (its new entries) or Keep (left as classic's).
type Exception struct {
	Script string    `json:"script"` // the ability's or modifier's global name, e.g. ability_Alpha_Q_SoulTear
	Table  string    `json:"table"`  // the table's field, e.g. damage
	Values []float64 `json:"values,omitempty"`
	Keep   *bool     `json:"keep,omitempty"`
}

// NumberChange sets one number that a script holds once, not one a rank: a Power ratio, a projectile's speed
// (numbers.go).
type NumberChange struct {
	Script string   `json:"script"` // as an exception's
	Name   string   `json:"name"`   // the number's field, e.g. damageCoefficient
	Value  *float64 `json:"value"`  // a quarter to four times classic's
}

// MaxJSONBytes is the most mod.json may hold.
const MaxJSONBytes = 1 << 20

// Parse reads a mod.json: strict JSON (an unknown member or a second value is an error), any format; Check judges
// the values.
func Parse(b []byte) (*Mod, error) {
	if len(b) > MaxJSONBytes {
		return nil, fmt.Errorf("%s is %d bytes, more than %d", FileName, len(b), MaxJSONBytes)
	}
	var m Mod
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, errors.New("more than one JSON value")
	}
	return &m, nil
}

// Load reads dir/mod.json and lists the bundled packages (their names only; Check runs their compilers' checks).
// A link in the folder, more than MaxBundledMaps map folders or a mod.json over MaxJSONBytes is an error before
// anything is read (MODFIX2).
func Load(dir string) (*Mod, error) {
	if w := (&walkBudget{}); !w.walk(dir, "") && (w.maps > MaxBundledMaps || w.link != "") {
		if w.link != "" {
			return nil, fmt.Errorf("%s: %s is a link (a mod's folder holds only plain files and folders)", dir, w.link)
		}
		return nil, fmt.Errorf("%s: more than %d bundled maps", dir, MaxBundledMaps)
	}
	p := filepath.Join(dir, FileName)
	if st, err := os.Stat(p); err == nil && st.Size() > MaxJSONBytes {
		return nil, fmt.Errorf("%s is %d bytes, more than %d", p, st.Size(), MaxJSONBytes)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	m, err := Parse(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", p, err)
	}
	m.Dir = dir
	pkgs, _ := mapc.ReadFolder(filepath.Join(dir, MapsDir))
	for _, p := range pkgs {
		m.Bundled.Maps = append(m.Bundled.Maps, p.Map.Name)
		m.Bundled.Displays = append(m.Bundled.Displays, p.Map.Display)
	}
	m.Bundled.Skins = subDirs(filepath.Join(dir, SkinsDir))
	return m, nil
}

// subDirs are dir's sub-folders' names, sorted (none when dir doesn't exist).
func subDirs(dir string) []string {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		if e.IsDir() {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}

// Package is an installed mod: its folder and its mod.
type Package struct {
	Dir string
	Mod *Mod
}

// CheckFailed is ReadFolder's error for a package that fails a rule (Check): its folder's name (a mod's id is its
// folder's), the folder, the count of error findings and the first of them.
type CheckFailed struct {
	Folder, Dir string
	Errors      int
	First       Finding
}

func (e *CheckFailed) Error() string {
	return fmt.Sprintf("mod %s (%s): %d rule(s) fail, first: %s: %s", e.Folder, e.Dir, e.Errors, e.First.Rule,
		e.First.Message)
}

// checkFailedMark is the part of CheckFailed's text ParseCheckFailed finds it by.
const checkFailedMark = " rule(s) fail, first: "

// ParseCheckFailed reads a CheckFailed's first finding back from its text, also inside a longer text (the setup's
// "left out: " reason): the rule id and the message; ok false for any other text.
func ParseCheckFailed(s string) (rule, message string, ok bool) {
	i := strings.Index(s, checkFailedMark)
	if i < 0 || !strings.HasPrefix(s, "mod ") && !strings.Contains(s, ": mod ") {
		return "", "", false
	}
	rest := s[i+len(checkFailedMark):]
	j := strings.Index(rest, ": ")
	if j <= 0 || strings.ContainsAny(rest[:j], " \t") {
		return "", "", false
	}
	return rest[:j], rest[j+2:], true
}

// ReadFolder reads the mod packages in dir (mods/): every sub-folder with a mod.json, in the folders' name order. A
// package that fails a rule (Check) is left out with an error naming it and its first failed rule (*CheckFailed). A
// dir that doesn't exist holds no mods (no error).
func ReadFolder(dir string) ([]Package, []error) {
	if dir == "" {
		return nil, nil
	}
	ents, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, []error{err}
	}
	sort.Slice(ents, func(i, j int) bool { return ents[i].Name() < ents[j].Name() })
	var pkgs []Package
	var errs []error
	for _, e := range ents {
		sub := filepath.Join(dir, e.Name())
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue // a dot folder is the delivery's own (MOD6: .incoming, .delivered), never a package
		}
		if st, err := os.Stat(filepath.Join(sub, FileName)); err != nil || !st.Mode().IsRegular() {
			continue // not a package
		}
		r, m := Check(sub)
		if !r.OK {
			cf := &CheckFailed{Folder: e.Name(), Dir: sub, Errors: r.Errors()}
			for _, f := range r.Findings {
				if f.Severity == Error {
					cf.First = f
					break
				}
			}
			errs = append(errs, cf)
			continue
		}
		pkgs = append(pkgs, Package{Dir: sub, Mod: m})
	}
	return pkgs, errs
}
