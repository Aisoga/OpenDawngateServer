package blaze

import (
	"database/sql"
	"fmt"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"dawngate/server/internal/content"
	"dawngate/server/internal/economy"
	"dawngate/server/internal/fire"
	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/logging"
	"dawngate/server/internal/store"
	"dawngate/server/internal/tdf"
)

// ECON2 (M36): one ownership rule for every reader.

// econ2Fixture is a server with the fixture content plus a sold ward (wardskin_east), optionally the two custom skins of
// the skin-own fixture, a store (in memory, or a file for the ledger's rollback) and the economy on or off.
type econ2Fixture struct {
	t                     *testing.T
	s                     *Server
	c                     *content.Content
	shaper                content.Item // ember: the custom skins' shaper (its catalogID is the SKIN_0x key)
	frost, east           content.Item // a shipped skin and a ward, sold with the economy on
	lantern, herald       content.Item // the default ward and an announcer pack
	ember, ash            content.CustomSkin
	log                   *strings.Builder
	frostKey, frostChoice string // the saved choice SKIN_0x<ember> = <frost>
}

func newEcon2Fixture(t *testing.T, on, customs bool, storeIni, path string) *econ2Fixture {
	t.Helper()
	c := loadFixtureContent(t)
	titleStone(c)
	c.Items = append(c.Items, content.Item{CatalogID: 0x10000F01, Name: "wardskin_east", Type: "ward",
		ItemType: content.ItemWardSkin, Status: content.StatusNone, Asset: "wardskin_east.Noun", Title: "Eastern Harmony",
		MaxOwnable: 1})
	if err := reindex(t, c); err != nil {
		t.Fatal(err)
	}
	f := &econ2Fixture{t: t, c: c, log: &strings.Builder{}}
	for _, it := range c.Items {
		switch it.Name {
		case "ember":
			f.shaper = it
		case "ember_frost":
			f.frost = it
		case "wardskin_east":
			f.east = it
		case "lantern":
			f.lantern = it
		case "Herald":
			f.herald = it
		}
	}
	f.ember = content.CustomSkin{Name: "fixture_ember", Shaper: f.shaper.Shaper, CatalogID: content.SkinCatalogID("fixture_ember"),
		Title: "Ember Fixture"}
	f.ash = content.CustomSkin{Name: "fixture_ash", Shaper: f.shaper.Shaper, CatalogID: content.SkinCatalogID("fixture_ash"),
		Title: "Ash Fixture"}
	if customs {
		if err := c.AddCustomSkins([]content.CustomSkin{f.ember, f.ash}); err != nil {
			t.Fatal(err)
		}
	}
	var sf *economy.StoreFile
	if storeIni != "" {
		var err error
		if sf, err = economy.ParseStoreFile(strings.NewReader(storeIni), "store.ini"); err != nil {
			t.Fatal(err)
		}
	}
	tb, err := economy.Build(c, economy.Settings{On: on, File: sf})
	if err != nil {
		t.Fatal(err)
	}
	st := store.New()
	if path != "" {
		if st, err = openTestStore(t, path); err != nil {
			t.Fatal(err)
		}
	}
	f.s = &Server{Content: c, Store: st, Log: logging.New(f.log), Economy: tb,
		Policy:       Policy{Owned: content.OwnStarter, StartEC: DefaultStartEC, StartPC: DefaultStartPC, FTUEDone: true},
		ShaperSelect: ShaperSelect{On: true}, SkinTrust: MapTrust{All: true}}
	f.frostKey, f.frostChoice = fmt.Sprintf("SKIN_0x%X", f.shaper.CatalogID), fmt.Sprint(f.frost.CatalogID)
	return f
}

// account logs a new account in and gives it the new-account content (a first login's grant).
func (f *econ2Fixture) account(name, policy string) store.Account {
	f.t.Helper()
	a, _, err := f.s.Store.Login(name, time.Unix(1_800_000_000, 0))
	if err != nil {
		f.t.Fatal(err)
	}
	f.s.Policy.Owned = policy
	return f.s.grant(a)
}

