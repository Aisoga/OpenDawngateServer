package modc

import "dawngate/server/internal/setup/mapc"

// MergeRules is the rules a game with the mod plays on a map: the mod's rules over the map's own, per leaf member
// (decided 2026-12-18): a member the mod sets wins, a member it leaves out keeps the map's (so a mod that sets no
// victory keeps a map's own kill race). The mod is the
// game mode the creator picked on top of the map, and its own rating board needs its rules on every map. Nil when
// neither has rules; the arguments are not changed.
func MergeRules(mapRules, modRules *mapc.Rules) *mapc.Rules {
	if mapRules == nil && modRules == nil {
		return nil
	}
	a, b := mapRules, modRules
	if a == nil {
		a = &mapc.Rules{}
	}
	if b == nil {
		b = &mapc.Rules{}
	}
	out := &mapc.Rules{StartLevel: pick(b.StartLevel, a.StartLevel), LobbyPreset: a.LobbyPreset}
	if b.LobbyPreset != "" {
		out.LobbyPreset = b.LobbyPreset
	}
	if a.Victory != nil || b.Victory != nil {
		x, y := orZero(a.Victory), orZero(b.Victory)
		out.Victory = &mapc.VictoryRules{Kills: pick(y.Kills, x.Kills), Minutes: pick(y.Minutes, x.Minutes),
			Bindings: pick(y.Bindings, x.Bindings)}
	}
	if a.Respawn != nil || b.Respawn != nil {
		x, y := orZero(a.Respawn), orZero(b.Respawn)
		out.Respawn = &mapc.RespawnRules{Base: pick(y.Base, x.Base), PerLevel: pick(y.PerLevel, x.PerLevel),
			PerMinute: pick(y.PerMinute, x.PerMinute)}
	}
	if a.Minions != nil || b.Minions != nil {
		x, y := orZero(a.Minions), orZero(b.Minions)
		out.Minions = &mapc.MinionRules{FirstWave: pick(y.FirstWave, x.FirstWave), Every: pick(y.Every, x.Every)}
	}
	if a.Gold != nil || b.Gold != nil {
		x, y := orZero(a.Gold), orZero(b.Gold)
		out.Gold = &mapc.GoldRules{Start: pick(y.Start, x.Start), PerMinute: pick(y.PerMinute, x.PerMinute),
			From: pick(y.From, x.From), Kills: pick(y.Kills, x.Kills)}
	}
	if a.XP != nil || b.XP != nil {
		x, y := orZero(a.XP), orZero(b.XP)
		out.XP = &mapc.XPRules{Speed: pick(y.Speed, x.Speed)}
	}
	if a.Bindings != nil || b.Bindings != nil {
		x, y := orZero(a.Bindings), orZero(b.Bindings)
		out.Bindings = &mapc.BindingRules{Respawn: pick(y.Respawn, x.Respawn)}
	}
	if a.Wells != nil || b.Wells != nil {
		x, y := orZero(a.Wells), orZero(b.Wells)
		out.Wells = &mapc.WellRules{OpensAt: pick(y.OpensAt, x.OpensAt), Relock: pick(y.Relock, x.Relock),
			Gold: pick(y.Gold, x.Gold)}
	}
	if a.Surrender != nil || b.Surrender != nil {
		x, y := orZero(a.Surrender), orZero(b.Surrender)
		out.Surrender = &mapc.SurrenderRules{After: pick(y.After, x.After), Allowed: pick(y.Allowed, x.Allowed)}
	}
	return out
}

// MergeFor is the rules a game with mod plays on map m and their check against the map (mapc's rules.* on the
// merged rules, with the map's tuning and Bindings: a Binding race the map can't reach is refused). The map is not
// changed.
func MergeFor(m *mapc.Map, mod *Mod) (*mapc.Rules, []mapc.Finding) {
	var modRules *mapc.Rules
	if mod != nil {
		modRules = mod.Rules
	}
	merged := MergeRules(m.Rules, modRules)
	cp := *m
	cp.Rules = merged
	return merged, mapc.CheckRules(&cp)
}

// pick is the mod's value when it has one, else the map's (a copy, so the result shares nothing).
func pick[T any](mod, mp *T) *T {
	p := mp
	if mod != nil {
		p = mod
	}
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func orZero[T any](p *T) *T {
	if p == nil {
		return new(T)
	}
	return p
}
