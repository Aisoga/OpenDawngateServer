package modc

// HostMod is the block the match host gets in createGame.mod (MOD4 sends it, MOD5 plays it): the mod's id and title,
// the build's version (a placeholder until MOD2's build gives the SHA-256), whether the game needs rankgate, the
// levelling schedule as explicit per-level tables, the economy block as mod.json has it, and whether it has items. The C++ side reads the vectors in server/testdata/modrules/
// hostmod.json (as gms reads testdata/maprules).
type HostMod struct {
	ID            string         `json:"id"`
	Title         string         `json:"title"`
	Version       string         `json:"version"`
	NeedsRankGate bool           `json:"needsRankGate"`
	Levelling     *HostLevelling `json:"levelling,omitempty"`
	Economy       *Economy       `json:"economy,omitempty"` // only to a host that names gmshost.FeatureModEconomy
	// Items says that the mod has an items block, so the host must find its shop and every variant item in its own copy
	// (the block itself isn't sent: the build holds it); only to a host that names gmshost.FeatureModItems.
	Items bool `json:"items,omitempty"`
}

// HostLevelling is the levelling schedule: the variant LevelUpTuning's four numbers (the two frequency words with
// rankgate's k and kR in their high halves) and, for levels 1-20 (index 0 is level 1), the Q/W/E and R caps, the
// ability points granted (Level[n].abilityPointsGranted), the start ranks, the levels where the host ranks R itself
// (empty: R ranks by points).
type HostLevelling struct {
	MaxAbilityRank        int       `json:"maxAbilityRank"`
	MaxUltimateRank       int       `json:"maxUltimateRank"`
	AbilityRankFrequency  uint32    `json:"abilityRankFrequency"`
	UltimateRankFrequency uint32    `json:"ultimateRankFrequency"`
	AbilityCaps           []int     `json:"abilityCaps"`
	UltimateCaps          []int     `json:"ultimateCaps"`
	Points                []int     `json:"points"`
	StartRanks            HostRanks `json:"startRanks"`
	UltimateLevels        []int     `json:"ultimateLevels"`
}

// HostRanks are Q's, W's, E's and R's ranks.
type HostRanks struct {
	Q int `json:"q"`
	W int `json:"w"`
	E int `json:"e"`
	R int `json:"r"`
}

// VersionPlaceholder is HostMod's version until a build exists (MOD2).
const VersionPlaceholder = ""

// HostMod is the mod's block for the match host. It assumes the mod passed Check.
func (m *Mod) HostMod() *HostMod {
	h := &HostMod{ID: m.ID, Title: m.Title, Version: VersionPlaceholder, NeedsRankGate: m.NeedsRankGate(),
		Economy: m.Economy, Items: len(m.Items) > 0}
	if p := m.permanent(); p != nil && p.Stats != nil { // the entries' records hold them
		e := *m.Economy
		e.PermanentStats = &PermanentStats{Price: p.Price}
		h.Economy = &e
	}
	if l := m.Levelling; l != nil {
		s := l.Schedule()
		h.Levelling = &HostLevelling{
			MaxAbilityRank: s.AbilityRanks, MaxUltimateRank: s.UltimateRanks,
			AbilityRankFrequency: s.AbilityWord, UltimateRankFrequency: s.UltimateWord,
			AbilityCaps: append([]int{}, s.AbilityCaps[:]...), UltimateCaps: append([]int{}, s.UltimateCaps[:]...),
			Points:         append([]int{}, s.Points[:]...),
			StartRanks:     HostRanks{Q: s.Start[0], W: s.Start[1], E: s.Start[2], R: s.Start[3]},
			UltimateLevels: append([]int{}, s.UltimateLevels...),
		}
	}
	return h
}
