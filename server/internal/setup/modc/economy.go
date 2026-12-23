package modc

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
)

// The economy block (interface 2): the match host's rules for experience, the early death timer, the speed bonus out of
// the base, takedown vim by power level and the permanent stats. createGame's mod.economy carries the block to the host
// with these names and shape (gms/core/mods/economy.h checks the same ranges). The client needs none of it but the
// permanent stats' shop entries (permanent.go): a mod with only the other members has no variant record.

// Economy is the economy block. Every member is optional, and an absent one keeps classic's rule; the block states at
// least one. DeathTimer's, BaseSpeed's and TakedownVim's own members are all required: classic has no value for them.
type Economy struct {
	XP          *EconomyXP   `json:"xp,omitempty"`
	DeathTimer  *DeathTimer  `json:"deathTimer,omitempty"`
	BaseSpeed   *BaseSpeed   `json:"baseSpeed,omitempty"`
	PowerLevel  *PowerLevel  `json:"powerLevel,omitempty"`
	TakedownVim *TakedownVim `json:"takedownVim,omitempty"`

	PermanentStats *PermanentStats `json:"permanentStats,omitempty"`
}

// EconomyXP are factors on classic's experience (an absent one is 1, classic's; at least one is given). Minions and
// Workers need interface 3 (XPInterface).
type EconomyXP struct {
	MajorCamps *float64 `json:"majorCamps,omitempty"` // the major jungle creatures
	OtherCamps *float64 `json:"otherCamps,omitempty"` // every other jungle creature
	// Minions: the lane minions, the victims whose Noun name starts "Minion_" (not the striders or other lane agents).
	Minions *float64 `json:"minions,omitempty"`
	// Workers: the spirit wells' workers (NPC type 12, Titan_Node_Follower).
	Workers   *float64 `json:"workers,omitempty"`
	Takedowns *float64 `json:"takedowns,omitempty"` // a player kill
}

// xpKinds says whether the xp states minions or workers (the members of interface 3).
func (x *EconomyXP) xpKinds() bool { return x != nil && (x.Minions != nil || x.Workers != nil) }

// DeathTimer takes ShorterBy seconds off the death timer the game has (its rules' respawn included): all of it until
// match minute Until, then linearly less, 0 from minute Gone on. The host never goes below 1 second.
type DeathTimer struct {
	ShorterBy *float64 `json:"shorterBy,omitempty"`
	Until     *float64 `json:"until,omitempty"`
	Gone      *float64 `json:"gone,omitempty"`
}

// BaseSpeed is a movement speed bonus (0.6 = +60%): the full Bonus while a player stands in their own base zone; on
// leaving it falls linearly to 0 over Fade seconds (0: it ends at the zone's edge); damage taken ends it. While the
// team's own Guardian counts as fighting (it attacked or was hit within the last Guardian seconds; 0: it never counts)
// nobody of that team gets it and a running one ends.
type BaseSpeed struct {
	Bonus    *float64 `json:"bonus,omitempty"`
	Fade     *float64 `json:"fade,omitempty"`
	Guardian *float64 `json:"guardian,omitempty"`
}

// PowerLevel: a player's power level is the total price of the items in slots 0-5 divided by Vim, rounded down;
// consumables and spells don't count.
type PowerLevel struct {
	Vim *int `json:"vim,omitempty"`
}

// TakedownVim is a takedown's vim by power level, in place of the kill-streak and death-streak bounty. Each receiver (the
// killer, each assister) by their own difference to the victim: Base, plus PerLevelAbove for each level the victim is
// above the receiver or minus PerLevelBelow for each level below, kept within Min and Max. The rules' gold.kills
// multiplies the result. A takedown is a shutdown when the victim is Shutdown or more levels above the average power
// level of those involved. First blood, the role bonuses and the assisters' share stay classic's.
type TakedownVim struct {
	Base          *int `json:"base,omitempty"`
	PerLevelAbove *int `json:"perLevelAbove,omitempty"`
	PerLevelBelow *int `json:"perLevelBelow,omitempty"`
	Min           *int `json:"min,omitempty"`
	Max           *int `json:"max,omitempty"`
	Shutdown      *int `json:"shutdown,omitempty"`
}

// PermanentStats sells the stats of the six Basic items to a player whose six main slots all hold Legendary items: six
// entries in the shop, one per Basic, each for Price vim. A purchase takes no slot, lasts for the rest of the match, can
// be repeated without a limit and adds its price to the player's power level.
type PermanentStats struct {
	Price *int `json:"price,omitempty"`
	// Stats gives single entries their own stats, by the entry's name (PermanentBasics: "Hunger" is Extra Hunger), then
	// the attribute's as ItemChange.Stats. They replace all of the Basic's stats, the items block's too; an entry left out
	// keeps its Basic's. Only the build needs them: the host reads the entries' records (HostMod leaves them out).
	Stats map[string]map[string]float64 `json:"stats,omitempty"`
}

