package blaze

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/content"
	"dawngate/server/internal/store"
)

// itemSetContent is the fixture's content with Stone listed and a shop: every match item but the Hop spell, the debug
// item among them as in the game's own list.
func itemSetContent(t *testing.T) *content.Content {
	t.Helper()
	c := loadFixtureContent(t)
	for i := range c.Items {
		if c.Items[i].Name == "stone" {
			c.Items[i].Title = "Stone"
		}
	}
	for _, it := range c.MatchItems {
		if it.Name != "Spell_Hop" {
			c.ItemShop = append(c.ItemShop, it.Name)
		}
	}
	return c
}

// itemSetServer is a server with that content and the UI channel, and its address.
func itemSetServer(t *testing.T) (*tcpServer, string) {
	t.Helper()
	ts := newTCPServer(t, func(s *Server) { s.Content = itemSetContent(t) })
	return ts, attachUI(t, ts)
}

// isState is an itemsets.state line: the shaper, its marked slot, its sets as JSON, and a refusal ("2 name", "" = none).
func isState(shaper string, marked int, sets, refusal string) string {
	e := ""
	if refusal != "" {
		slot, reason, _ := strings.Cut(refusal, " ")
		e = `,"error":{"slot":` + slot + `,"reason":"` + reason + `"}`
	}
	return fmt.Sprintf(`{"event":"itemsets.state","data":{"shaper":"%s","marked":%d,"sets":[%s]%s}}`, shaper, marked, sets, e)
}

func isDone(next string) string { return `{"event":"itemsets.done","data":{"next":"` + next + `"}}` }

// The life of a player's sets over real connections: every change reaches both of the player's connections and nobody
// else, and the events come in their order.
func TestItemSetsOverChannel(t *testing.T) {
	ts, addr := itemSetServer(t)
	a, b := ts.client("alpha@example.com"), ts.client("bravo@example.com")
	ua, ua2, ub := uiConnect(t, addr, a), uiConnect(t, addr, a), uiConnect(t, addr, b)
	step := func(call, args string, want ...string) {
		t.Helper()
		ua.call(call, args)
		for _, line := range want {
			ua.want(line)
			ua2.want(line)
		}
	}
	step(CallItemSetsGet, "", isDone(""))
	step(CallItemSetsGet, `{}`, isDone(""))

	one := `{"slot":2,"name":"Fr\u00fchstart","groups":[{"name":"Start","items":["Basic_Blade","Basic_Blade"]},{"name":"Later","items":[]}]}`
	step(CallItemSetsSave, `{"shaper":"PC_Stone","slot":2,"name":" Frühstart ","groups":[{"name":"Start ","items":["Basic_Blade","Basic_Blade"]},{"name":"Later","items":[]}]}`,
		isState("PC_Stone", 0, one, ""))
	first := `{"slot":1,"name":"One","groups":[{"name":"All","items":["Legendary_Storm"]}]}`
	step(CallItemSetsSave, `{"shaper":"PC_Stone","slot":1,"name":"One","groups":[{"name":"All","items":["Legendary_Storm"]}]}`,
		isState("PC_Stone", 0, first+","+one, ""))
	step(CallItemSetsSetDefault, `{"shaper":"PC_Stone","slot":2}`, isState("PC_Stone", 2, first+","+one, ""))
	step(CallItemSetsSetDefault, `{"shaper":"PC_Stone","slot":1}`, isState("PC_Stone", 1, first+","+one, "")) // the mark moves
	step(CallItemSetsSetDefault, `{"shaper":"PC_Stone","slot":3}`, isState("PC_Stone", 1, first+","+one, "3 empty"))
	step(CallItemSetsSetDefault, `{"shaper":"PC_Stone","slot":2}`, isState("PC_Stone", 2, first+","+one, ""))
	// a save keeps the mark
	one = strings.Replace(one, `Fr\u00fchstart`, "Early", 1)
	step(CallItemSetsSave, `{"shaper":"PC_Stone","slot":2,"name":"Early","groups":[{"name":"Start","items":["Basic_Blade","Basic_Blade"]},{"name":"Later","items":[]}]}`,
		isState("PC_Stone", 2, first+","+one, ""))
	ember := `{"slot":5,"name":"E","groups":[{"name":"X","items":["Consumable_Tonic"]}]}`
	step(CallItemSetsSave, `{"shaper":"PC_Ember","slot":5,"name":"E","groups":[{"name":"X","items":["Consumable_Tonic"]}]}`,
		isState("PC_Ember", 0, ember, ""))
	ub.quiet()

	step(CallItemSetsGet, "", isState("PC_Ember", 0, ember, ""), isState("PC_Stone", 2, first+","+one, ""), isDone(""))
	step(CallItemSetsGet, `{"from":"PC_F"}`, isState("PC_Stone", 2, first+","+one, ""), isDone(""))
	ub.call(CallItemSetsGet, "") // the other player has none
	ub.want(isDone(""))

	step(CallItemSetsSetDefault, `{"shaper":"PC_Stone","slot":0}`, isState("PC_Stone", 0, first+","+one, ""))
	step(CallItemSetsSetDefault, `{"shaper":"PC_Stone","slot":2}`, isState("PC_Stone", 2, first+","+one, ""))
	step(CallItemSetsClear, `{"shaper":"PC_Stone","slot":2}`, isState("PC_Stone", 0, first, "")) // its mark goes with it
	step(CallItemSetsClear, `{"shaper":"PC_Stone","slot":2}`, isState("PC_Stone", 0, first, ""))
	// a set without any item is a clear, whatever its texts
	step(CallItemSetsSave, `{"shaper":"PC_Stone","slot":1,"name":"","groups":[{"name":"<b>","items":[]}]}`, isState("PC_Stone", 0, "", ""))
	step(CallItemSetsSave, `{"shaper":"PC_Ember","slot":5,"groups":[]}`, isState("PC_Ember", 0, "", ""))
	step(CallItemSetsGet, "", isDone(""))
	ub.quiet()
	ua.quiet()
	ua2.quiet()

	log := ts.log.String()
	if n := strings.Count(log, "item sets: player "+itoa(a.id)+", PC_Stone slot 2 cleared"); n != 1 {
		t.Errorf("%d log lines of one clear:\n%s", n, log)
	}
	if strings.Contains(log, "Early") || strings.Contains(log, "hstart") {
		t.Errorf("a set's name in the log:\n%s", log)
	}
}

