package blaze

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/content"
	"dawngate/server/internal/fire"
	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/logging"
	"dawngate/server/internal/store"
	"dawngate/server/internal/tdf"
)

// addShapers puts two more shapers into c.
func addShapers(c *content.Content) {
	for i, name := range []string{"Aster", "Zinnia"} {
		c.Items = append(c.Items, content.Item{CatalogID: 0x7A001001 + uint32(i), Name: name, Title: name, Type: "shaper",
			ItemType: content.ItemShaper, Asset: name + "_Default.Noun", Shaper: "PC_" + name, MaxOwnable: 1})
	}
}

// shaperPagesServer is a server with the fixture content, shaper pages (n for each) and one account logged in on it.
func shaperPagesServer(t *testing.T, n int) (*Server, store.Account, *strings.Builder) {
	t.Helper()
	var log strings.Builder
	c := loadFixtureContent(t)
	addShapers(c) // the fixture lists one
	s := &Server{Content: writeLoad(t, c), Store: store.New(), Log: logging.New(&log), Policy: DefaultPolicy(), Now: time.Now}
	s.Policy.ShaperPages = n
	a, _, err := s.Store.Login("pages@example.com", time.Unix(1_800_000_000, 0))
	if err != nil {
		t.Fatal(err)
	}
	return s, s.ensurePages(s.grant(a)), &log
}

// oneStone is a page's content: one perk shape of s's content.
func oneStone(t *testing.T, s *Server) []store.PerkShape {
	t.Helper()
	for _, p := range s.Content.Perks {
		if p.Kind == content.KindShape && p.CatalogID != 0 {
			return []store.PerkShape{{ID: p.CatalogID, Cell: 5}}
		}
	}
	t.Fatal("no perk shape in the content")
	return nil
}

// The ids of the game's 35 listed shapers' pages can't meet each other's or a shared page's; here the scheme, and what
// two shapers with the same low 23 bits get.
func TestShaperPageIDs(t *testing.T) {
	if id := ShaperPageID(0x99F9017F, 10); id != 0x79017F0A {
		t.Errorf("id %#x", id)
	}
	c := &content.Content{Items: []content.Item{
		{CatalogID: 0x00000005, Name: "Low", Title: "Zed", Type: "shaper", ItemType: content.ItemShaper, Asset: "low.Noun", Shaper: "PC_Low"},
		{CatalogID: 0x00800005, Name: "Same", Title: "Ash", Type: "shaper", ItemType: content.ItemShaper, Asset: "same.Noun", Shaper: "PC_Same"},
		{CatalogID: 0x00800006, Name: "Other", Title: "Bea", Type: "shaper", ItemType: content.ItemShaper, Asset: "other.Noun", Shaper: "PC_Other"},
		{CatalogID: 0x01000000, Name: "Zero", Title: "Nil", Type: "shaper", ItemType: content.ItemShaper, Asset: "zero.Noun", Shaper: "PC_Zero"},
		{CatalogID: 0x01000007, Name: "Test", Title: "Test", Type: "shaper", ItemType: content.ItemShaper, Asset: "test.Noun", Shaper: "PC_Test", TestingOnly: true},
		{CatalogID: 0x01000008, Name: "Weaver", Type: "shaper", ItemType: content.ItemShaper, Asset: "weaver.Noun", Shaper: "PC_Weaver"},
	}}
	list, clash := pageShapers(c)
	var names []string
	for _, it := range list {
		names = append(names, it.Title)
	}
	if !reflect.DeepEqual(names, []string{"Bea", "Zed"}) || !reflect.DeepEqual(clash, []string{"Ash", "Nil"}) {
		t.Errorf("shapers %v, clash %v", names, clash)
	}
	if note := ShaperPagesNote(c, 10); note != "; loadouts per shaper: 10 for each of 2 shapers; none for Ash (its page ids are another shaper's); "+
		"none for Nil (its page ids are another shaper's)" {
		t.Error(note)
	}
	long := unsavedPage(content.Item{CatalogID: 6, Title: "A Shaper With A Very Long Name"}, 10)
	if long.Name != "A Shaper With A Very  10" || long.ID != 0x60A || long.Version != 1 || long.Status != 1 {
		t.Errorf("made up %+v", long)
	}
}

