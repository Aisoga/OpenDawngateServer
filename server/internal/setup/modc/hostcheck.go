package modc

import "fmt"

// The match host's own check of a levelling block (MODFIX2 R10): gms/core/mods/schedule.h's CheckLevelling refuses a
// block it can't play, and a mod that builds and is offered but whose games the host refuses at the start is a trap
// for an operator. HostLevellingCheck is that function in Go, refusal for refusal, and Check runs it on the block
// HostMod writes, each refusal under the levelling.* rule that covers it.
// TestHostLevellingRefusals mirrors the host's ModsLevellingRefusals case for case.

// The host's limits (schedule.h).
const (
	hostMaxRank        = 8 // kMaxRank
	hostMaxPointsLevel = 3 // a level grants 0-3 points
)

// hostCapQwe is schedule.h's CapQwe: min(maxRank, (level + 1 + hi) / lo) of the frequency word's halves.
func hostCapQwe(level, maxRank int, word uint32) int {
	lo, hi := int(word&0xFFFF), int(word>>16)
	if lo == 0 {
		return 0
	}
	return min((level+1+hi)/lo, maxRank)
}

// hostCapR is schedule.h's CapR: kR 0 runs the shipped instructions (the maximum from level 19 on).
func hostCapR(level, maxRank int, word uint32) int {
	lo, kr := int(word&0xFFFF), int(word>>16)
	if lo == 0 || level == 0 {
		return 0
	}
	if kr == 0 && level >= 19 {
		return maxRank
	}
	return min((level-1+kr)/lo, maxRank)
}

// HostLevellingCheck is "" when the host can play the block, else the modc rule that covers the host's refusal and
// the host's own text (schedule.h's CheckLevelling, in its order).
func HostLevellingCheck(l *HostLevelling) (rule, why string) {
	switch {
	case l.MaxAbilityRank < 1 || l.MaxAbilityRank > hostMaxRank:
		return RuleLevellingRanks, "maxAbilityRank outside 1-8"
	case l.MaxUltimateRank < 1 || l.MaxUltimateRank > hostMaxRank:
		return RuleLevellingRanks, "maxUltimateRank outside 1-8"
	case l.AbilityRankFrequency&0xFFFF == 0:
		return RuleLevellingGate, "abilityRankFrequency's frequency is 0"
	case l.UltimateRankFrequency&0xFFFF == 0:
		return RuleLevellingUltimate, "ultimateRankFrequency's frequency is 0"
	case len(l.AbilityCaps) != Levels || len(l.UltimateCaps) != Levels || len(l.Points) != Levels:
		return RuleLevellingGate, "abilityCaps, ultimateCaps and points need 20 entries each"
	}
	for _, p := range l.Points {
		if p < 0 || p > hostMaxPointsLevel {
			return RuleLevellingPoints, "a level grants more than 3 points or fewer than 0"
		}
	}
	s := l.StartRanks
	start := [4]int{s.Q, s.W, s.E, s.R}
	for _, v := range start {
		if v < 0 || v > hostMaxRank {
			return RuleLevellingStart, "a start rank outside 0-8"
		}
	}
	if len(l.UltimateLevels) > hostMaxRank {
		return RuleLevellingUltimate, "more than 8 ultimate levels"
	}
	prev := 0
	for _, v := range l.UltimateLevels {
		if v < 1 || v > Levels || v <= prev {
			return RuleLevellingUltimate, "ultimateLevels not rising within 1-20"
		}
		prev = v
	}
	for _, v := range start[:3] {
		if v > l.MaxAbilityRank {
			return RuleLevellingStart, "a Q/W/E start rank above maxAbilityRank"
		}
	}
	if s.R > l.MaxUltimateRank {
		return RuleLevellingStart, "R's start rank above maxUltimateRank"
	}
	if s.R+len(l.UltimateLevels) > l.MaxUltimateRank {
		return RuleLevellingUltimate, "R's start rank plus the ultimate's levels above maxUltimateRank"
	}
	for lv := 1; lv <= Levels; lv++ {
		at := fmt.Sprintf(" at level %d", lv)
		capQ := hostCapQwe(lv, l.MaxAbilityRank, l.AbilityRankFrequency)
		capR := hostCapR(lv, l.MaxUltimateRank, l.UltimateRankFrequency)
		if l.AbilityCaps[lv-1] != capQ {
			return RuleLevellingGate, "abilityCaps differ from abilityRankFrequency's cap" + at
		}
		if l.UltimateCaps[lv-1] != capR {
			return RuleLevellingUltimate, "ultimateCaps differ from ultimateRankFrequency's cap" + at
		}
		reached := 0
		for _, u := range l.UltimateLevels {
			if u >= 1 && lv >= u {
				reached++
			}
		}
		if reached+s.R > capR {
			rule := RuleLevellingUltimate
			if len(l.UltimateLevels) == 0 { // R by points from a start rank: the start rank is what the game refuses
				rule = RuleLevellingStart
			}
			return rule, "the ultimate's planned rank above its cap" + at + " (the game would refuse it)"
		}
	}
	for _, v := range start[:3] {
		if v > l.AbilityCaps[0] {
			return RuleLevellingStart, "a Q/W/E start rank above the level-1 cap"
		}
	}
	return "", ""
}