// statEntries are the names in Stats, sorted.
func (s *PermanentStats) statEntries() []string {
	var out []string
	for n := range s.Stats {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// BlocksInterface is the interface a mod with an economy or an items block must state.
const BlocksInterface = 2

// XPInterface is the interface a mod whose economy.xp states minions or workers must state.
const XPInterface = 3

// NumbersInterface is the interface a mod with abilities.numbers must state.
const NumbersInterface = 4

// The economy block's ranges (gms/core/mods/economy.h has the same).
const (
	MaxXPFactor     = 10.0
	MinShorterBy    = 1.0
	MaxShorterBy    = 120.0
	MaxMinute       = 90.0
	MinSpeedBonus   = 0.01
	MaxSpeedBonus   = 2.0
	MaxSpeedSeconds = 60.0 // baseSpeed.fade, .guardian
	MinPowerVim     = 50
	MaxPowerVim     = 5000
	MaxTakedownVim  = 5000 // base, min, max
	MaxPerLevel     = 500
	MaxShutdown     = 200
	// the permanent stats' price: 1 to MaxItemPrice, an item's
)

// The economy block's rules.
const (
	RuleNeedsInterface = "mod.needs-interface"     // an economy or items block without interface 2, xp.minions or .workers without 3, abilities.numbers without 4
	RuleEconomyEmpty   = "economy.empty"           // the block, or its xp, states nothing
	RuleEconomyXP      = "economy.xp"              // a factor outside 0-10
	RuleEconomyDeath   = "economy.death-timer"     // a member missing or out of range, the fade ends before it starts
	RuleEconomySpeed   = "economy.base-speed"      // a member missing or out of range
	RuleEconomyPower   = "economy.power-level"     // vim missing or out of range
	RuleEconomyVim     = "economy.takedown-vim"    // a member missing or out of range, min above max, no power level
	RulePermanent      = "economy.permanent-stats" // the price missing or out of range; a warning: no multiple of the power level's vim
)

// needsInterface: a mod with an economy or an items block states interface 2, one whose economy.xp states minions or
// workers interface 3, one with abilities.numbers interface 4 (mod.needs-interface), so that the number alone says which modc it needs.
func (c *checker) needsInterface() {
	m := c.m
	have := 1
	if m.Interface != nil {
		have = *m.Interface
	}
	if m.Abilities != nil && m.Abilities.Numbers != nil && have < NumbersInterface {
		c.errorf(RuleNeedsInterface, "interface", "abilities.numbers needs \"interface\": %d", NumbersInterface)
		return
	}
	if m.Economy != nil && m.Economy.XP.xpKinds() && have < XPInterface {
		member := "minions"
		if m.Economy.XP.Minions == nil {
			member = "workers"
		}
		c.errorf(RuleNeedsInterface, "interface", "economy.xp.%s needs \"interface\": %d", member, XPInterface)
		return
	}
	if (m.Economy == nil && m.Items == nil) || have >= BlocksInterface {
		return
	}
	block := "economy"
	if m.Economy == nil {
		block = "items"
	}
	c.errorf(RuleNeedsInterface, "interface", "a mod with an %s block states \"interface\": %d", block, BlocksInterface)
}

// member is one number of a block with its place, its range and what it is.
type member struct {
	path   string
	v      *float64
	lo, hi float64
	what   string
}

// whole is a whole number as a member's value.
func whole(v *int) *float64 {
	if v == nil {
		return nil
	}
	f := float64(*v)
	return &f
}

// refusal is "" for a number that is given and within its range, else why not.
func (m member) refusal() string {
	switch {
	case m.v == nil:
		return fmt.Sprintf("%s is missing: %s to %s", m.what, num(m.lo), num(m.hi))
	case math.IsNaN(*m.v) || *m.v < m.lo || *m.v > m.hi:
		return fmt.Sprintf("%s is %s: %s to %s", m.what, num(*m.v), num(m.lo), num(m.hi))
	}
	return ""
}

// economy checks the block's members, each by itself, then the pairs that depend on each other.
func (c *checker) economy() {
	e := c.m.Economy
	if e == nil {
		return
	}
	if *e == (Economy{}) {
		c.errorf(RuleEconomyEmpty, "economy", "the economy block is empty: state a rule or leave the block out")
	}
	if x := e.XP; x != nil {
		if *x == (EconomyXP{}) {
			c.errorf(RuleEconomyEmpty, "economy.xp", "xp is empty: state majorCamps, otherCamps, minions, workers or "+
				"takedowns, or leave it out")
		}
		for _, m := range []member{
			{"majorCamps", x.MajorCamps, 0, MaxXPFactor, "the major jungle creatures' experience factor"},
			{"otherCamps", x.OtherCamps, 0, MaxXPFactor, "the other jungle creatures' experience factor"},
			{"minions", x.Minions, 0, MaxXPFactor, "the lane minions' experience factor"},
			{"workers", x.Workers, 0, MaxXPFactor, "the well workers' experience factor"},
			{"takedowns", x.Takedowns, 0, MaxXPFactor, "the takedowns' experience factor"},
		} {
			if why := m.refusal(); m.v != nil && why != "" {
				c.errorf(RuleEconomyXP, "economy.xp."+m.path, "%s", why)
			}
		}
	}
	if d := e.DeathTimer; d != nil {
		ok := true
		for _, m := range []member{
			{"shorterBy", d.ShorterBy, MinShorterBy, MaxShorterBy, "the seconds off the death timer"},
			{"until", d.Until, 0, MaxMinute, "the minute until which the full amount applies"},
			{"gone", d.Gone, 0, MaxMinute, "the minute at which nothing is taken off any more"},
		} {
			if why := m.refusal(); why != "" {
				c.errorf(RuleEconomyDeath, "economy.deathTimer."+m.path, "%s", why)
				ok = false
			}
		}
		if ok && *d.Gone < *d.Until {
			c.errorf(RuleEconomyDeath, "economy.deathTimer.gone", "the fade ends at minute %s, before it starts at minute %s",
				num(*d.Gone), num(*d.Until))
		}
	}
	if s := e.BaseSpeed; s != nil {
		for _, m := range []member{
			{"bonus", s.Bonus, MinSpeedBonus, MaxSpeedBonus, "the speed bonus (0.5 is +50%)"},
			{"fade", s.Fade, 0, MaxSpeedSeconds, "the seconds the bonus fades over"},
			{"guardian", s.Guardian, 0, MaxSpeedSeconds, "the seconds the Guardian counts as fighting"},
		} {
			if why := m.refusal(); why != "" {
				c.errorf(RuleEconomySpeed, "economy.baseSpeed."+m.path, "%s", why)
			}
		}
	}
	if p := e.PowerLevel; p != nil {
		m := member{"vim", whole(p.Vim), MinPowerVim, MaxPowerVim, "the vim per power level"}
		if why := m.refusal(); why != "" {
			c.errorf(RuleEconomyPower, "economy.powerLevel."+m.path, "%s", why)
		}
	}
	if t := e.TakedownVim; t != nil {
		ok := true
		for _, m := range []member{
			{"base", whole(t.Base), 0, MaxTakedownVim, "the vim at equal power levels"},
			{"perLevelAbove", whole(t.PerLevelAbove), 0, MaxPerLevel, "the vim for each level above"},
			{"perLevelBelow", whole(t.PerLevelBelow), 0, MaxPerLevel, "the vim for each level below"},
			{"min", whole(t.Min), 0, MaxTakedownVim, "the least vim"},
			{"max", whole(t.Max), 0, MaxTakedownVim, "the most vim"},
			{"shutdown", whole(t.Shutdown), 1, MaxShutdown, "the levels that make a shutdown"},
		} {
			if why := m.refusal(); why != "" {
				c.errorf(RuleEconomyVim, "economy.takedownVim."+m.path, "%s", why)
				ok = false
			}
		}
		if ok && *t.Min > *t.Max {
			c.errorf(RuleEconomyVim, "economy.takedownVim.min", "min %d is above max %d", *t.Min, *t.Max)
		}
		if e.PowerLevel == nil {
			c.errorf(RuleEconomyVim, "economy.takedownVim", "takedown vim by power level needs the power level: state "+
				"economy.powerLevel")
		}
	}
	if s := e.PermanentStats; s != nil {
		path := "economy.permanentStats.price"
		price := member{"price", whole(s.Price), 1, MaxItemPrice, "the price of a purchase"}
		if why := price.refusal(); why != "" {
			c.errorf(RulePermanent, path, "%s", why)
		} else if v := c.m.powerVim(); v > 0 && *s.Price%v != 0 {
			c.warnf(RulePermanent, path, "the price %d is no multiple of the %d vim per power level: a purchase doesn't "+
				"always raise the power level by the same", *s.Price, v)
		}
		path = "economy.permanentStats.stats"
		if s.Stats != nil && len(s.Stats) == 0 {
			c.errorf(RulePermanent, path, "stats names no entry: name one (%s) or leave stats out", strings.Join(PermanentBasics, ", "))
		}
		for _, n := range s.statEntries() {
			if !slices.Contains(PermanentBasics, n) {
				c.errorf(RulePermanent, path+"."+n, "no entry %q: the entries are %s", n, strings.Join(PermanentBasics, ", "))
				continue
			}
			if len(s.Stats[n]) == 0 {
				c.errorf(RulePermanent, path+"."+n, "%s has no stats: give at least one or leave the entry out", n)
			}
			for _, f := range statFaults(s.Stats[n]) {
				c.errorf(RulePermanent, path+"."+n+"."+f.stat, "%s", f.why)
			}
		}
	}
}

// moreLess is a factor in words: "30% less", "50% more", "none"; "" for 1.
func moreLess(f float64) string {
	switch p := math.Round((f-1)*1e6) / 1e4; {
	case f == 0:
		return "none"
	case p == 0:
		return ""
	case p < 0:
		return num(-p) + "% less"
	default:
		return num(p) + "% more"
	}
}

// economyLines are DescribeMod's lines of the block.
func economyLines(e *Economy) []string {
	if e == nil {
		return nil
	}
	var lines []string
	if x := e.XP; x != nil {
		t := ""
		for _, f := range []struct {
			v    *float64
			what string
		}{{x.MajorCamps, "major jungle creatures"}, {x.OtherCamps, "other jungle creatures"}, {x.Minions, "lane minions"},
			{x.Workers, "well workers"}, {x.Takedowns, "takedowns"}} {
			if f.v == nil || moreLess(*f.v) == "" {
				continue
			}
			if t == "" {
				t = "Experience: " + f.what + " give " + moreLess(*f.v)
			} else {
				t += ", " + f.what + " " + moreLess(*f.v)
			}
		}
		if t != "" {
			lines = append(lines, t+".")
		}
	}
	if d := e.DeathTimer; d != nil && d.ShorterBy != nil && d.Until != nil && d.Gone != nil {
		t := fmt.Sprintf("Death timer: %s s shorter until minute %s", num(*d.ShorterBy), num(*d.Until))
		if *d.Gone > *d.Until {
			t += fmt.Sprintf(", then fading to no change at minute %s", num(*d.Gone))
		}
		lines = append(lines, t+".")
	}
	if s := e.BaseSpeed; s != nil && s.Bonus != nil && s.Fade != nil && s.Guardian != nil {
		t := fmt.Sprintf("Base speed: you move %s%% faster in your base", num(*s.Bonus*100))
		if *s.Fade > 0 {
			t += fmt.Sprintf(", fading over %s s after you leave it", num(*s.Fade))
		}
		t += "; damage ends it"
		if *s.Guardian > 0 {
			t += fmt.Sprintf(", and nobody gets it within %s s of your Guardian fighting", num(*s.Guardian))
		}
		lines = append(lines, t+".")
	}
	if p := e.PowerLevel; p != nil && p.Vim != nil {
		lines = append(lines, fmt.Sprintf("Power level: one level for every %d vim of items (consumables and spells don't "+
			"count).", *p.Vim))
	}
	if t := e.TakedownVim; t != nil && t.Base != nil && t.PerLevelAbove != nil && t.PerLevelBelow != nil && t.Min != nil &&
		t.Max != nil && t.Shutdown != nil {
		s := fmt.Sprintf("Takedown vim: %d", *t.Base)
		if *t.PerLevelAbove > 0 {
			s += fmt.Sprintf(", %d more for each power level the victim is above you", *t.PerLevelAbove)
		}
		if *t.PerLevelBelow > 0 {
			s += fmt.Sprintf(", %d less for each level below", *t.PerLevelBelow)
		}
		lines = append(lines, s+fmt.Sprintf(", between %d and %d; kill streaks don't count.", *t.Min, *t.Max),
			fmt.Sprintf("Shutdown: a takedown of a player %s or more above the attackers' average.",
				plural(*t.Shutdown, "power level")))
	}
	if s := e.PermanentStats; s != nil && s.Price != nil {
		t := fmt.Sprintf("Permanent stats: with six Legendary items you can buy a basic item's stats for %d vim, as often "+
			"as you like; they last for the rest of the match", *s.Price)
		if e.PowerLevel != nil {
			t += " and count for the power level"
		}
		lines = append(lines, t+".")
		var own []string
		for _, n := range PermanentBasics {
			if st := s.Stats[n]; len(st) > 0 {
				own = append(own, "Extra "+n+" gives "+statsText(st))
			}
		}
		if len(own) > 0 {
			lines = append(lines, wrap("Instead of the basic item's stats: ", own, "; ", ".")...)
		}
	}
	return lines
}
