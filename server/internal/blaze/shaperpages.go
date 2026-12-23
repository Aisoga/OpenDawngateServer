package blaze

import (
	"sort"
	"strconv"
	"unicode/utf16"

	"dawngate/server/internal/content"
	"dawngate/server/internal/fire"
	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/store"
)

// Loadouts per shaper (M45, LOADSHAPER). Beside the shared perk
// pages (perkpages.go), which every shaper can use, each shaper a client lists has Policy.ShaperPages pages of its own.
//
//   - A page's id names its shaper and its slot (ShaperPageID), so nothing else has to be stored or sent for it.
//   - A page is stored at its first save. Until then it is made up at every login: empty, named after its shaper.
//   - The client keeps its pages in the login reply's order and lists them in that order in shaper select too, whatever
//     order C8 09 names them in (0x00519800). So a shaper's own pages stand before the shared ones in the reply.

const (
	// DefaultShaperPages is dgserver's --shaper-pages.
	DefaultShaperPages = 10
	// MaxShaperPages is the most --shaper-pages takes: the Loadouts screen has room for the tabs of about 11
	// (LoadoutShapers.as), and ten players' pages for every shaper fit a control line (gmshost.MaxLine) with 10.
	MaxShaperPages = 10
	// pageNameStoredMax is the longest page name stored, in UTF-16 code units: far over the perk screen's own
	// PageNameMax, so that no name of a real client is refused.
	pageNameStoredMax = 64
)

// ShaperPageID is the id of a shaper's own page: the low 23 bits of its item's catalogID, then the slot (1 up) in 8
// bits. So it is under 2^31, and never one of the shared pages' ids (store.IsSharedPage) while those 23 bits aren't 0.
func ShaperPageID(shaper uint32, slot int) uint32 { return shaper&0x7FFFFF<<8 | uint32(slot)&0xFF }

// pageShapers are the shapers with pages of their own, by title: the ones shaper select lists (ShaperContent's rule).
// Two of them with the same page ids can't both have some: the one with the lower catalogID keeps them, and clash names
// the others (none among the game's own shapers).
func pageShapers(c *content.Content) (list []content.Item, clash []string) {
	if c.Empty() {
		return nil, nil
	}
	listed := c.Listed()
	taken := map[uint32]bool{0: true}
	for _, it := range c.Items { // by catalogID
		if it.ItemType != content.ItemShaper || it.TestingOnly || it.Asset == "" || !listed(it) {
			continue
		}
		if key := ShaperPageID(it.CatalogID, 0); taken[key] {
			clash = append(clash, pageShaperTitle(it))
		} else {
			taken[key] = true
			list = append(list, it)
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return pageShaperTitle(list[i]) < pageShaperTitle(list[j]) })
	return list, clash
}

// pageShaperTitle is the shaper's name as a player reads it (its item's own name in content without titles).
func pageShaperTitle(it content.Item) string {
	if it.Title != "" {
		return it.Title
	}
	return it.Name
}

// unsavedPage is a shaper's page nobody saved yet: empty, version 1 like every new page, named "<shaper> <slot>" (its
// name stands beside the shared pages' in shaper select), the shaper's name cut so that the perk screen's field holds it.
func unsavedPage(it content.Item, slot int) store.PerkPage {
	n := " " + strconv.Itoa(slot)
	title := []rune(pageShaperTitle(it))
	for len(title) > 0 && len(utf16.Encode(title))+len(n) > PageNameMax {
		title = title[:len(title)-1]
	}
	return store.PerkPage{ID: ShaperPageID(it.CatalogID, slot), Name: string(title) + n, Version: 1, Status: 1}
}

// shaperPages are the account's pages for one shaper, by slot: the stored ones, the others made up.
func (s *Server) shaperPages(a store.Account, it content.Item) []store.PerkPage {
	out := make([]store.PerkPage, 0, s.Policy.ShaperPages)
	for slot := 1; slot <= s.Policy.ShaperPages; slot++ {
		page := unsavedPage(it, slot)
		if p := a.Page(page.ID); p != nil {
			page = *p
		}
		out = append(out, page)
	}
	return out
}

// clientPages are the pages the account's client gets, in the order shaper select lists them: each shaper's own, then
// the shared ones. With Policy.ShaperPages 0 the shared ones alone, as before M45 (stored shaper pages stay stored).
func (s *Server) clientPages(a store.Account) []store.PerkPage {
	shared := store.SharedPages(a.PerkPages)
	if s.Policy.ShaperPages <= 0 {
		return shared
	}
	shapers, _ := pageShapers(s.Content)
	var out []store.PerkPage
	for _, it := range shapers {
		out = append(out, s.shaperPages(a, it)...)
	}
	return append(out, shared...)
}

