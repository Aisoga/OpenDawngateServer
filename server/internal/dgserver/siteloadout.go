package dgserver

import (
	"dawngate/server/internal/blaze"
	"dawngate/server/internal/site"
	"dawngate/server/internal/store"
)

// The loadout editor's JSON (LOADWEB1): siteData is the website's site.LoadoutData, answered by blaze.Server's
// WebLoadouts and SaveWebPage (blaze/webloadout.go), whose refusals become site.LoadoutRefusal.

var noLoadouts = &site.LoadoutRefusal{Status: 503, Text: "This server has no loadout editor."}

// Loadouts is the editor's read for the account.
func (d *siteData) Loadouts(userID int64) (any, error) {
	if d.loadouts == nil {
		return nil, noLoadouts
	}
	out, ref := d.loadouts.WebLoadouts(userID)
	if ref != nil {
		return nil, loadoutRefusal(ref)
	}
	return out, nil
}

// SaveLoadoutPage stores one page of the account from the editor.
func (d *siteData) SaveLoadoutPage(userID int64, p store.PerkPage) (any, error) {
	if d.loadouts == nil {
		return nil, noLoadouts
	}
	out, ref := d.loadouts.SaveWebPage(userID, p)
	if ref != nil {
		return nil, loadoutRefusal(ref)
	}
	return out, nil
}

func loadoutRefusal(r *blaze.WebRefusal) error {
	return &site.LoadoutRefusal{Status: r.Status, Text: r.Text, Field: r.Field, Problems: r.Problems}
}