// Every refusal: its reason, the stored state unchanged with it, and nothing of the arguments in the log.
func TestItemSetsRefusals(t *testing.T) {
	kept := store.ItemSet{Shaper: "PC_Stone", Slot: 2, Name: "Kept", Groups: []store.ItemSetGroup{{Name: "All", Items: []string{"Basic_Blade"}}}}
	good := func(change func(set map[string]any)) string {
		set := map[string]any{"shaper": "PC_Stone", "slot": 2, "name": "N",
			"groups": []any{map[string]any{"name": "H", "items": []string{"Basic_Blade"}}}}
		change(set)
		b, _ := json.Marshal(set)
		return string(b)
	}
	with := func(key string, v any) string { return good(func(set map[string]any) { set[key] = v }) }
	without := func(key string) string { return good(func(set map[string]any) { delete(set, key) }) }
	group := func(name any, items any) any { return []any{map[string]any{"name": name, "items": items}} }
	many := func(n int) []string { return slices.Repeat([]string{"Basic_Blade"}, n) }
	groups := func(n int) []any {
		return slices.Repeat([]any{map[string]any{"name": "H", "items": []string{"Basic_Blade"}}}, n)
	}
	type refusal struct{ call, args, shaper, why string }
	refusals := []refusal{
		{CallItemSetsSave, with("shaper", "PC_Ghost"), "PC_Ghost", "2 shaper"}, // known, not listed
		{CallItemSetsSave, with("shaper", "PC_Stone.Noun"), "", "2 shaper"},
		{CallItemSetsSave, with("shaper", "pc_stone"), "pc_stone", "2 shaper"},
		{CallItemSetsSave, with("shaper", "x\n[blaze] forged"), "", "2 shaper"},
		{CallItemSetsSave, with("shaper", strings.Repeat("A", 65)), "", "2 shaper"},
		{CallItemSetsSave, with("shaper", 7), "", "2 shaper"},
		{CallItemSetsSave, without("shaper"), "", "2 shaper"},
		{CallItemSetsSave, `"forged"`, "", "0 shaper"},
		{CallItemSetsSave, "", "", "0 shaper"},
		{CallItemSetsSave, with("slot", 0), "PC_Stone", "0 slot"},
		{CallItemSetsSave, with("slot", 6), "PC_Stone", "6 slot"},
		{CallItemSetsSave, with("slot", -1), "PC_Stone", "0 slot"},
		{CallItemSetsSave, with("slot", 1.5), "PC_Stone", "0 slot"},
		{CallItemSetsSave, with("slot", "2"), "PC_Stone", "0 slot"},
		{CallItemSetsSave, with("slot", nil), "PC_Stone", "0 slot"},
		{CallItemSetsSave, with("name", ""), "PC_Stone", "2 name"},
		{CallItemSetsSave, with("name", "  "), "PC_Stone", "2 name"},
		{CallItemSetsSave, with("name", strings.Repeat("n", 25)), "PC_Stone", "2 name"},
		{CallItemSetsSave, with("name", strings.Repeat("\U0001F600", 13)), "PC_Stone", "2 name"}, // 26 UTF-16 units
		{CallItemSetsSave, with("name", "a<b"), "PC_Stone", "2 name"},
		{CallItemSetsSave, with("name", "a>b"), "PC_Stone", "2 name"},
		{CallItemSetsSave, with("name", "^HUD!0x1"), "PC_Stone", "2 name"},
		{CallItemSetsSave, with("name", "a\nforged"), "PC_Stone", "2 name"},
		{CallItemSetsSave, with("name", "a\u0085b"), "PC_Stone", "2 name"},
		{CallItemSetsSave, strings.Replace(good(func(map[string]any) {}), `"N"`, `"\ud800"`, 1), "PC_Stone", "2 name"},
		{CallItemSetsSave, with("name", 7), "PC_Stone", "2 name"},
		{CallItemSetsSave, without("name"), "PC_Stone", "2 name"},
		{CallItemSetsSave, with("groups", group("", many(1))), "PC_Stone", "2 heading"},
		{CallItemSetsSave, with("groups", group(strings.Repeat("h", 19), many(1))), "PC_Stone", "2 heading"},
		{CallItemSetsSave, with("groups", group("<b>", many(1))), "PC_Stone", "2 heading"},
		{CallItemSetsSave, with("groups", group("^x", many(1))), "PC_Stone", "2 heading"},
		{CallItemSetsSave, with("groups", group("a\tb", many(1))), "PC_Stone", "2 heading"},
		{CallItemSetsSave, with("groups", group(7, many(1))), "PC_Stone", "2 heading"},
		{CallItemSetsSave, with("groups", []any{"forged"}), "PC_Stone", "2 heading"},
		{CallItemSetsSave, with("groups", groups(6)), "PC_Stone", "2 headings"},
		{CallItemSetsSave, with("groups", "forged"), "PC_Stone", "2 headings"},
		{CallItemSetsSave, with("groups", nil), "PC_Stone", "2 headings"}, // no clear by accident
		{CallItemSetsSave, without("groups"), "PC_Stone", "2 headings"},
		{CallItemSetsSave, with("groups", group("H", many(17))), "PC_Stone", "2 items"},
		{CallItemSetsSave, with("groups", group("H", "forged")), "PC_Stone", "2 items"},
		{CallItemSetsSave, with("groups", group("H", nil)), "PC_Stone", "2 items"},
		{CallItemSetsSave, with("groups", group("H", []string{"Basic_Blade.Item"})), "PC_Stone", "2 item"},
		{CallItemSetsSave, with("groups", group("H", []string{"basic_blade"})), "PC_Stone", "2 item"},
		{CallItemSetsSave, with("groups", group("H", []string{"Consumable_Debug_Gold"})), "PC_Stone", "2 item"},
		{CallItemSetsSave, with("groups", group("H", []string{"Spell_Hop"})), "PC_Stone", "2 item"}, // known, not in the shop
		{CallItemSetsSave, with("groups", group("H", []string{"forged\n"})), "PC_Stone", "2 item"},
		{CallItemSetsSave, with("groups", group("H", []any{7})), "PC_Stone", "2 item"},
		{CallItemSetsSave, with("groups", group("H", []any{nil})), "PC_Stone", "2 item"},
		{CallItemSetsClear, `{"shaper":"forged!","slot":2}`, "", "2 shaper"},
		{CallItemSetsClear, `{"shaper":"PC_Stone","slot":0}`, "PC_Stone", "0 slot"},
		{CallItemSetsClear, `{"shaper":"PC_Stone"}`, "PC_Stone", "0 slot"},
		{CallItemSetsSetDefault, `{"shaper":"forged!","slot":2}`, "", "2 shaper"},
		{CallItemSetsSetDefault, `{"shaper":"PC_Stone","slot":6}`, "PC_Stone", "6 slot"},
		{CallItemSetsSetDefault, `{"shaper":"PC_Stone"}`, "PC_Stone", "0 slot"}, // no unmarking by accident
		{CallItemSetsSetDefault, `{"shaper":"PC_Stone","slot":1}`, "PC_Stone", "1 empty"},
	}
	ts, addr := itemSetServer(t)
	a := ts.client("alpha@example.com")
	acct, _, _ := ts.s.Store.PersonaByID(a.id)
	if _, err := ts.s.Store.SaveItemSet(acct.UserID, kept); err != nil {
		t.Fatal(err)
	}
	if _, err := ts.s.Store.MarkItemSet(acct.UserID, "PC_Stone", 2); err != nil {
		t.Fatal(err)
	}
	stored := `{"slot":2,"name":"Kept","groups":[{"name":"All","items":["Basic_Blade"]}]}`
	seen := map[string]bool{}
	var u *uiClient
	for i, r := range refusals {
		if i%15 == 0 { // the channel's budget of calls is 20 at once: the next ones wait for it to fill again
			if u != nil {
				time.Sleep(1600 * time.Millisecond)
			}
			u = uiConnect(t, addr, a) // and a connection logs only its first five faults
		}
		want := isState(r.shaper, 0, "", r.why)
		if r.shaper == "PC_Stone" {
			want = isState(r.shaper, 2, stored, r.why)
		}
		u.call(r.call, r.args)
		u.want(want)
		_, reason, _ := strings.Cut(r.why, " ")
		seen[reason] = true
	}
	for _, reason := range []string{ItemSetBadShaper, ItemSetBadSlot, ItemSetBadName, ItemSetBadHeading, ItemSetBadHeadings,
		ItemSetBadItems, ItemSetBadItem, ItemSetEmpty} { // ItemSetStore: TestItemSetsStoreFails
		if !seen[reason] {
			t.Errorf("no refusal for %q", reason)
		}
	}
	if log := ts.log.String(); strings.Contains(log, "forged") || !strings.Contains(log, "itemsets.save: refused: shaper") {
		t.Errorf("the log:\n%s", log)
	}
	if sets, err := ts.s.Store.ItemSets(acct.UserID); err != nil || len(sets) != 1 || sets[0].Name != "Kept" || !sets[0].Marked {
		t.Errorf("the stored set: %+v %v", sets, err)
	}
}

