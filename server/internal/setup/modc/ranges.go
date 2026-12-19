package modc

import "math"

// The value ranges of the ClassAttributes members an edit may change (MODFIX2 R8, shapers.range): a variant record
// with a base health of 0 or a negative speed risks the client, even in only that mod's games. The reference is build
// 854's own records: Shipped is the lowest and highest value over the 37 shapers' ClassAttributes (37 PlayerClasses
// a player picks), Others the highest over all 95 shipped ClassAttributes (minions, camps, objectives) where every
// shaper has 0 (TestRealShaperRanges reads them again from the game). The allowed range is RangeFactor around them:
//
//   - a member a working shaper needs above 0 (Positive): Shipped.min / 4 to Shipped.max x 4;
//   - another member: min(0, 4 x min) to max(0, 4 x max), max taken from Others where every shaper has 0;
//   - a member that is 0 in every shipped record: only 0 (nothing shipped shows what it does; format 1 can't set it).
//
// Check (offline) judges a set value against the range and a scale against the range at both shipped extremes; the
// health block must keep max health at or above baseHealth's floor at every level 1-20 for the shipped extremes.

// RangeFactor is how far a member's range reaches beyond the shipped values.
const RangeFactor = 4.0

// MemberRange is one member's reference and its allowed range.
type MemberRange struct {
	Member         string
	ShippedMin     float64 // over the shapers' ClassAttributes
	ShippedMax     float64
	OthersMax      float64 // over every shipped ClassAttributes, where every shaper has 0 (else 0)
	Positive       bool    // a working shaper needs it above 0
	Min, Max       float64 // the allowed range
	ZeroEverywhere bool    // 0 in every shipped record: only 0 is allowed
}

// fl32 is a float32 literal of the game's as a float64.
func fl32(v float32) float64 { return float64(v) }

// memberRef are the shipped references (build 854; TestRealShaperRanges).
var memberRef = []struct {
	member          string
	min, max, other float32
	positive        bool
}{
	{"baseHealth", 440, 540, 0, true},
	{"baseResourcePoints", 0, 480, 0, false},
	{"baseHealthRegen", 5, 9, 0, false},
	{"baseResourcePointRegen", 0, 50, 0, false},
	{"baseResourcePointPercentRegen", 0, 0, 0, false},
	{"healthPerLevel", 65, 83, 0, true},
	{"resourcePointsPerLevel", 0, 75, 0, false},
	{"healthRegenPerLevel", 0.45, 0.85, 0, false},
	{"resourcePointRegenPerLevel", 0, 0, 0, false},
	{"resourcePointPercentRegenPerLevel", 0, 0, 0, false},
	{"basePower", 0, 0, 78, false},
	{"powerPerLevel", 0, 0, 7, false},
	{"baseHaste", 0, 0, 0, false},
	{"hastePerLevel", 0, 0, 0, false},
	{"baseMovementSpeed", 10.89, 11.77, 0, true},
	{"baseRageDecayRate", 0, 0, 0, false},
	{"baseRageDecayTimer", 0, 0, 0, false},
	{"basicReductionPerLevel", 0, 0, 0, false},
	{"abilityReductionPerLevel", 0, 0, 0, false},
	{"basePhysicalDamageReduction", 10, 21, 0, false},
	{"baseMagicalDamageReduction", 33, 33, 0, false},
	{"physicalDamageReductionPerLevel", 2.8, 3.4, 0, false},
	{"magicalDamageReductionPerLevel", 0, 1.25, 0, false},
	{"attackSpeedPercentPerLevel", 0.016, 0.031, 0, false},
	{"basicAttackDamagePerLevel", 2.16, 2.85, 0, false},
	{"deathTimeBeforeFadeOut", 1.5, 1.5, 0, true},
	{"healthBarOffset", -15, -15, 0, false},
}

// MemberRanges are the ranges of ClassAttributesNumbers, in their order.
var MemberRanges = func() []MemberRange {
	var out []MemberRange
	for _, r := range memberRef {
		mr := MemberRange{Member: r.member, ShippedMin: fl32(r.min), ShippedMax: fl32(r.max), OthersMax: fl32(r.other),
			Positive: r.positive}
		switch {
		case r.positive:
			mr.Min, mr.Max = mr.ShippedMin/RangeFactor, mr.ShippedMax*RangeFactor
		case r.min == 0 && r.max == 0 && r.other == 0:
			mr.ZeroEverywhere = true
		case r.min == 0 && r.max == 0:
			mr.Min, mr.Max = 0, mr.OthersMax*RangeFactor
		default:
			mr.Min, mr.Max = math.Min(0, RangeFactor*mr.ShippedMin), math.Max(0, RangeFactor*mr.ShippedMax)
		}
		out = append(out, mr)
	}
	return out
}()

// memberRange is a member's range (ok false: not an edit's member).
func memberRange(member string) (MemberRange, bool) {
	for _, r := range MemberRanges {
		if r.Member == member {
			return r, true
		}
	}
	return MemberRange{}, false
}

// holds says whether v is within the member's range.
func (r MemberRange) holds(v float64) bool { return v >= r.Min && v <= r.Max }

// HealthFloor is the lowest max health the health block may give a shaper at any level 1-20: baseHealth's floor.
func HealthFloor() float64 {
	r, _ := memberRange("baseHealth")
	return r.Min
}

// lowestHealth is the lowest max health the health block gives at any level 1-20, over the shipped extremes of base
// health and growth (the health is linear in both, so its lowest is at a corner).
func (h *Health) lowestHealth() (health float64, level int) {
	b, _ := memberRange("baseHealth")
	p, _ := memberRange("healthPerLevel")
	health, level = math.Inf(1), 1
	for _, base := range []float64{b.ShippedMin, b.ShippedMax} {
		for _, per := range []float64{p.ShippedMin, p.ShippedMax} {
			nb, np := h.HealthOf(base, per)
			for lv := 1; lv <= Levels; lv++ {
				if v := nb + float64(lv-1)*np; v < health {
					health, level = v, lv
				}
			}
		}
	}
	return health, level
}
