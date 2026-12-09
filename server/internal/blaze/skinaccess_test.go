package blaze

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/accounts"
	"dawngate/server/internal/content"
	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/logging"
	"dawngate/server/internal/store"
)

// skinOwnFixture is a server with the fixture content, two custom skins of its first shaper and an empty store; its
// shaper select is on.
type skinOwnFixture struct {
	t          *testing.T
	s          *Server
	shaper     content.Item // the custom skins' shaper item (its default skin is its asset)
	ember, ash content.CustomSkin
	log        *strings.Builder

	alpha, bravo int64 // SKINFALL's tests (newFallFixture): the two accounts' user ids
}

func newSkinOwnFixture(t *testing.T) *skinOwnFixture {
	t.Helper()
	c := loadFixtureContent(t)
	titleStone(c)
	f := &skinOwnFixture{t: t}
	for _, it := range c.Items {
		if it.ItemType == content.ItemShaper && !it.TestingOnly && it.Asset != "" && c.Listed()(it) {
			f.shaper = it
			break
		}
	}
	if f.shaper.Asset == "" {
		t.Fatal("the fixture has no listed shaper")
	}
	// catalog ids derived from the name, as skinc gives a package skin (SKINPKG1)
	f.ember = content.CustomSkin{Name: "fixture_ember", Shaper: f.shaper.Shaper, CatalogID: content.SkinCatalogID("fixture_ember"),
		Title: "Ember Fixture"}
	f.ash = content.CustomSkin{Name: "fixture_ash", Shaper: f.shaper.Shaper, CatalogID: content.SkinCatalogID("fixture_ash"),
		Title: "Ash Fixture"}
	if err := c.AddCustomSkins([]content.CustomSkin{f.ember, f.ash}); err != nil {
		t.Fatal(err)
	}
	f.log = &strings.Builder{}
	f.s = &Server{Content: c, Store: store.New(), Log: logging.New(f.log), Policy: DefaultPolicy(),
		ShaperSelect: ShaperSelect{On: true}, SkinTrust: MapTrust{All: true}} // the skin guard: the client holds them
	return f
}

// newAccount logs a new account in under the policy and gives it the new-account content, as a first login does.
func (f *skinOwnFixture) newAccount(name, policy string) store.Account {
	f.t.Helper()
	a, _, err := f.s.Store.Login(name, time.Unix(1_800_000_000, 0))
	if err != nil {
		f.t.Fatal(err)
	}
	f.s.Policy.Owned = policy
	return f.s.grant(a)
}

// roster is the account's shaper select entry as createGame carries it: the custom skins offered under the shaper's
// default skin, and the saved skin.
func (f *skinOwnFixture) roster(userID int64) (offered []string, saved string) {
	f.t.Helper()
	spec := &gmshost.CreateGame{Roster: []gmshost.RosterEntry{{}}}
	f.s.shaperSelectSpec(nil, spec, []*hostedPlayer{{userID: userID}})
	e := spec.Roster[0]
	for _, n := range e.Skins[f.shaper.Asset] {
		if n == f.ember.Noun() || n == f.ash.Noun() {
			offered = append(offered, n)
		}
	}
	return offered, e.SavedSkins[f.shaper.Asset]
}

func (f *skinOwnFixture) saveChoice(userID int64, sk content.CustomSkin) {
	f.t.Helper()
	if _, err := f.s.Store.Update(userID, func(a *store.Account) {
		a.Settings[fmt.Sprintf("SKIN_0x%X", f.shaper.CatalogID)] = fmt.Sprint(sk.CatalogID)
	}); err != nil {
		f.t.Fatal(err)
	}
}

