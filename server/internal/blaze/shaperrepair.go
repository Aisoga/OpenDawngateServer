package blaze

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"dawngate/server/internal/content"
	"dawngate/server/internal/progress"
	"dawngate/server/internal/setup/modc"
	"dawngate/server/internal/store"
)

// ModShaperRepairKey is the server setting that marks RepairModShapers as done: its value says what the repair found.
const ModShaperRepairKey = "mod_shaper_repair"

// shaperRepairExamples is how many of the seats left as they are the log names.
const shaperRepairExamples = 10

// ShaperRepair is what RepairModShapers did.
type ShaperRepair struct {
	Already   bool          // the mark was there: nothing done
	Mark      string        // the mark's value (the earlier repair's, when Already)
	Matches   int           // matches played with a mod
	Seats     int           // seats that name their shaper or skin again, the bots' too
	Left      int           // seats left for good: their noun is no variant, or more than one, of what the content knows
	Uncounted int           // people among Seats whose account was left alone: what their game counted can't be told
	Accounts  int           // accounts whose shaper numbers changed
	Missing   int           // accounts the repaired seats name that no longer exist (left out)
	Examples  []string      // of Left: match, seat, noun, mod id; no player
	Took      time.Duration // the whole repair
}

// String is the report for the server's log.
func (r ShaperRepair) String() string {
	if r.Already {
		return "repaired before (" + r.Mark + ")"
	}
	s := fmt.Sprintf("%s, in %d ms", r.Mark, r.Took.Milliseconds())
	if len(r.Examples) > 0 {
		s += "; left for good, for example: " + strings.Join(r.Examples, ", ")
	}
	return s
}

// The repair's reasons to wait for the next start: nothing is done and no mark is set.
var (
	errRepairContent = errors.New("no content to tell the shapers by (done at the next start that has it)")
	errRepairRecount = errors.New("it waits for the recount of the Unrated games, which isn't done (tried again at the next start)")
)

// RepairModShapers gives the stored matches of modded games their shapers back, once (SHAPERFIX). v1.2's match host
// reported the key of the mod's own copy of a shaper or skin Noun (<base>_mod_<mod id>.Noun, modc.VariantName), which
// the content doesn't know, so the seat names no shaper and applyGame counted the game without one. Each such seat of a
// match stored with a mod gets the base Noun whose variant has that key; none or several such Nouns leave it as it is. A
// match without a mod is never read.
//
// A repaired seat of a person is also added to the account's shaper numbers (progress.ImportHistory on the day the game
// ended, without the role, which was counted then), where it is certain that the game counted without its shaper: an
// abandoned game was counted by its seat's noun (countLeftGame), a finished one by playerFinish's, which the seat's
// stats keep. Where those lack it or name another one, the seat alone is repaired (Uncounted). Wins, XP, rewards, roles,
// the Leaderboard's counts and the ratings read no noun and stay.
//
// Everything is written in one transaction with the mark ModShaperRepairKey; with the mark already set it does nothing.
// It must run before the server takes players and after RecountUnrated, whose mark it needs: a recount after it would
// add an Unrated modded game's shaper a second time.
func RepairModShapers(st *store.Store, c *content.Content, now time.Time) (ShaperRepair, error) {
	start := time.Now()
	if v, _, found, err := st.Setting(ModShaperRepairKey); err != nil {
		return ShaperRepair{}, err
	} else if found {
		return ShaperRepair{Already: true, Mark: v}, nil
	}
	if _, _, found, err := st.Setting(UnratedProfileKey); err != nil {
		return ShaperRepair{}, err
	} else if !found {
		return ShaperRepair{}, errRepairRecount
	}
	type game struct {
		ended   time.Time
		seconds float64
		shaper  uint32
		seat    store.MatchSeat
	}
	var rep ShaperRepair
	var seats []store.SeatNoun
	games := map[int64][]game{} // by account, oldest first
	look := newVariantNouns(c)
	for after := int64(0); ; {
		ms, err := st.ModdedMatches(after, recountPage)
		if err != nil {
			return ShaperRepair{}, err
		}
		if len(ms) > 0 && c.Empty() {
			return ShaperRepair{}, errRepairContent
		}
		for _, m := range ms {
			after = m.ID
			rep.Matches++
			mod, _ := store.ParseModRecord(m.Mod) // a record that doesn't parse has no id: its seats are left
			for _, s := range m.Seats {
				if s.Noun == 0 || look.shaperOf(s.Noun) != 0 {
					continue
				}
				base, ok := look.base(mod.ID, s.Noun)
				if !ok {
					rep.Left++
					if len(rep.Examples) < shaperRepairExamples {
						rep.Examples = append(rep.Examples, fmt.Sprintf("match %d seat %d noun %#x mod %q", m.ID, s.Seat, s.Noun, mod.ID))
					}
					continue
				}
				fix := store.SeatNoun{MatchID: m.ID, Seat: s.Seat, Old: s.Noun, New: base}
				finish := uint32(s.Stats[progress.StatNoun]) // playerFinish's: the host's seatStats have no such key
				fix.StatsNew, _ = look.base(mod.ID, finish)
				seats = append(seats, fix)
				rep.Seats++
				if s.Bot || s.UserID == 0 {
					continue
				}
				if m.Reason != LeftGameReason && finish != s.Noun {
					rep.Uncounted++
					continue
				}
				games[s.UserID] = append(games[s.UserID], game{m.Ended, float64(m.DurationMs) / 1000, look.shaperOf(base), s})
			}
		}
		if len(ms) < recountPage {
			break
		}
	}
	var ids []int64
	for _, id := range slices.Sorted(maps.Keys(games)) {
		if _, ok := st.Account(id); ok {
			ids = append(ids, id)
		} else {
			rep.Missing++
		}
	}
	rep.Accounts = len(ids)
	rep.Mark = fmt.Sprintf("%d matches with a mod, %d seats repaired, %d left for good, %d accounts changed", rep.Matches,
		rep.Seats, rep.Left, rep.Accounts)
	if rep.Uncounted > 0 {
		rep.Mark += fmt.Sprintf(", %d repaired seats not added to their account (what the game counted isn't certain)", rep.Uncounted)
	}
	if rep.Missing > 0 {
		rep.Mark += fmt.Sprintf(", %d accounts no longer exist", rep.Missing)
	}
	rep.Mark += ", at " + now.UTC().Format(time.RFC3339)
	done, err := st.RepairSeatNouns(seats, ids, func(a *store.Account) {
		for _, g := range games[a.UserID] {
			a.History = progress.ImportHistory(a.History, now, g.ended, g.shaper, 0, g.seat.Won, seatGame(g.seat), g.seconds)
		}
	}, ModShaperRepairKey, rep.Mark, now)
	if err != nil {
		return ShaperRepair{}, err
	}
	if !done {
		return ShaperRepair{}, errors.New("another process repaired this database meanwhile")
	}
	rep.Took = time.Since(start)
	return rep, nil
}

