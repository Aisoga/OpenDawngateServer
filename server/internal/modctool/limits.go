package modctool

import (
	"dawngate/server/internal/setup/mapc"
	"dawngate/server/internal/setup/modc"
)

// Range is a number's allowed range and what it is when the mod leaves it out (no default: classic has no such rule).
type Range struct {
	Min     float64  `json:"min"`
	Max     float64  `json:"max"`
	Default *float64 `json:"default,omitempty"`
}

// Limits are the checks' limits and classic's values. TestLimits runs the checks at each end.
type Limits struct {
	Text struct {
		ID          Range `json:"id"` // characters
		Title       Range `json:"title"`
		Description Range `json:"description"`
	} `json:"text"`
	Rules     map[string]Range `json:"rules"` // the rules block's numbers by path ("respawn.base"); left out, a map keeps its own: the defaults are The Dawngate's
	Levelling struct {
		Levels         int   `json:"levels"`
		AbilityRanks   Range `json:"abilityRanks"`
		UltimateRanks  Range `json:"ultimateRanks"`
		GateK          Range `json:"gate.k"`
		GateEvery      Range `json:"gate.every"`
		UltimateLevels Range `json:"ultimateLevels"`
		StartRanks     Range `json:"startRanks"` // at most the rank count too
		PointsPerLevel Range `json:"pointsPerLevel"`
		Points         []int `json:"points"` // classic's at each level, from the copy (getCatalog)
	} `json:"levelling"`
	Shapers struct {
		HealthLevel1 Range `json:"health.level1"`
		HealthSameAt Range `json:"health.sameAt"`
		Scale        Range `json:"scale"`
		MaxEdits     int   `json:"maxEdits"`
	} `json:"shapers"`
	Abilities struct {
		Values        Range `json:"values"` // how many an exception has
		MaxExceptions int   `json:"maxExceptions"`
	} `json:"abilities"`
	Economy struct {
		XP          map[string]Range `json:"xp"`
		DeathTimer  map[string]Range `json:"deathTimer"`
		BaseSpeed   map[string]Range `json:"baseSpeed"`
		PowerLevel  map[string]Range `json:"powerLevel"`
		TakedownVim map[string]Range `json:"takedownVim"`
	} `json:"economy"`
	Items struct {
		Price    Range `json:"price"`
		MaxItems int   `json:"maxItems"`
	} `json:"items"`
	PermanentStats struct {
		Price   Range    `json:"price"`
		Entries []string `json:"entries"` // the entries' names; each one's stats are Basic_<name>'s unless the mod gives them
	} `json:"permanentStats"`
}

func between(lo, hi float64) Range { return Range{Min: lo, Max: hi} }

func (r Range) or(def float64) Range {
	r.Default = &def
	return r
}