func (f *econ2Fixture) update(id int64, fn func(a *store.Account)) store.Account {
	f.t.Helper()
	a, err := f.s.Store.Update(id, fn)
	if err != nil {
		f.t.Fatal(err)
	}
	return a
}

func (f *econ2Fixture) admin(id int64) {
	f.t.Helper()
	if err := f.s.Store.SetRole(id, store.RoleAdmin); err != nil {
		f.t.Fatal(err)
	}
}

// roster is the account's shaper select entry as createGame carries it (the skin guard's lacking skins: none when the
// trust is all).
func (f *econ2Fixture) roster(id int64) gmshost.RosterEntry {
	f.t.Helper()
	spec := &gmshost.CreateGame{Roster: []gmshost.RosterEntry{{}}}
	f.s.shaperSelectSpec(nil, spec, []*hostedPlayer{{userID: id}})
	return spec.Roster[0]
}

// items is the login's item list (getCompleteData's ITEM) as a map.
func (f *econ2Fixture) items(id int64) map[uint32]uint32 {
	f.t.Helper()
	a, _ := f.s.Store.Account(id)
	m := map[uint32]uint32{}
	for _, it := range InventoryOf(a, f.c, f.s.econ(), f.s.ownerOf(a, nil)) {
		m[it.CatalogID] = it.Count
	}
	return m
}

// catalog is the account's getCatalog offers by catalogID.
func (f *econ2Fixture) catalog(id int64) map[uint32]Offer {
	f.t.Helper()
	a, _ := f.s.Store.Account(id)
	v, offers := f.s.catalogFor(&Request{Server: f.s, Conn: &Conn{Session: &Session{Account: a}}})
	if v != f.s.econ().Version() {
		f.t.Errorf("account %d: catalog version %q, want %q", id, v, f.s.econ().Version())
	}
	m := map[uint32]Offer{}
	for _, o := range offers {
		m[o.CatalogID] = o
	}
	return m
}

// buy runs a Waypoints purchase of one item for the account as its connection would, and returns the error code (0 =
// bought) and the reply.
func (f *econ2Fixture) buy(id int64, it uint32) (uint16, []byte) {
	f.t.Helper()
	a, _ := f.s.Store.Account(id)
	body, err := tdf.Decode(purchaseRequest(fmt.Sprint(it), it, 0, f.s.econ().Version(), 1))
	if err != nil {
		f.t.Fatal(err)
	}
	r := &Request{Server: f.s, Conn: &Conn{Session: &Session{Account: a}}, Body: body}
	reply := f.s.purchase(r, true)
	return r.errCode, reply
}

func (f *econ2Fixture) ledger(id int64) []store.LedgerEntry {
	f.t.Helper()
	rows, err := f.s.Store.Ledger(id, 0, 50)
	if err != nil {
		f.t.Fatal(err)
	}
	return rows
}

// skinsOf lists the roster's skins under the ember shaper.
func (f *econ2Fixture) skinsOf(e gmshost.RosterEntry) []string { return e.Skins[f.shaper.Asset] }