// variantNouns finds the Noun a mod's variant was made from: the content's shaper and skin Nouns (the package skins'
// too), by the keys of their variants for one mod id.
type variantNouns struct {
	c       *content.Content
	names   []string // "alpha", lower case, each once
	byMod   map[string]map[uint32][]uint32
	shapers map[uint32]uint32 // Content.ShaperOf's answers (0 = none)
}

func newVariantNouns(c *content.Content) *variantNouns {
	v := &variantNouns{c: c, byMod: map[string]map[uint32][]uint32{}, shapers: map[uint32]uint32{}}
	if c == nil {
		return v
	}
	names := map[string]bool{}
	for _, it := range c.Items {
		if it.ItemType != content.ItemShaper && it.ItemType != content.ItemShaperSkin {
			continue
		}
		if name, ok := strings.CutSuffix(strings.ToLower(it.Asset), ".noun"); ok {
			names[name] = true
		}
	}
	v.names = slices.Sorted(maps.Keys(names))
	return v
}

// shaperOf is Content.ShaperOf, 0 for a noun the content doesn't know.
func (v *variantNouns) shaperOf(noun uint32) uint32 {
	id, ok := v.shapers[noun]
	if !ok {
		id, _ = v.c.ShaperOf(noun)
		v.shapers[noun] = id
	}
	return id
}

// base is the Noun whose variant for the mod id has the key noun; false for none or for more than one.
func (v *variantNouns) base(modID string, noun uint32) (uint32, bool) {
	if modID == "" || noun == 0 {
		return 0, false
	}
	keys, ok := v.byMod[modID]
	if !ok {
		keys = map[uint32][]uint32{}
		for _, n := range v.names {
			k := content.AssetID(modc.VariantName(n, modID) + ".Noun")
			keys[k] = append(keys[k], content.AssetID(n+".Noun"))
		}
		v.byMod[modID] = keys
	}
	if hits := keys[noun]; len(hits) == 1 {
		return hits[0], true
	}
	return 0, false
}