// What the client gets: each shaper's own pages before the shared ones; stored are only the shared ones until a save.
// With --shaper-pages 0 the reply's bytes are the ones without the feature.
func TestShaperPagesReply(t *testing.T) {
	s, a, _ := shaperPagesServer(t, 3)
	shapers, clash := pageShapers(s.Content)
	if len(shapers) < 2 || clash != nil {
		t.Fatalf("%d shapers, clash %v", len(shapers), clash)
	}
	if len(a.PerkPages) != DefaultPerkPages {
		t.Fatalf("%d pages stored", len(a.PerkPages))
	}
	got := s.clientPages(a)
	if len(got) != 3*len(shapers)+DefaultPerkPages || !reflect.DeepEqual(got[3*len(shapers):], a.PerkPages) {
		t.Fatalf("%d pages for %d shapers", len(got), len(shapers))
	}
	for i, it := range shapers {
		for slot := 1; slot <= 3; slot++ {
			p := got[i*3+slot-1]
			if p.ID != ShaperPageID(it.CatalogID, slot) || p.Name != fmt.Sprintf("%s %d", pageShaperTitle(it), slot) || p.Version != 1 || p.Shapes != nil {
				t.Errorf("%s %d: %+v", it.Name, slot, p)
			}
		}
	}
	b := BasicData{}
	st, err := tdf.Decode(s.completeDataReply(a, b, nil))
	if err != nil {
		t.Fatal(err)
	}
	var ids []uint32
	for _, p := range structs(structs(st, "LIST")[0], "PERK") {
		ids = append(ids, DecodePerkPage(p).ID)
	}
	for i, p := range got {
		if i >= len(ids) || ids[i] != p.ID {
			t.Fatalf("the reply's pages %v", ids)
		}
	}
	s.Policy.ShaperPages = 0
	if off := s.completeDataReply(a, b, nil); string(off) != string(CompleteAccountDataReply(b, nil, a.PerkPages)) {
		t.Error("--shaper-pages 0 changed the reply")
	}
}