// The checks at their limits, without a channel: what is just allowed, and the texts as stored.
func TestCheckItemSet(t *testing.T) {
	c := itemSetContent(t)
	full := store.ItemSet{Shaper: "PC_Ember", Slot: 5, Name: " " + strings.Repeat("\U0001F600", 12) + " "}
	for i := 0; i < ItemSetHeadings; i++ {
		full.Groups = append(full.Groups, store.ItemSetGroup{Name: strings.Repeat("ä", ItemSetHeadingMax)})
	}
	full.Groups[1].Items = slices.Repeat([]string{"Basic_Blade"}, ItemSetItems)
	got, why := CheckItemSet(c, full)
	if why != "" || got.Name != strings.Repeat("\U0001F600", 12) || len(got.Groups) != 5 || got.Groups[0].Items == nil {
		t.Errorf("a full set: %q %+v", why, got)
	}
	if _, why := CheckItemSet(c, store.ItemSet{Shaper: "PC_Ember", Slot: 1, Name: "N", Groups: []store.ItemSetGroup{{Name: "H"}}}); why != ItemSetBadItems {
		t.Errorf("a set without items: %q", why)
	}
	if _, why := CheckItemSet(nil, full); why != ItemSetBadShaper {
		t.Errorf("without content: %q", why)
	}
}