// A new account gets no cosmetic row under either --owned policy (ECON2, R4.D2); the rule owns the default ones: with
// the economy off every shipped skin, ward and announcer pack (play as before), with it on The Lantern and the
// announcer packs only. Shapers stay as the policy grants them, whatever the economy.
func TestEcon2NewAccountsNoCosmetics(t *testing.T) {
	for _, on := range []bool{false, true} {
		for _, policy := range []string{content.OwnAll, content.OwnStarter} {
			name := fmt.Sprintf("on %v, %s", on, policy)
			f := newEcon2Fixture(t, on, true, "", "")
			a := f.account("new@x.io", policy)
			for id := range a.Items {
				if it, _ := f.c.Item(id); it.Cosmetic() {
					t.Errorf("%s: a cosmetic row %s", name, it.Name)
				}
			}
			e := f.roster(a.UserID)
			items := f.items(a.UserID)
			wantSkins, wantWards := []string{f.frost.Asset}, []string{f.lantern.Asset, f.east.Asset}
			if on {
				wantSkins, wantWards = nil, []string{f.lantern.Asset}
			}
			if !slices.Equal(f.skinsOf(e), wantSkins) || !slices.Equal(e.Wards, wantWards) ||
				!slices.Equal(e.Announcers, []string{f.herald.Asset}) {
				t.Errorf("%s: skins %v, wards %v, announcers %v", name, e.Skins, e.Wards, e.Announcers)
			}
			if (items[f.frost.CatalogID] == 1) == on || (items[f.east.CatalogID] == 1) == on ||
				items[f.lantern.CatalogID] != 1 || items[f.herald.CatalogID] != 1 ||
				items[f.ember.CatalogID] != 0 || items[f.ash.CatalogID] != 0 {
				t.Errorf("%s: ITEM %v", name, items)
			}
			owned := 0
			for _, s := range e.Shapers {
				if s.Flags&gmshost.ShaperOwned != 0 {
					owned++
				}
			}
			if owned != 2 { // the fixture's two titled shapers: both granted by all and starter
				t.Errorf("%s: %d shapers owned", name, owned)
			}
			if !strings.Contains(f.log.String(), fmt.Sprintf("granted %d items (%s)", len(a.Items), policy)) {
				t.Errorf("%s: log:\n%s", name, f.log)
			}
		}
	}
}

// The login's item list is the effective ownership (ECON2, R4.D3): with the economy off an --owned all account's list
// is the one its rows gave before ECON2 (so its getCompleteData bytes stay), whether the rows hold the cosmetics (an
// older account) or not (a new one); an admin's adds every cosmetic, a free or local-trust custom skin its skin.
func TestEcon2LoginItemList(t *testing.T) {
	f := newEcon2Fixture(t, false, true, "", "")
	before := map[uint32]uint32{} // what Grant(all) gave before ECON2: every typed item, not testing-only, not custom
	for _, it := range f.c.Items {
		if it.ItemType != content.ItemInvalid && !it.TestingOnly && !it.Custom {
			before[it.CatalogID] = max(it.MaxOwnable, 1)
		}
	}
	fresh := f.account("new@x.io", content.OwnAll)
	old := f.account("old@x.io", content.OwnAll)
	f.update(old.UserID, func(a *store.Account) { maps.Copy(a.Items, before) })
	if got := f.items(fresh.UserID); !reflect.DeepEqual(got, before) {
		t.Errorf("a new all account, off: %v, want %v", got, before)
	}
	if got := f.items(old.UserID); !reflect.DeepEqual(got, before) {
		t.Errorf("an older all account, off: %v, want %v", got, before)
	}

	on := newEcon2Fixture(t, true, true, "", "")
	p := on.account("p@x.io", content.OwnStarter)
	adm := on.account("adm@x.io", content.OwnStarter)
	on.admin(adm.UserID)
	got := on.items(adm.UserID)
	for _, id := range []uint32{on.frost.CatalogID, on.east.CatalogID, on.lantern.CatalogID, on.herald.CatalogID,
		on.ember.CatalogID, on.ash.CatalogID} {
		if got[id] != 1 {
			t.Errorf("admin: %#x missing from %v", id, got)
		}
	}
	free, err := ParseSkinsFree("fixture_ash", on.c)
	if err != nil {
		t.Fatal(err)
	}
	on.s.SkinsFree = free
	if got := on.items(p.UserID); got[on.ash.CatalogID] != 1 || got[on.ember.CatalogID] != 0 || got[on.frost.CatalogID] != 0 {
		t.Errorf("skins_free fixture_ash: %v", got)
	}
	on.s.SkinsFree = SkinAccess{All: true} // --local-trust (This PC): every custom skin, still no shipped one
	if got := on.items(p.UserID); got[on.ash.CatalogID] != 1 || got[on.ember.CatalogID] != 1 || got[on.frost.CatalogID] != 0 {
		t.Errorf("local trust: %v", got)
	}
}