// A shaper's page is stored at its first save and changes nothing about the shared ones: no page more or less, the
// starter page given once, the next shared page's id and name as without it. A refused save stores nothing. A stored
// page stays when the setting goes down, and comes back with it.
func TestShaperPageSave(t *testing.T) {
	s, a, log := shaperPagesServer(t, 3)
	shapers, _ := pageShapers(s.Content)
	shared := store.ClonePages(a.PerkPages)
	id := ShaperPageID(shapers[1].CatalogID, 2)
	save := func(p store.PerkPage) string {
		t.Helper()
		var why string
		if _, err := s.Store.Update(a.UserID, func(a *store.Account) {
			before := s.openShaperPage(a, p.ID)
			if why = checkPerkPage(p, *a, s.Content); why == "" {
				*a.Page(p.ID) = p
			} else {
				a.PerkPages = a.PerkPages[:before]
			}
		}); err != nil {
			t.Fatal(err)
		}
		return why
	}
	mine := store.PerkPage{ID: id, Name: "Mine", Version: 2, Status: 1, Shapes: oneStone(t, s)}
	for what, c := range map[string]struct {
		p    store.PerkPage
		want string
	}{
		"version 0":          {store.PerkPage{ID: id}, "version 0"},
		"a long name":        {store.PerkPage{ID: id, Version: 2, Name: strings.Repeat("x", 65)}, "a name of 65 characters"},
		"slot 4 of 3":        {store.PerkPage{ID: ShaperPageID(shapers[1].CatalogID, 4), Version: 2}, "the account has no page"},
		"slot 0":             {store.PerkPage{ID: ShaperPageID(shapers[1].CatalogID, 0), Version: 2}, "the account has no page"},
		"no shaper's page":   {store.PerkPage{ID: 0x12345601, Version: 2}, "the account has no page"},
		"an 11th shared one": {store.PerkPage{ID: 11, Version: 2}, "the account has no page 11"},
	} {
		if why := save(c.p); !strings.Contains(why, c.want) {
			t.Errorf("%s: %q, want %q", what, why, c.want)
		}
		if got, _ := s.Store.Account(a.UserID); !reflect.DeepEqual(got.PerkPages, shared) {
			t.Errorf("%s: stored %+v", what, got.PerkPages)
		}
	}
	if why := save(mine); why != "" {
		t.Fatal(why)
	}
	got, _ := s.Store.Account(a.UserID)
	if len(got.PerkPages) != DefaultPerkPages+1 || !reflect.DeepEqual(store.SharedPages(got.PerkPages), shared) || !reflect.DeepEqual(*got.Page(id), mine) {
		t.Fatalf("stored %+v", got.PerkPages)
	}
	if again := s.ensurePages(got); !reflect.DeepEqual(again, got) {
		t.Error("the next login changed the account")
	}
	client := s.clientPages(got)
	if len(client) != 3*len(shapers)+DefaultPerkPages || !reflect.DeepEqual(client[3+1], mine) {
		t.Errorf("the client's page %+v", client[3+1])
	}
	for _, n := range []int{0, 1} {
		s.Policy.ShaperPages = n
		for _, p := range s.clientPages(got) {
			if p.ID == id {
				t.Errorf("--shaper-pages %d sends slot 2", n)
			}
		}
		if again := s.ensurePages(got); again.Page(id) == nil {
			t.Errorf("--shaper-pages %d took the stored page", n)
		}
	}
	// a shared page added after it goes before it, with its own next id and name
	more := got
	more.PerkPages = store.ClonePages(got.PerkPages)
	if p := more.AddPage(); p.ID != 11 || p.Name != "Page 11" || more.PerkPages[10].ID != 11 || more.PerkPages[11].ID != id {
		t.Errorf("added %+v: %+v", p, more.PerkPages)
	}
	if strings.Contains(log.String(), "panic") {
		t.Error(log.String())
	}
}

// An account that has saved only a shaper's page still gets the starter page on its first shared one, once.
func TestShaperPageBeforeStarter(t *testing.T) {
	c := starterContent(t)
	s := &Server{Content: c, Store: store.New(), Log: logging.New(nil), Policy: DefaultPolicy()}
	a, _, err := s.Store.Login("old@example.com", time.Unix(1_800_000_000, 0))
	if err != nil {
		t.Fatal(err)
	}
	a, err = s.Store.Update(a.UserID, func(a *store.Account) {
		a.PerkPages = []store.PerkPage{{ID: 0x12345601, Name: "Mine", Version: 5, Status: 1}}
	})
	if err != nil {
		t.Fatal(err)
	}
	a = s.ensurePages(s.grant(a))
	if len(a.PerkPages) != DefaultPerkPages+1 || a.PerkPages[0].ID != 1 || a.PerkPages[0].Name != content.StarterPageName || a.PerkPages[DefaultPerkPages].Name != "Mine" {
		t.Fatalf("%+v", a.PerkPages)
	}
	if again := s.ensurePages(a); !reflect.DeepEqual(again, a) {
		t.Error("given twice")
	}
}