// The same save twice writes the row once, over the channel too; a store that fails is answered with "store".
func TestItemSetsStoreFails(t *testing.T) {
	ts, addr := itemSetServer(t)
	a := ts.client("alpha@example.com")
	u := uiConnect(t, addr, a)
	save := `{"shaper":"PC_Stone","slot":1,"name":"N","groups":[{"name":"H","items":["Basic_Blade"]}]}`
	set := `{"slot":1,"name":"N","groups":[{"name":"H","items":["Basic_Blade"]}]}`
	for i := 0; i < 2; i++ {
		u.call(CallItemSetsSave, save)
		u.want(isState("PC_Stone", 0, set, ""))
	}
	if n := strings.Count(ts.log.String(), "PC_Stone slot 1 saved"); n != 1 {
		t.Errorf("%d writes of the same set", n)
	}
	ts.s.Store.Close()
	u.call(CallItemSetsSave, save)
	u.want(isState("PC_Stone", 0, "", "1 store"))
	u.call(CallItemSetsGet, "") // no answer: itemsets.done would say that there are no sets
	u.quiet()
}

// An item the shop doesn't sell (any more), or the content no longer knows, is left out of the answer; the row keeps it.
func TestItemSetsUnknownItems(t *testing.T) {
	ts, addr := itemSetServer(t)
	a := ts.client("alpha@example.com")
	u := uiConnect(t, addr, a)
	acct, _, _ := ts.s.Store.PersonaByID(a.id)
	if _, err := ts.s.Store.SaveItemSet(acct.UserID, store.ItemSet{Shaper: "PC_Stone", Slot: 3, Name: "Old", Groups: []store.ItemSetGroup{
		{Name: "A", Items: []string{"Gone_Item", "Basic_Blade", "Consumable_Debug_Gold"}}, {Name: "B", Items: []string{"Gone_Item"}}}}); err != nil {
		t.Fatal(err)
	}
	state := isState("PC_Stone", 0, `{"slot":3,"name":"Old","groups":[{"name":"A","items":["Basic_Blade"]},{"name":"B","items":[]}]}`, "")
	u.call(CallItemSetsGet, "")
	u.want(state)
	u.want(isDone(""))
	u.call(CallItemSetsSetDefault, `{"shaper":"PC_Stone","slot":0}`)
	u.want(state)
	if sets, err := ts.s.Store.ItemSets(acct.UserID); err != nil || len(sets[0].Groups[0].Items) != 3 || len(sets[0].Groups[1].Items) != 1 {
		t.Errorf("the stored set: %+v %v", sets, err)
	}
}