// A held skin (an admin-only test skin; here Frost Ember by store.ini) is invisible to everyone but its holders and
// the admins: no offer in a player's catalog (hidden everywhere in the client), not in its roster or item list, a
// purchase finds no offer; its holder and an admin get the offer without a price ("Reward Only") and the skin.
func TestEcon2HeldSkin(t *testing.T) {
	f := newEcon2Fixture(t, true, false, "Frost Ember = held\n", "")
	p := f.account("p@x.io", content.OwnStarter)
	h := f.account("h@x.io", content.OwnStarter)
	f.update(h.UserID, func(a *store.Account) { a.Items[f.frost.CatalogID] = 1 }) // an admin's grant
	adm := f.account("adm@x.io", content.OwnStarter)
	f.admin(adm.UserID)
	frost := f.frost.CatalogID
	if _, ok := f.catalog(p.UserID)[frost]; ok {
		t.Error("a player's catalog has the held skin's offer")
	}
	if slices.Contains(f.skinsOf(f.roster(p.UserID)), f.frost.Asset) || f.items(p.UserID)[frost] != 0 {
		t.Error("a player owns the held skin")
	}
	if code, _ := f.buy(p.UserID, frost); code != ErrBGEProductNotFound {
		t.Errorf("a player's purchase: %#x, want no offer", code)
	}
	for _, who := range []store.Account{h, adm} {
		o, ok := f.catalog(who.UserID)[frost]
		if !ok || o.Priced() {
			t.Errorf("account %d: offer %+v %v, want one without a price", who.UserID, o, ok)
		}
		if !slices.Contains(f.skinsOf(f.roster(who.UserID)), f.frost.Asset) || f.items(who.UserID)[frost] != 1 {
			t.Errorf("account %d doesn't own the held skin", who.UserID)
		}
		if code, _ := f.buy(who.UserID, frost); code != ErrBGEPaymentMethodUnavailable {
			t.Errorf("account %d's purchase: %#x, want no price", who.UserID, code)
		}
	}
}