// A login reply over the client's cap goes without the shaper pages that don't fit, the unsaved ones first.
func TestShaperPagesOverTheCap(t *testing.T) {
	s, a, log := shaperPagesServer(t, MaxShaperPages)
	shapers, _ := pageShapers(s.Content)
	big := make([]store.PerkShape, 16)
	for i := range big {
		big[i] = store.PerkShape{ID: 0x7FFFFFFF, Cell: uint8(i)}
		for g := range 200 {
			big[i].Gems = append(big[i].Gems, store.PerkGem{ID: 0x7FFFFFFF, Socket: uint8(g)})
		}
	}
	saved := 0
	for _, it := range shapers {
		for slot := MaxShaperPages; slot > MaxShaperPages-7; slot-- { // the first three stay unsaved
			a.PerkPages = append(a.PerkPages, store.PerkPage{ID: ShaperPageID(it.CatalogID, slot), Name: "big", Version: 2, Shapes: big})
			saved++
		}
	}
	reply := s.completeDataReply(a, BasicData{}, nil)
	if len(reply) > fire.MaxJumboPayload || len(reply) < fire.MaxJumboPayload/2 {
		t.Errorf("reply of %d bytes", len(reply))
	}
	st, err := tdf.Decode(reply)
	if err != nil {
		t.Fatal(err)
	}
	pages := structs(structs(st, "LIST")[0], "PERK")
	kept := 0
	for _, p := range pages {
		if DecodePerkPage(p).Name == "big" {
			kept++
		}
	}
	if kept == 0 || kept >= saved {
		t.Errorf("%d of %d saved pages", kept, saved)
	}
	for i, p := range pages[len(pages)-DefaultPerkPages:] {
		if DecodePerkPage(p).ID != uint32(i+1) {
			t.Errorf("shared page %d is missing", i+1)
		}
	}
	if !strings.Contains(log.String(), "shaper perk pages don't fit into the login reply") {
		t.Error(log.String())
	}
	// getPerkPageData's reply keeps to the cap as well
	reply = s.pagesReply(a, func(p []store.PerkPage) []byte { return PerkPageDataReply(1, p) })
	if len(reply) > fire.MaxJumboPayload || len(reply) < fire.MaxJumboPayload/2 {
		t.Errorf("getPerkPageData reply of %d bytes", len(reply))
	}
	small := []store.PerkPage{{ID: 0x501, Version: 1}, {ID: 0x502, Version: 2}, {ID: 1, Version: 1}}
	one := len(perkPages(small[1:2])[0].Bytes()) + 1
	if got := fitPages(small, one+16); len(got) != 2 || got[0].ID != 0x502 || got[1].ID != 1 {
		t.Errorf("the saved one first: %+v", got)
	}
}

// The match host's roster: the shared pages for every shaper, a shaper's own only with something on them, named after
// the shaper as its list is.
func TestShaperPagesRoster(t *testing.T) {
	s, a, _ := shaperPagesServer(t, 3)
	shapers, _ := pageShapers(s.Content)
	last := shapers[len(shapers)-1]
	a.PerkPages = append(a.PerkPages,
		store.PerkPage{ID: ShaperPageID(last.CatalogID, 3), Name: "full", Version: 7, Shapes: oneStone(t, s)},
		store.PerkPage{ID: ShaperPageID(shapers[0].CatalogID, 1), Name: "emptied", Version: 3},
		store.PerkPage{ID: ShaperPageID(shapers[0].CatalogID, 9), Name: "slot 9 of 3", Version: 3, Shapes: oneStone(t, s)})
	var e gmshost.RosterEntry
	ShaperContent(s.Content, nil, Owner{Account: a}, nil, &e)
	if len(e.PerkPages) != DefaultPerkPages {
		t.Fatalf("%d shared pages", len(e.PerkPages))
	}
	s.addShaperPages(a, &e)
	if len(e.PerkPages) != DefaultPerkPages+1 || e.PerkPages[0].ID != ShaperPageID(last.CatalogID, 3) || e.PerkPages[0].Version != 7 ||
		e.PerkPages[0].Shaper != last.Asset || e.PerkPages[1].ID != 1 || e.PerkPages[1].Shaper != "" {
		t.Errorf("%+v", e.PerkPages[:2])
	}
	offered := false
	for _, so := range e.Shapers {
		offered = offered || so.Noun == e.PerkPages[0].Shaper
	}
	if !offered {
		t.Errorf("%s isn't the noun of an offered shaper", e.PerkPages[0].Shaper)
	}
}