// The game's recommended set, as a set's groups: from the content's builds, unsold items left out.
func TestItemSetsRecommended(t *testing.T) {
	ts, addr := itemSetServer(t)
	u := uiConnect(t, addr, ts.client("alpha@example.com"))
	answer := func(shaper, groups string) string {
		return `{"event":"itemsets.recommended","data":{"shaper":"` + shaper + `","groups":[` + groups + `]}}`
	}
	u.call(CallItemSetsRecommended, `{"shaper":"PC_Ember"}`)
	u.want(answer("PC_Ember", `{"name":"Starting Items","items":["Basic_Blade","Consumable_Tonic"]},`+
		`{"name":"Core Items","items":["Legendary_Storm"]},{"name":"","items":["Advanced_Guard"]}`))
	u.call(CallItemSetsRecommended, `{"shaper":"PC_Ghost"}`)
	u.want(answer("PC_Ghost", ""))
	u.call(CallItemSetsRecommended, `{}`)
	u.want(answer("", ""))
	ts.s.Content.ItemBuilds = nil
	u.call(CallItemSetsRecommended, `{"shaper":"PC_Ember"}`)
	u.want(answer("PC_Ember", ""))
}

// The largest account there can be: five full sets for each of the game's 36 shapers and more, every text of the longest
// kind on the wire (a character beyond ASCII is six bytes a UTF-16 unit). Each answer stays within its limits, and the
// portions together bring every shaper once, in order.
func TestItemSetsWorstCase(t *testing.T) {
	const shapers = 60
	c := &content.Content{}
	var want []string
	for i := 0; i < shapers; i++ {
		name := fmt.Sprintf("PC_MerchantPrincess%02d", i)
		c.Items = append(c.Items, content.Item{CatalogID: uint32(0x10000001 + i), Name: name, ItemType: content.ItemShaper,
			Asset: name + ".Noun", Title: name, Shaper: name})
		want = append(want, name)
	}
	item := "Consumable_Potion_HealingPotion" // the game's longest item name
	c.MatchItems, c.ItemShop = []content.MatchItem{{Name: item}}, []string{item}
	ts := newTCPServer(t, func(s *Server) { s.Content = c })
	addr := attachUI(t, ts)
	a := ts.client("alpha@example.com")
	acct, _, _ := ts.s.Store.PersonaByID(a.id)
	for kind, text := range map[string]string{"a BMP character": "字", "a surrogate pair": "\U0001F600", "an escaped &": "&"} {
		units := 1
		if kind == "a surrogate pair" {
			units = 2
		}
		for _, shaper := range want {
			for slot := 1; slot <= store.ItemSetSlots; slot++ {
				set := store.ItemSet{Shaper: shaper, Slot: slot, Name: strings.Repeat(text, PageNameMax/units)}
				for g := 0; g < ItemSetHeadings; g++ {
					set.Groups = append(set.Groups, store.ItemSetGroup{Name: strings.Repeat(text, ItemSetHeadingMax/units)})
				}
				set.Groups[0].Items = slices.Repeat([]string{item}, ItemSetItems)
				set, why := CheckItemSet(c, set)
				if why != "" {
					t.Fatalf("%s: refused: %s", kind, why)
				}
				if _, err := ts.s.Store.SaveItemSet(acct.UserID, set); err != nil {
					t.Fatal(err)
				}
			}
		}
		u := uiConnect(t, addr, a)
		var got []string
		from, portions, largest := "", 0, 0
		for {
			portions++
			u.call(CallItemSetsGet, `{"from":"`+from+`"}`)
			bytes, events := 0, 0
			for {
				u.nc.SetReadDeadline(time.Now().Add(5 * time.Second))
				line, err := u.read()
				if err != nil {
					t.Fatalf("%s: portion %d: %v", kind, portions, err)
				}
				bytes, events = bytes+len(line)+1, events+1
				var e struct {
					Event string
					Data  struct {
						Shaper, Next string
						Sets         []ItemSetView
					}
				}
				if err := json.Unmarshal([]byte(line), &e); err != nil {
					t.Fatal(err)
				}
				if e.Event == EventItemSetsDone {
					from = e.Data.Next
					break
				}
				if e.Event != EventItemSetsState || len(e.Data.Sets) != store.ItemSetSlots {
					t.Fatalf("%s: event %s with %d sets", kind, e.Event, len(e.Data.Sets))
				}
				got = append(got, e.Data.Shaper)
			}
			if bytes > 96<<10 || events > 40 {
				t.Errorf("%s: portion %d: %d bytes, %d events", kind, portions, bytes, events)
			}
			largest = max(largest, bytes)
			if from == "" || portions > shapers {
				break
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: shapers %q", kind, got)
		}
		t.Logf("%s: %d shapers in %d portions, the largest %d bytes", kind, len(got), portions, largest)
		u.nc.Close()
	}

	// many small states: the limit of events cuts, not the bytes
	var small []store.ItemSet
	for _, shaper := range want {
		small = append(small, store.ItemSet{Shaper: shaper, Slot: 1, Name: "n"})
	}
	states, next := itemSetsAnswer(c, small, "")
	if len(states)+1 != itemSetsAnswerEvents || next != want[len(states)] {
		t.Errorf("small sets: %d states, next %q", len(states), next)
	}
	if rest, end := itemSetsAnswer(c, small, next); len(rest) != shapers-len(states) || end != "" || rest[0].Shaper != next {
		t.Errorf("the rest: %d states, next %q", len(rest), end)
	}
}

// The greeting is what it was: the four areas' states and nothing of the item sets, also for a player who has some.
func TestItemSetsNotInGreeting(t *testing.T) {
	ts, addr := itemSetServer(t)
	a := ts.client("alpha@example.com")
	acct, _, _ := ts.s.Store.PersonaByID(a.id)
	if _, err := ts.s.Store.SaveItemSet(acct.UserID, store.ItemSet{Shaper: "PC_Stone", Slot: 1, Name: "N"}); err != nil {
		t.Fatal(err)
	}
	var events []string
	for _, g := range ts.s.UI.Greet(a.id) {
		events = append(events, g.Event)
	}
	want := []string{EventRegionState, EventLeaderboardState, EventProfileState}
	if ts.s.guidedArea() {
		want = append([]string{EventGuidedState}, want...)
	}
	if !slices.Equal(events, want) {
		t.Errorf("the greeting %q, want %q", events, want)
	}
	uiConnect(t, addr, a).quiet() // reads those, then hears nothing more
}