// A purchase (ECON2, R4.D5): the ledger row purchase in the same transaction as the debit and the item; a failing
// ledger write takes the whole purchase back; two purchases of one skin at once: one wins, the other is refused as
// owned, and the account pays once.
func TestEcon2PurchaseLedger(t *testing.T) {
	path := filepath.Join(t.TempDir(), store.FileName)
	f := newEcon2Fixture(t, true, true, "[custom]\nfixture_ember = 900\n", path)
	p := f.account("p@x.io", content.OwnStarter)
	code, reply := f.buy(p.UserID, f.frost.CatalogID)
	if code != 0 {
		t.Fatalf("frost: error %#x", code)
	}
	body, _ := tdf.Decode(reply)
	if pc, _ := body.Int("PCBL"); pc != 250 {
		t.Errorf("PCBL %d", pc)
	}
	rows := f.ledger(p.UserID)
	if len(rows) != 1 || rows[0].Kind != store.LedgerPurchase || rows[0].Currency != store.CurrencyWaypoints ||
		rows[0].Delta != -750 || rows[0].Balance != 250 || rows[0].CatalogID != f.frost.CatalogID ||
		rows[0].Note != fmt.Sprintf("offer %d", f.frost.CatalogID) || rows[0].Ref != "" {
		t.Errorf("ledger %+v", rows)
	}

	// rollback: the ledger refuses its row (a trigger on a second connection), so nothing of the purchase stays
	f.update(p.UserID, func(a *store.Account) { a.PC = 2000 })
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TRIGGER econ2_refuse BEFORE INSERT ON ledger BEGIN SELECT RAISE(ABORT, 'econ2 test'); END`); err != nil {
		t.Fatal(err)
	}
	before, _ := f.s.Store.Account(p.UserID)
	if code, _ := f.buy(p.UserID, f.east.CatalogID); code != ErrSystem {
		t.Errorf("east with the ledger refusing: %#x, want ErrSystem", code)
	}
	after, _ := f.s.Store.Account(p.UserID)
	if after.PC != 2000 || after.Items[f.east.CatalogID] != 0 || after.Commerce != before.Commerce || len(f.ledger(p.UserID)) != 1 {
		t.Errorf("after the failed purchase: PC %d, east %d, commerce %+v (was %+v), %d ledger rows", after.PC,
			after.Items[f.east.CatalogID], after.Commerce, before.Commerce, len(f.ledger(p.UserID)))
	}
	if _, err := db.Exec(`DROP TRIGGER econ2_refuse`); err != nil {
		t.Fatal(err)
	}
	if code, _ := f.buy(p.UserID, f.east.CatalogID); code != 0 || len(f.ledger(p.UserID)) != 2 {
		t.Errorf("east again: %#x, %d ledger rows", code, len(f.ledger(p.UserID)))
	}

	// two purchases of one custom skin at once (two clients of one account): one wins
	q := f.account("q@x.io", content.OwnStarter) // 1000 Waypoints, the skin 900
	codes := make([]uint16, 2)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			codes[i], _ = f.buy(q.UserID, f.ember.CatalogID)
		}()
	}
	close(start)
	wg.Wait()
	slices.Sort(codes)
	got, _ := f.s.Store.Account(q.UserID)
	if !slices.Equal(codes, []uint16{0, ErrBGEInvalidItem}) || got.PC != 100 || got.Items[f.ember.CatalogID] != 1 ||
		len(f.ledger(q.UserID)) != 1 {
		t.Errorf("two at once: codes %#x, PC %d, item %d, %d ledger rows", codes, got.PC, got.Items[f.ember.CatalogID],
			len(f.ledger(q.UserID)))
	}
	if log := f.log.String(); !strings.Contains(log, "fixture_ember: already owned") || !strings.Contains(log, "econ2 test") {
		t.Errorf("log:\n%s", log)
	}
}

// The saved choices at login (ECON2, R4.D3): with the economy on a saved skin or ward naming a shipped item the account
// doesn't own is dropped (one log line, nothing at a second login); an owned one, an announcer pack (default) and a
// custom skin's choice stay; with the economy off nothing is dropped. The login path calls it (after withhold).
func TestEcon2SavedChoicesAtLogin(t *testing.T) {
	choices := func(f *econ2Fixture, skin string) map[string]string {
		return map[string]string{f.frostKey: skin, "WARD": fmt.Sprint(f.east.CatalogID),
			"ANNOUNCER": fmt.Sprint(f.herald.CatalogID), "Video.Width": "1280"}
	}
	off := newEcon2Fixture(t, false, true, "", "")
	a := off.account("a@x.io", content.OwnStarter)
	a = off.update(a.UserID, func(x *store.Account) { maps.Copy(x.Settings, choices(off, off.frostChoice)) })
	if got := off.s.dropUnownedChoices(a); !reflect.DeepEqual(got.Settings, a.Settings) {
		t.Errorf("off: %v", got.Settings)
	}

	f := newEcon2Fixture(t, true, true, "", "")
	p := f.account("p@x.io", content.OwnStarter)
	p = f.update(p.UserID, func(x *store.Account) { maps.Copy(x.Settings, choices(f, f.frostChoice)) })
	got := f.s.dropUnownedChoices(p)
	if want := map[string]string{"ANNOUNCER": fmt.Sprint(f.herald.CatalogID), "Video.Width": "1280"}; !reflect.DeepEqual(got.Settings, want) {
		t.Errorf("on: %v, want %v", got.Settings, want)
	}
	if stored, _ := f.s.Store.Account(p.UserID); !reflect.DeepEqual(stored.Settings, got.Settings) {
		t.Errorf("stored: %v", stored.Settings)
	}
	line := fmt.Sprintf("account %d: saved choices of unowned items dropped: %s=ember_frost, WARD=wardskin_east",
		p.UserID, f.frostKey)
	if !strings.Contains(f.log.String(), line) {
		t.Errorf("no %q in the log:\n%s", line, f.log)
	}
	n := strings.Count(f.log.String(), "dropped")
	f.s.dropUnownedChoices(got)
	if strings.Count(f.log.String(), "dropped") != n {
		t.Error("a second login dropped again")
	}

	// owned (a row, the admin role) and a custom skin's choice (never dropped at login) stay
	h := f.account("h@x.io", content.OwnStarter)
	h = f.update(h.UserID, func(x *store.Account) {
		maps.Copy(x.Settings, choices(f, f.frostChoice))
		x.Items[f.frost.CatalogID], x.Items[f.east.CatalogID] = 1, 1
	})
	adm := f.account("adm@x.io", content.OwnStarter)
	adm = f.update(adm.UserID, func(x *store.Account) { maps.Copy(x.Settings, choices(f, f.frostChoice)) })
	f.admin(adm.UserID)
	c := f.account("c@x.io", content.OwnStarter)
	c = f.update(c.UserID, func(x *store.Account) {
		maps.Copy(x.Settings, choices(f, fmt.Sprint(f.ember.CatalogID)))
		x.Items[f.east.CatalogID] = 1
	})
	for _, acct := range []store.Account{h, adm, c} {
		if got := f.s.dropUnownedChoices(acct); !reflect.DeepEqual(got.Settings, acct.Settings) {
			t.Errorf("account %d: %v, want %v", acct.UserID, got.Settings, acct.Settings)
		}
	}

	// through the login: the second login of an account whose saved ward isn't owned
	st := store.New()
	setup := func(s *Server) { s.Store, s.Content, s.Economy, s.Policy = st, f.c, f.s.Economy, f.s.Policy }
	ps := newPipeSessionWith(t, setup)
	ps.login(0, "extendeddataupdate_notification")
	ps.close()
	if _, err := st.Update(store.FirstUserID, func(x *store.Account) { x.Settings["WARD"] = fmt.Sprint(f.east.CatalogID) }); err != nil {
		t.Fatal(err)
	}
	ps = newPipeSessionWith(t, setup)
	ps.login(0, "extendeddataupdate_notification")
	ps.send(ComponentBattlegroundsAccounts, CmdBGAGetUserSettings, 2, nil)
	ps.expect(ComponentBattlegroundsAccounts, CmdBGAGetUserSettings, fire.Reply, 2, "") // no settings left
	if log := ps.close(); !strings.Contains(log, "saved choices of unowned items dropped: WARD=wardskin_east") {
		t.Errorf("login log:\n%s", log)
	}
}

// An updated server's old accounts own what their rows say (ECON2; until the operator's reset, ECON7): an account
// granted under --owned all before ECON2 keeps every skin and ward with the economy on, in its roster, item list and
// saved choices, and can't buy one again.
func TestEcon2OldAccountRowsHonoured(t *testing.T) {
	f := newEcon2Fixture(t, true, true, "", "")
	a := f.account("old@x.io", content.OwnAll)
	a = f.update(a.UserID, func(x *store.Account) {
		for _, it := range f.c.Items { // the pre-ECON2 grant: every shipped cosmetic too
			if it.ItemType != content.ItemInvalid && !it.TestingOnly && !it.Custom {
				x.Items[it.CatalogID] = max(it.MaxOwnable, 1)
			}
		}
		x.Settings[f.frostKey], x.Settings["WARD"] = f.frostChoice, fmt.Sprint(f.east.CatalogID)
	})
	e := f.roster(a.UserID)
	if !slices.Equal(f.skinsOf(e), []string{f.frost.Asset}) || !slices.Equal(e.Wards, []string{f.lantern.Asset, f.east.Asset}) ||
		e.SavedSkins[f.shaper.Asset] != f.frost.Asset {
		t.Errorf("roster: skins %v, wards %v, saved %v", e.Skins, e.Wards, e.SavedSkins)
	}
	if got := f.items(a.UserID); got[f.frost.CatalogID] != 1 || got[f.east.CatalogID] != 1 {
		t.Errorf("ITEM %v", got)
	}
	if got := f.s.dropUnownedChoices(a); !reflect.DeepEqual(got.Settings, a.Settings) {
		t.Errorf("saved choices: %v", got.Settings)
	}
	if code, _ := f.buy(a.UserID, f.frost.CatalogID); code != ErrBGEInvalidItem {
		t.Errorf("buying an owned skin: %#x", code)
	}
}

// shippedOnly is a roster entry without the custom skins (the shipped part the core needs).
func shippedOnly(e gmshost.RosterEntry, customs ...content.CustomSkin) gmshost.RosterEntry {
	custom := map[string]bool{}
	for _, s := range customs {
		custom[s.Noun()] = true
	}
	out := e
	out.Skins, out.SavedSkins = nil, nil
	for def, list := range e.Skins {
		for _, n := range list {
			if !custom[n] {
				if out.Skins == nil {
					out.Skins = map[string][]string{}
				}
				out.Skins[def] = append(out.Skins[def], n)
			}
		}
	}
	for def, n := range e.SavedSkins {
		if !custom[n] {
			if out.SavedSkins == nil {
				out.SavedSkins = map[string]string{}
			}
			out.SavedSkins[def] = n
		}
	}
	return out
}

// Custom skins never restrict the core (R4.D8), on the ownership side, with the economy on and off: for an account
// that bought a shipped skin and a ward, holds a custom skin and saved choices of both, the shipped skins, the wards,
// the announcer packs, the shapers, the shipped part of its item list and catalog, and the game's start are the same
// as on a server without custom skins when (1) the skin's package failed to build (not loaded; a store.ini line names
// it), (2) the skin guard withholds the custom skins in the game, (3) the operator removed the package of the bought
// custom skin (its row is dormant, a purchase finds no offer, it returns with the package) and (4) the player's client
// runs without Start-Client (no skin hello: every custom skin lacking).
func TestEcon2CustomSkinsNeverRestrictCore(t *testing.T) {
	for _, on := range []bool{false, true} {
		ini := ""
		if on {
			ini = "[custom]\nfixture_ember = 900\n"
		}
		setup := func(f *econ2Fixture) int64 {
			a := f.account("p@x.io", content.OwnStarter)
			f.update(a.UserID, func(x *store.Account) {
				x.Items[f.frost.CatalogID], x.Items[f.east.CatalogID] = 1, 1 // bought
				x.Items[f.ember.CatalogID] = 1                               // bought (on) or granted (off)
				x.Settings[f.frostKey], x.Settings["WARD"] = fmt.Sprint(f.ember.CatalogID), fmt.Sprint(f.east.CatalogID)
			})
			return a.UserID
		}
		shippedItems := func(f *econ2Fixture, id int64) map[uint32]uint32 {
			m := f.items(id)
			delete(m, f.ember.CatalogID)
			delete(m, f.ash.CatalogID)
			return m
		}
		shippedCatalog := func(f *econ2Fixture, id int64) map[uint32]Offer {
			m := f.catalog(id)
			delete(m, f.ember.CatalogID)
			delete(m, f.ash.CatalogID)
			return m
		}
		// the core without any custom skin: the baseline
		base := newEcon2Fixture(t, on, false, "", "")
		bid := setup(base)
		want, wantItems, wantCat := base.roster(bid), shippedItems(base, bid), shippedCatalog(base, bid)
		if len(want.Wards) == 0 || len(want.Shapers) == 0 {
			t.Fatalf("on %v: baseline roster %+v", on, want)
		}

		// (1) and (3): the package isn't loaded (failed to build, or removed after the purchase)
		gone := newEcon2Fixture(t, on, false, ini, "")
		gid := setup(gone)
		if got := gone.roster(gid); !reflect.DeepEqual(got, want) {
			t.Errorf("on %v, package not loaded: roster %+v, want %+v", on, got, want)
		}
		if got := gone.items(gid); !reflect.DeepEqual(got, wantItems) {
			t.Errorf("on %v, package not loaded: ITEM %v (the dormant row must be left out)", on, got)
		}
		if got := gone.catalog(gid); !reflect.DeepEqual(got, wantCat) {
			t.Errorf("on %v, package not loaded: catalog %v", on, got)
		}
		if code, _ := gone.buy(gid, gone.ember.CatalogID); code != ErrBGEProductNotFound {
			t.Errorf("on %v, package not loaded: purchase %#x, want no offer", on, code)
		}
		if a, _ := gone.s.Store.Account(gid); a.Items[gone.ember.CatalogID] != 1 {
			t.Errorf("on %v: the dormant row is gone", on)
		}

		// the package back: the skin is the account's again, the shipped part unchanged
		back := newEcon2Fixture(t, on, true, ini, "")
		kid := setup(back)
		e := back.roster(kid)
		if !slices.Contains(back.skinsOf(e), back.ember.Noun()) || e.SavedSkins[back.shaper.Asset] != back.ember.Noun() {
			t.Errorf("on %v, package back: skins %v, saved %v", on, e.Skins, e.SavedSkins)
		}
		if got := shippedOnly(e, back.ember, back.ash); !reflect.DeepEqual(got, want) {
			t.Errorf("on %v, package back: shipped roster %+v, want %+v", on, got, want)
		}
		if got := shippedItems(back, kid); !reflect.DeepEqual(got, wantItems) {
			t.Errorf("on %v, package back: ITEM %v", on, got)
		}
		if got := shippedCatalog(back, kid); !reflect.DeepEqual(got, wantCat) {
			t.Errorf("on %v, package back: catalog %v", on, got)
		}

		// (2) the skin guard withholds both custom skins in this game, and (4) a client without Start-Client (no
		// connection to ask, no trust: every custom skin lacking); the account and its saved choice stay
		for _, tc := range []struct {
			name   string
			trust  MapTrust
			roster func() gmshost.RosterEntry
		}{
			{"guard", MapTrust{All: true}, func() gmshost.RosterEntry {
				a, _ := back.s.Store.Account(kid)
				var e gmshost.RosterEntry
				ShaperContent(back.c, back.s.econ(), back.s.ownerOf(a,
					map[string]bool{"fixture_ember": true, "fixture_ash": true}), nil, &e)
				return e
			}},
			{"no Start-Client", MapTrust{}, func() gmshost.RosterEntry { return back.roster(kid) }},
		} {
			back.s.SkinTrust = tc.trust
			got := tc.roster()
			got.SkinsLacked = nil // never sent: what the host manager's safety net reads (SKINFALL)
			if slices.Contains(back.skinsOf(got), back.ember.Noun()) || len(got.SavedSkins) != 0 {
				t.Errorf("on %v, %s: the custom skin is offered: %v %v", on, tc.name, got.Skins, got.SavedSkins)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("on %v, %s: roster %+v, want %+v", on, tc.name, got, want)
			}
			if a, _ := back.s.Store.Account(kid); a.Items[back.ember.CatalogID] != 1 || a.Settings[back.frostKey] == "" {
				t.Errorf("on %v, %s: the account changed", on, tc.name)
			}
		}
	}
}