// Ten players with every page of 35 shapers full (each with as many different stats as the game's perks can give) still
// fit into the line a host with the feature takes.
func TestFullLobbyShaperPagesFit(t *testing.T) {
	page := gmshost.PerkPage{ID: 0x7736110A, Version: 4_000_000_000, Shaper: "PC_LongShaperName_Default.Noun",
		Modifiers: []string{"modifier_Perk_LongName_Passive_One", "modifier_Perk_LongName_Passive_Two"}}
	for i := range 16 { // the sixteen attributes the perks have
		page.Attributes = append(page.Attributes, gmshost.PerkAttribute{Attribute: 60 + i, Op: 1, Milli: -1_234_567})
	}
	var roster []gmshost.RosterEntry
	for i := range 10 {
		e := gmshost.RosterEntry{User: 3_000_000_000 + int64(i), Name: "Longest_Name_016", Index: i, Team: 1}
		for range 35*MaxShaperPages + DefaultPerkPages {
			e.PerkPages = append(e.PerkPages, page)
		}
		roster = append(roster, e)
	}
	lineFits(t, "startGame", gmshost.StartGame{Roster: roster}, gmshost.MaxLine-64<<10)
}

// The website: its pages stay the shared ones; a shaper's page saves by its id, from version 1 on; a refused save
// stores nothing.
func TestShaperPageWebSave(t *testing.T) {
	s, _ := webServer(t)
	addShapers(s.Content)
	user := siteAccount(t, s, "web@example.com")
	s.Policy.ShaperPages = 2
	before, ref := s.WebLoadouts(user)
	if ref != nil || len(before.Pages) != DefaultPerkPages {
		t.Fatalf("%+v: %d pages", ref, len(before.Pages))
	}
	shapers, _ := pageShapers(s.Content)
	if len(shapers) == 0 {
		t.Fatal("this content has no shapers")
	}
	id := ShaperPageID(shapers[0].CatalogID, 2)
	if _, ref := s.SaveWebPage(user, store.PerkPage{ID: id, Name: "x", Version: 2}); ref == nil || ref.Status != 409 {
		t.Errorf("an old version: %+v", ref)
	}
	if a, _ := s.Store.Account(user); a.Page(id) != nil {
		t.Error("a refused save stored the page")
	}
	p, ref := s.SaveWebPage(user, store.PerkPage{ID: id, Name: " Mine ", Version: 1})
	if ref != nil || p.Version != 2 || p.Name != "Mine" {
		t.Errorf("save %+v %+v", p, ref)
	}
	after, _ := s.WebLoadouts(user)
	if len(after.Pages) != DefaultPerkPages || len(after.Shapers) != len(shapers) {
		t.Fatalf("%d pages, %d shapers", len(after.Pages), len(after.Shapers))
	}
	for i, ws := range after.Shapers {
		if ws.ID != shapers[i].CatalogID || ws.Name != pageShaperTitle(shapers[i]) || len(ws.Pages) != 2 ||
			ws.Pages[0].ID != ShaperPageID(ws.ID, 1) || ws.Pages[0].Version != 1 || ws.Pages[0].Name != ws.Name+" 1" {
			t.Errorf("shaper %d: %+v", i, ws)
		}
	}
	if got := after.Shapers[0].Pages[1]; got.ID != id || got.Name != "Mine" || got.Version != 2 {
		t.Errorf("the saved page reads %+v", got)
	}
	s.Policy.ShaperPages = 0
	if off, _ := s.WebLoadouts(user); off.Shapers != nil || len(off.Pages) != DefaultPerkPages {
		t.Errorf("without shaper pages: %d pages, %d shapers", len(off.Pages), len(off.Shapers))
	}
}