// SKINOWN: a new account owns no custom skin under either --owned policy (not in its inventory, not in its roster,
// a saved choice of one doesn't hold), the store lists each without a price, and the game items still describe them.
func TestSkinOwnNewAccounts(t *testing.T) {
	f := newSkinOwnFixture(t)
	for _, policy := range []string{content.OwnAll, content.OwnStarter} {
		items, _, err := f.s.Content.Grant(policy)
		if err != nil {
			t.Fatal(err)
		}
		if items[f.ember.CatalogID] != 0 || items[f.ash.CatalogID] != 0 {
			t.Errorf("%s: Grant gives a custom skin", policy)
		}
		a := f.newAccount("new-"+policy+"@x.io", policy)
		if a.Items[f.ember.CatalogID] != 0 || a.Items[f.ash.CatalogID] != 0 {
			t.Errorf("%s: the new account holds a custom skin: %v", policy, a.Items)
		}
		f.saveChoice(a.UserID, f.ember)
		if offered, saved := f.roster(a.UserID); len(offered) != 0 || saved != "" {
			t.Errorf("%s: offered %v, saved %q", policy, offered, saved)
		}
	}
	if all, _, _ := f.s.Content.Grant(content.OwnAll); len(all) == 0 {
		t.Fatal("OwnAll granted nothing")
	}
	// each has an offer without a price (the skin page draws a card only for a skin with an offer)
	offers := 0
	for _, o := range OffersOf(f.s.Content, nil) {
		if o.CatalogID == f.ember.CatalogID || o.CatalogID == f.ash.CatalogID {
			offers++
			if o.EC != 0 || o.PC != 0 {
				t.Errorf("a custom skin is sold: %+v", o)
			}
		}
	}
	if offers != 2 {
		t.Errorf("%d custom skin offers, want 2", offers)
	}
	n := 0
	for _, gi := range GameItemsOf(f.s.Content, 0) {
		if gi.CatalogID == f.ember.CatalogID || gi.CatalogID == f.ash.CatalogID {
			n++
		}
	}
	if n != 2 {
		t.Errorf("game items: %d custom skins, want 2", n)
	}
}