// limits reads the limits from the compiler's constants; the lower ends that are plain 0 or 1 have none there.
func limits() (l Limits) {
	l.Text.ID = between(modc.MinIDLen, modc.MaxIDLen)
	l.Text.Title = between(1, modc.MaxTitle)
	l.Text.Description = between(0, modc.MaxDescription)

	d := mapc.ShippedTuning["SM_Map_v5"]
	l.Rules = map[string]Range{
		"victory.kills":     between(mapc.MinRaceKills, mapc.MaxRaceKills),
		"victory.minutes":   between(mapc.MinLimitMinutes, mapc.MaxMinutes),
		"victory.bindings":  between(mapc.MinRaceBindings, mapc.MaxRaceBindings),
		"startLevel":        between(mapc.MinStartLevel, mapc.MaxStartLevel).or(1),
		"respawn.base":      between(0, mapc.MaxRespawnBase).or(d.RespawnBase),
		"respawn.perLevel":  between(0, mapc.MaxRespawnGrowth).or(d.RespawnPerLevel),
		"respawn.perMinute": between(0, mapc.MaxRespawnGrowth).or(d.RespawnPerMinute),
		"minions.firstWave": between(0, mapc.MaxFirstWave).or(d.FirstWave),
		"minions.every":     between(mapc.MinWaveEvery, mapc.MaxWaveEvery).or(d.WaveEvery),
		"gold.start":        between(0, mapc.MaxStartGold).or(d.StartGold),
		"gold.perMinute":    between(0, mapc.MaxGoldPerMinute).or(d.GoldPerMinute),
		"gold.from":         between(0, mapc.MaxGoldFrom).or(d.GoldFrom),
		"gold.kills":        between(0, mapc.MaxGoldFactor).or(1),
		"xp.speed":          between(mapc.MinXPSpeed, mapc.MaxXPSpeed).or(1),
		"bindings.respawn":  between(mapc.MinBindingRespawn, mapc.MaxBindingRespawn),
		"wells.opensAt":     between(0, mapc.MaxWellsOpenAt).or(d.WellsOpenAt),
		"wells.relock":      between(mapc.MinWellsRelock, mapc.MaxWellsRelock).or(d.WellsRelock),
		"wells.gold":        between(0, mapc.MaxGoldFactor).or(1),
		"surrender.after":   between(mapc.MinSurrenderAfter, mapc.MaxSurrenderAfter).or(d.SurrenderAfter),
	}

	l.Levelling.Levels = modc.Levels
	l.Levelling.AbilityRanks = between(1, modc.MaxRanks).or(modc.ClassicAbilityRanks)
	l.Levelling.UltimateRanks = between(1, modc.MaxRanks).or(modc.ClassicUltimateRanks)
	l.Levelling.GateK = between(1, modc.MaxGateK).or(modc.ClassicGateK)
	l.Levelling.GateEvery = between(1, modc.MaxGateEvery).or(modc.ClassicGateEvery)
	l.Levelling.UltimateLevels = between(1, modc.Levels)
	l.Levelling.StartRanks = between(0, modc.MaxRanks).or(0)
	l.Levelling.PointsPerLevel = between(0, modc.MaxPointsALevel)

	l.Shapers.HealthLevel1 = between(modc.MinHealthFactor, modc.MaxHealthFactor).or(1)
	l.Shapers.HealthSameAt = between(2, modc.Levels).or(modc.Levels)
	l.Shapers.Scale = between(0, modc.MaxScale)
	l.Shapers.MaxEdits = modc.MaxEdits
	l.Abilities.Values = between(1, modc.MaxRanks)
	l.Abilities.MaxExceptions = modc.MaxExceptions

	xp := between(0, modc.MaxXPFactor).or(1)
	l.Economy.XP = map[string]Range{"majorCamps": xp, "otherCamps": xp, "minions": xp, "workers": xp, "takedowns": xp}
	l.Economy.DeathTimer = map[string]Range{"shorterBy": between(modc.MinShorterBy, modc.MaxShorterBy),
		"until": between(0, modc.MaxMinute), "gone": between(0, modc.MaxMinute)}
	l.Economy.BaseSpeed = map[string]Range{"bonus": between(modc.MinSpeedBonus, modc.MaxSpeedBonus),
		"fade": between(0, modc.MaxSpeedSeconds), "guardian": between(0, modc.MaxSpeedSeconds)}
	l.Economy.PowerLevel = map[string]Range{"vim": between(modc.MinPowerVim, modc.MaxPowerVim)}
	vim, step := between(0, modc.MaxTakedownVim), between(0, modc.MaxPerLevel)
	l.Economy.TakedownVim = map[string]Range{"base": vim, "perLevelAbove": step, "perLevelBelow": step, "min": vim, "max": vim,
		"shutdown": between(1, modc.MaxShutdown)}

	l.Items.Price = between(1, modc.MaxItemPrice)
	l.Items.MaxItems = modc.MaxItems
	l.PermanentStats.Price = between(1, modc.MaxItemPrice)
	l.PermanentStats.Entries = modc.PermanentBasics
	return l
}
