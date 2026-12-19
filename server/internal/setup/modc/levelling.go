package modc

// The levelling block's arithmetic: the exe's cap formulas (LabsPlayer_GetMaxAbilityRank 0x009136A0 with rankgate's
// two pieces: Q/W/E's k in abilityRankFrequency's high half, R's kR in ultimateRankFrequency's), the ultimate's
// levels as rankgate's numbers, the default points and the per-level schedule the match host gets.

// Levels is the levels a schedule covers: 1-20 (the LevelUpTuning's Level[] holds 21 entries, Level[0] unused).
const Levels = 20

// levelCount is the LevelUpTuning's Level[] count every shipped level has (the exe's "count - 2" case: R's cap is
// maxUltimateRank from level 19 on when kR is 0).
const levelCount = 21

// The classic values a member left out keeps.
const (
	ClassicAbilityRanks  = 5
	ClassicUltimateRanks = 3
	ClassicGateK         = 1
	ClassicGateEvery     = 2
	ClassicUltimateEvery = 5 // ultimateRankFrequency
	MaxRanks             = 8 // the engine's 8 slots of a static ability's per-rank arrays
)

// Schedule is a levelling block worked out: every member's value (classic's for those left out), rankgate's two
// words, and the per-level tables (index 0 is level 1).
type Schedule struct {
	AbilityRanks, UltimateRanks int
	K, Every                    int // the Q/W/E gate
	UltimateAuto                bool
	UltimateEvery, KR           int // R's gate: (level - 1 + KR) / UltimateEvery; KR 0 and every 5 by points
	UltimateLevels              []int
	Start                       [4]int // Q, W, E, R
	AbilityCaps                 [Levels]int
	UltimateCaps                [Levels]int
	Points                      [Levels]int
	AbilityWord, UltimateWord   uint32 // abilityRankFrequency, ultimateRankFrequency
}

func intv(p *int, def int) int {
	if p == nil {
		return def
	}
	return *p
}

// starts are the start ranks Q, W, E, R.
func (l *Levelling) starts() [4]int {
	var s [4]int
	if sr := l.StartRanks; sr != nil {
		s = [4]int{intv(sr.Q, 0), intv(sr.W, 0), intv(sr.E, 0), intv(sr.R, 0)}
	}
	return s
}

// gate is the Q/W/E gate's two numbers.
func (l *Levelling) gate() (k, every int) {
	k, every = ClassicGateK, ClassicGateEvery
	if g := l.Gate; g != nil {
		k, every = intv(g.K, k), intv(g.Every, every)
	}
	return k, every
}

// abilityCap is the Q/W/E cap at level: min(ranks, (level + k) / every).
func abilityCap(ranks, k, every, level int) int {
	if every <= 0 {
		return 0
	}
	return min(ranks, (level+k)/every)
}

// ultimateCap is R's cap at level as the patched exe computes it (startWithAbility4 left out: per shaper, MOD5's):
// kR > 0: min(ranks, (level - 1 + kR) / every); kR 0: min(ranks, (level - 1) / every), and ranks from level
// count - 2 on.
func ultimateCap(ranks, kR, every, level int) int {
	if every <= 0 {
		return 0
	}
	if kR == 0 && level >= levelCount-2 {
		return ranks
	}
	return min(ranks, (level-1+kR)/every)
}

// openLevel is the first level (1 or more) at which Q/W/E rank r is open under the gate: r <= (L + k) / every.
func openLevel(r, k, every int) int {
	return max(1, r*every-k)
}

// UltimateGate finds rankgate's numbers for R's automatic levels: the smallest every (1-20), then the smallest kR
// (0 or more; 0 is the exe's own path with its "maximum from level 19" case), for which R's cap equals the rank the
// host gives (start + the levels reached) at every level 1-20. ok false: no such numbers (the levels aren't evenly
// spread as the formula needs).
func UltimateGate(ranks, start int, levels []int) (every, kR int, ok bool) {
	for every = 1; every <= Levels; every++ {
		for kR = 0; kR <= (MaxRanks+1)*every+Levels; kR++ {
			if ultimateMatches(ranks, start, levels, every, kR) {
				return every, kR, true
			}
		}
	}
	return 0, 0, false
}