// openShaperPage gives a the shaper page with this id if it can have it and it isn't stored yet, for the save that
// follows (a refused save takes it off again: the pages after the returned count).
func (s *Server) openShaperPage(a *store.Account, id uint32) (before int) {
	before = len(a.PerkPages)
	slot := int(id & 0xFF)
	if store.IsSharedPage(id) || slot < 1 || slot > s.Policy.ShaperPages || a.Page(id) != nil {
		return before
	}
	shapers, _ := pageShapers(s.Content)
	for _, it := range shapers {
		if ShaperPageID(it.CatalogID, slot) == id {
			a.PerkPages = append(a.PerkPages[:before:before], unsavedPage(it, slot))
			break
		}
	}
	return before
}

// addShaperPages puts the account's own shaper pages before the shared ones in a roster entry (ShaperContent's), each
// with its shaper: the ones with something on them, since an empty loadout is no choice.
func (s *Server) addShaperPages(a store.Account, e *gmshost.RosterEntry) {
	if s.Policy.ShaperPages <= 0 || len(store.SharedPages(a.PerkPages)) == len(a.PerkPages) {
		return
	}
	var own []gmshost.PerkPage
	shapers, _ := pageShapers(s.Content)
	for _, it := range shapers {
		for slot := 1; slot <= s.Policy.ShaperPages; slot++ {
			if p := a.Page(ShaperPageID(it.CatalogID, slot)); p != nil && len(p.Shapes) > 0 {
				stats := PageStats(s.Content, *p)
				stats.Shaper = it.Asset
				own = append(own, stats)
			}
		}
	}
	e.PerkPages = append(own, e.PerkPages...)
}

// completeDataReply is the account's getCompleteData reply.
func (s *Server) completeDataReply(acct store.Account, b BasicData, items []InventoryItem) []byte {
	return s.pagesReply(acct, func(pages []store.PerkPage) []byte { return CompleteAccountDataReply(b, items, pages) })
}

// pagesReply is build's reply with the account's pages. The client drops a connection whose frame is over its cap, so
// a reply over it goes without the shaper pages that don't fit, the ones nobody saved first (logged).
func (s *Server) pagesReply(acct store.Account, build func([]store.PerkPage) []byte) []byte {
	pages := s.clientPages(acct)
	reply := build(pages)
	if len(reply) <= fire.MaxJumboPayload {
		return reply
	}
	shared := store.SharedPages(pages)
	kept := fitPages(pages, fire.MaxJumboPayload-len(build(shared)))
	s.Log.Logf("blaze", "   account %d: %d of its %d shaper perk pages don't fit into the login reply (%d bytes, at most %d): left out",
		acct.UserID, len(pages)-len(kept), len(pages)-len(shared), len(reply), fire.MaxJumboPayload)
	return build(kept)
}

// fitPages are the pages that fit when the shared ones are in already and room bytes are left: every shared page, then
// the saved shaper pages, then the others, in the order they had.
func fitPages(pages []store.PerkPage, room int) []store.PerkPage {
	room -= 16 // the list's count grows with it
	keep := make([]bool, len(pages))
	for _, unsaved := range []bool{false, true} {
		for i, p := range pages {
			if store.IsSharedPage(p.ID) {
				keep[i] = true
				continue
			}
			if (p.Version <= 1 && len(p.Shapes) == 0) != unsaved {
				continue
			}
			if n := len(perkPages([]store.PerkPage{p})[0].Bytes()) + 1; n <= room { // + 1: the struct's end
				room -= n
				keep[i] = true
			}
		}
	}
	var out []store.PerkPage
	for i, p := range pages {
		if keep[i] {
			out = append(out, p)
		}
	}
	return out
}

// ShaperPagesNote is the start line's part about the shapers' own pages.
func ShaperPagesNote(c *content.Content, n int) string {
	if n <= 0 {
		return "; loadouts per shaper: off (--shaper-pages 0)"
	}
	shapers, clash := pageShapers(c)
	note := "; loadouts per shaper: " + strconv.Itoa(n) + " for each of " + strconv.Itoa(len(shapers)) + " shapers"
	for _, name := range clash {
		note += "; none for " + name + " (its page ids are another shaper's)"
	}
	return note
}