// SKINOWN: an admin owns every custom skin (and loses them with the role); a granted account owns that one, its saved
// choice holds; a revoke takes it and the saved choice; a stale row of an earlier build counts as a grant.
func TestSkinOwnAdminGrantRevoke(t *testing.T) {
	f := newSkinOwnFixture(t)
	admin := f.newAccount("boss@x.io", content.OwnAll)
	if err := f.s.Store.SetRole(admin.UserID, store.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	if offered, _ := f.roster(admin.UserID); len(offered) != 2 {
		t.Errorf("admin: offered %v, want both", offered)
	}
	if err := f.s.Store.SetRole(admin.UserID, store.RolePlayer); err != nil {
		t.Fatal(err)
	}
	if offered, _ := f.roster(admin.UserID); len(offered) != 0 {
		t.Errorf("admin role taken: offered %v", offered)
	}

	p := f.newAccount("player@x.io", content.OwnStarter)
	c, changed, cleared, err := accounts.SetSkinByID(f.s.Store, p.UserID, f.ember.CatalogID, true)
	if err != nil || !changed || cleared != 0 || c.UserID != p.UserID {
		t.Fatalf("grant: %+v %v %d %v", c, changed, cleared, err)
	}
	f.saveChoice(p.UserID, f.ember)
	if offered, saved := f.roster(p.UserID); !slices.Equal(offered, []string{f.ember.Noun()}) || saved != f.ember.Noun() {
		t.Errorf("granted: offered %v, saved %q", offered, saved)
	}
	if _, changed, _, _ := accounts.SetSkinByID(f.s.Store, p.UserID, f.ember.CatalogID, true); changed {
		t.Error("a second grant changed something")
	}
	_, changed, cleared, err = accounts.SetSkinByID(f.s.Store, p.UserID, f.ember.CatalogID, false)
	if err != nil || !changed || cleared != 1 {
		t.Fatalf("revoke: %v %d %v", changed, cleared, err)
	}
	got, _ := f.s.Store.Account(p.UserID)
	if got.Items[f.ember.CatalogID] != 0 || got.Settings[fmt.Sprintf("SKIN_0x%X", f.shaper.CatalogID)] != "" {
		t.Errorf("after the revoke: items %v, settings %v", got.Items[f.ember.CatalogID], got.Settings)
	}
	if offered, saved := f.roster(p.UserID); len(offered) != 0 || saved != "" {
		t.Errorf("revoked: offered %v, saved %q", offered, saved)
	}

	// a row from before SKINOWN (the skins branch's --owned all granted it): honoured as a grant
	if _, err := f.s.Store.Update(p.UserID, func(a *store.Account) { a.Items[f.ash.CatalogID] = 1 }); err != nil {
		t.Fatal(err)
	}
	if offered, _ := f.roster(p.UserID); !slices.Equal(offered, []string{f.ash.Noun()}) {
		t.Errorf("stale row: offered %v", offered)
	}

	// refusals: an unknown account, a deleted one
	if _, _, _, err := accounts.SetSkinByID(f.s.Store, 1, f.ember.CatalogID, true); err == nil {
		t.Error("an unknown account: granted")
	}
	if err := f.s.Store.DeleteAccount(p.UserID); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := accounts.SetSkinByID(f.s.Store, p.UserID, f.ember.CatalogID, true); err == nil {
		t.Error("a deleted account: granted")
	}
}

// SKINOWN: --skins-free makes the named skins everyone's (any case), "all" every one; an unknown name is refused;
// local trust (This PC) is every skin (dgserver's skinAccess, tested there) and acts like "all".
func TestSkinOwnFree(t *testing.T) {
	f := newSkinOwnFixture(t)
	p := f.newAccount("player@x.io", content.OwnAll)
	free, err := ParseSkinsFree(" FIXTURE_ASH ", f.s.Content)
	if err != nil {
		t.Fatal(err)
	}
	f.s.SkinsFree = free
	if offered, _ := f.roster(p.UserID); !slices.Equal(offered, []string{f.ash.Noun()}) {
		t.Errorf("one free: offered %v", offered)
	}
	if d := free.Describe(); !strings.Contains(d, "fixture_ash") {
		t.Errorf("describe: %q", d)
	}
	for _, v := range []string{"all", "ALL"} {
		k, err := ParseSkinsFree(v, f.s.Content)
		if err != nil || !k.All {
			t.Fatalf("%q: %+v %v", v, k, err)
		}
		f.s.SkinsFree = k
		if offered, _ := f.roster(p.UserID); len(offered) != 2 {
			t.Errorf("%q: offered %v", v, offered)
		}
	}
	for _, bad := range []string{"fixture_ash,nobody", "shadowassassin_thenine"} {
		if _, err := ParseSkinsFree(bad, f.s.Content); err == nil {
			t.Errorf("%q: taken", bad)
		}
	}
	if k, err := ParseSkinsFree("", f.s.Content); err != nil || k.All || len(k.Free) != 0 {
		t.Errorf("empty: %+v %v", k, err)
	}
	// free access never covers a shipped skin: those stay the inventory's
	shipped := content.Item{Name: "shipped", ItemType: content.ItemShaperSkin}
	if (SkinAccess{All: true}).Owns(shipped) || (SkinAccess{}).ForRole(store.RoleAdmin).Owns(shipped) {
		t.Error("the access covers a shipped skin")
	}
}

// SKINOWN: a custom skin's offer can't be bought with either currency (it has no price).
func TestSkinOwnNotForSale(t *testing.T) {
	f := newSkinOwnFixture(t)
	ps := newPipeSessionWith(t, func(s *Server) {
		s.SkinTrust = MapTrust{All: true} // the client holds the custom skins (ECON8b)
		s.Content = f.s.Content
		s.Policy = Policy{Owned: content.OwnStarter, StartEC: DefaultStartEC, StartPC: DefaultStartPC}
	})
	ps.login(0, "extendeddataupdate_notification")
	proi := fmt.Sprint(f.ember.CatalogID)
	ps.send(0x820, CmdBGEPurchaseWithEC, 2, purchaseRequest(proi, f.ember.CatalogID, 0, CatalogVersion, 1))
	ps.expectError(0x820, CmdBGEPurchaseWithEC, 2, ErrBGEPaymentMethodUnavailable)
	ps.send(0x820, CmdBGEPurchaseWithPC, 3, purchaseRequest(proi, f.ember.CatalogID, 0, CatalogVersion, 1))
	ps.expectError(0x820, CmdBGEPurchaseWithPC, 3, ErrBGEPaymentMethodUnavailable)
	if log := ps.close(); strings.Contains(log, "bought") {
		t.Errorf("a custom skin bought:\n%s", log)
	}
}