func ultimateMatches(ranks, start int, levels []int, every, kR int) bool {
	for lv := 1; lv <= Levels; lv++ {
		want := start
		for _, l := range levels {
			if l <= lv {
				want++
			}
		}
		if ultimateCap(ranks, kR, every, lv) != want {
			return false
		}
	}
	return true
}

// DefaultPoints are the points when the block gives none: one a level, none at a level where the ultimate ranks by
// itself, none at level 1 when any start rank is given.
func DefaultPoints(start [4]int, ultimateLevels []int) [Levels]int {
	var p [Levels]int
	for lv := 1; lv <= Levels; lv++ {
		p[lv-1] = 1
	}
	for _, l := range ultimateLevels {
		if l >= 1 && l <= Levels {
			p[l-1] = 0
		}
	}
	if start != [4]int{} {
		p[0] = 0
	}
	return p
}

// Schedule works the block out. It assumes the block passed its checks (levelling.*); an unexpressible ultimate
// gives kR 0 and every 0 (caps 0).
func (l *Levelling) Schedule() *Schedule {
	s := &Schedule{AbilityRanks: intv(l.AbilityRanks, ClassicAbilityRanks),
		UltimateRanks: intv(l.UltimateRanks, ClassicUltimateRanks), Start: l.starts()}
	s.K, s.Every = l.gate()
	s.UltimateLevels = append([]int{}, l.UltimateLevels...)
	if len(l.UltimateLevels) > 0 {
		s.UltimateAuto = true
		s.UltimateEvery, s.KR, _ = UltimateGate(s.UltimateRanks, s.Start[3], l.UltimateLevels)
	} else {
		s.UltimateEvery = ClassicUltimateEvery
	}
	if len(l.Points) == Levels {
		copy(s.Points[:], l.Points)
	} else {
		s.Points = DefaultPoints(s.Start, l.UltimateLevels)
	}
	for lv := 1; lv <= Levels; lv++ {
		s.AbilityCaps[lv-1] = abilityCap(s.AbilityRanks, s.K, s.Every, lv)
		s.UltimateCaps[lv-1] = ultimateCap(s.UltimateRanks, s.KR, s.UltimateEvery, lv)
	}
	s.AbilityWord = uint32(max(s.K-1, 0))<<16 | uint32(s.Every)&0xFFFF
	s.UltimateWord = uint32(s.KR)<<16 | uint32(s.UltimateEvery)&0xFFFF
	return s
}

// Need is the points the ranks take: every Q/W/E rank above its start, and R's when it ranks by points.
func (s *Schedule) Need() int {
	n := 0
	for i := 0; i < 3; i++ {
		n += max(s.AbilityRanks-s.Start[i], 0)
	}
	if !s.UltimateAuto {
		n += max(s.UltimateRanks-s.Start[3], 0)
	}
	return n
}

// Open is how many ranks the points can buy by level lv: every Q/W/E cap above its start, and R's when it ranks by
// points.
func (s *Schedule) Open(lv int) int {
	n := 0
	for i := 0; i < 3; i++ {
		n += max(s.AbilityCaps[lv-1]-s.Start[i], 0)
	}
	if !s.UltimateAuto {
		n += max(s.UltimateCaps[lv-1]-s.Start[3], 0)
	}
	return n
}

// TotalPoints is the points of levels 1-20 together.
func (s *Schedule) TotalPoints() int {
	n := 0
	for _, p := range s.Points {
		n += p
	}
	return n
}

// HealthOf is a shaper's ClassAttributes health under the health block: base' = f x base, perLevel' = perLevel -
// (f - 1) x base / (sameAt - 1); the max health at level sameAt stays base + perLevel x (sameAt - 1).
func (h *Health) HealthOf(base, perLevel float64) (float64, float64) {
	f, n := 1.0, 20
	if h.Level1 != nil {
		f = *h.Level1
	}
	if h.SameAt != nil {
		n = *h.SameAt
	}
	if n < 2 {
		return base, perLevel
	}
	return f * base, perLevel - (f-1)*base/float64(n-1)
}
