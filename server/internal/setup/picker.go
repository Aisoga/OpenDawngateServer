package setup

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"dawngate/server/internal/setup/gamecontent"
	"dawngate/server/internal/setup/moviepatch"
)

// stepPicker installs the client copy's server picker, game\Data\zz_ServerPicker.snap (re/scripts/patch_login_movie.py):
// the copy's own login movie with the picker's class added (moviepatch), made from the copy's LoginScreen.snap, which
// must be the build's. Current means byte for byte what moviepatch makes now. Only for Start-Client's picker mode
// (Setup.Picker); without it the archive is removed (removePicker), since the picker's list file is then missing
// and the login screen is the game's own.
func (s *Setup) stepPicker(step, copy string) bool {
	return s.stepMovie(step, copy, moviepatch.Picker, "the login screen's server picker", "an older picker")
}

// stepLoginAuto installs the login without a form (Start-Client's launcher mode) in the picker's archive,
// game\Data\zz_ServerPicker.snap: the copy's own login movie with the cover's class instead of the picker's
// (moviepatch.LoginAuto) and the cover's status file off. Start-Client writes the status (the server's display name,
// the login name) in place before the game starts (moviepatch.WriteLoginStatus); the setup counts any status as
// another archive and writes it off again (a check counts it as current), so Start-Client writes the status after it. One archive for both
// classes: a setup of any release keeps one or removes it, never leaves two that replace the same movie.
func (s *Setup) stepLoginAuto(step, copy string) bool {
	return s.stepMovie(step, copy, moviepatch.LoginAuto, "the login without a form", "the picker, or an older cover")
}

// stepMatchOptions installs the CREATE GAME dialog's "Fill open seats with bots" check box,
// game\Data\zz_MatchOptions.snap: the copy's own MatchOptionsUI movie (from Battlegrounds.snap, which must be the
// build's) with the check box's class added (moviepatch.MatchOptions). Every player copy gets it: ticked, the class
// ends the game's name with the marker the server reads (blaze.BotFillMarker); unticked it changes nothing. The same
// archive holds the dialog's map list: the maps besides The Dawngate whose archives the copy has (moviepatch.CopyMaps),
// which the class offers in the dialog's map dropdown (none: no dropdown). A step that adds such a map's archive runs
// before this one. Start-Client's front narrows the list in place to the maps the server of each login offers
// (moviepatch.WriteMapList); a check counts such a list as current, the setup writes the copy's list again.
func (s *Setup) stepMatchOptions(step, copy string) bool {
	return s.stepMovie(step, copy, moviepatch.MatchOptions, "the create dialog's bot check box",
		"an older check box or map list")
}

// stepChatRooms installs the class that opens the chat rooms the server marks as open by default,
// game\Data\zz_Chat.snap: the copy's own chat movie (from Global.snap, which must be the build's) with the class added
// (moviepatch.ChatRooms). Every player copy gets it: once per login it joins each room the server puts in a marked
// category (blaze.AutoOpenCategoryMin) and opens its window minimised, without the focus; a server that marks no
// room changes nothing.
func (s *Setup) stepChatRooms(step, copy string) bool {
	return s.stepMovie(step, copy, moviepatch.ChatRooms, "the chat rooms opened by default", "an older chat rooms class")
}

// stepOptions installs the Options menu's "Grab-style drag scroll (middle mouse)" check box, game\Data\zz_Options.snap:
// the copy's own gameplay tab movie (from Options.snap, which must be the build's) with the class that adds one more of
// the tab's own check boxes, OptionDragGrab (moviepatch.Options), the frame rate limit's dropdown beside it and the HUD
// scale's above it (each kept in three hidden check boxes, OptionFpsCapBit0..2, OptionHudScaleBit0..2). Every player copy gets it: the game's Options code loads and saves the
// boxes by name, in the player's Preferences.prop; the labels are the locale step's lines. The same archive holds the
// menu a match's ESC opens with its pause button (moviepatch.PauseMenu), from the same Options.snap.
func (s *Setup) stepOptions(step, copy string) bool {
	return s.stepMovie(step, copy, moviepatch.Options, "the Options menu's drag scroll check box",
		"an older drag scroll check box")
}

// stepAfterAction installs the After Action Review's tabs, game\Data\zz_AfterActionReview.snap: the copy's own review
// movie (from Battlegrounds.snap, which must be the build's) with the tabs' class added (moviepatch.AfterAction) and
// the web root of the server host the copy is set up for (moviepatch.WebRootFile: the root its config packages give
// the web content, the same in a tunnelled copy). Every player copy gets it: after a match the review shows the tabs
// Scoreboard, Match Stats and Recent Games, the last two the server's history pages in a web view.
func (s *Setup) stepAfterAction(step, copy, host string) bool {
	sp := moviepatch.AfterAction
	sp.WebHost = host
	return s.stepMovie(step, copy, sp, "the After Action Review's tabs", "an older tabs class or another server's web root")
}

// stepMatchType installs the play screen's Preferred Region, game\Data\zz_MatchType.snap: the copy's own play screen
// movie (from Battlegrounds.snap, which must be the build's) with the dropdown's class added (moviepatch.MatchType) and
// where the server host the copy is set up for has its UI channel (moviepatch.ChannelFile). Every player copy gets it:
// the play screen shows a Preferred Region dropdown of the server's regions instead of the game's region buttons (none
// on a server with one region), and the same class makes the Practice tab's check box the account's Guided experience
// on a server that has it. A copy set up by an earlier release gets the new archive at its next setup (stepMovie
// compares the bytes), so a player needs nothing but the new Start-Client.
func (s *Setup) stepMatchType(step, copy, host string) bool {
	sp := moviepatch.MatchType
	sp.WebHost = host
	return s.stepMovie(step, copy, sp, "the play screen's Preferred Region", "an older Preferred Region class or another server's channel")
}

// stepPVPLobby installs the party lobby's Preferred Region, game\Data\zz_PVPLobby.snap: the copy's own party lobby movie
// (from Battlegrounds.snap, which must be the build's) with the class added (moviepatch.PVPLobby) and where the server
// host the copy is set up for has its UI channel (moviepatch.ChannelFile). Every player copy gets it: the party lobby
// shows the player's own Preferred Region by the server's name instead of the game's region buttons (nothing on a
// server with one region).
func (s *Setup) stepPVPLobby(step, copy, host string) bool {
	sp := moviepatch.PVPLobby
	sp.WebHost = host
	return s.stepMovie(step, copy, sp, "the party lobby's Preferred Region", "an older party region class or another server's channel")
}

// stepItemShop installs the item shop's inline refund, game\Data\zz_ItemShop.snap: the copy's own shop movie (from
// HUD.snap, which must be the build's) with the refund's class and the class of the player's item sets added
// (moviepatch.ItemShop). Every player copy gets it:
// a purchase made during the current visit to the base wears a badge in the shop, and selecting it turns the shop's
// Sell into Refund for the full price (the server undoes the purchase; its texts are localepatch.HUDLines).
func (s *Setup) stepItemShop(step, copy string) bool {
	return s.stepMovie(step, copy, moviepatch.ItemShop, "the shop's inline refund", "an older refund class")
}

// stepLoadouts installs the Loadouts screen's shaper dropdown, game\Data\zz_Loadouts.snap: the copy's own Loadouts movie
// (from Battlegrounds.snap, which must be the build's) with the dropdown's class added (moviepatch.Loadouts). Every
// player copy gets it: on a server with loadouts per shaper the screen's page tabs show the picked shaper's, or the
// shared ones; on another the class leaves the screen alone.
func (s *Setup) stepLoadouts(step, copy string) bool {
	return s.stepMovie(step, copy, moviepatch.Loadouts, "the Loadouts screen's shaper dropdown", "an older shaper dropdown class")
}

// stepPauseLine installs the HUD's paused line, game\Data\zz_PauseLine.snap: the copy's own HUD alert movie (from
// HUD.snap, which must be the build's) with the line's class added (moviepatch.PauseLine). Every player copy gets it:
// while a match is paused one line under the score bar says so, and counts down to the resume; the client's exe
// (exepatch's pauseline) calls the class, and its texts are localepatch.LabsAlertsLines'.
func (s *Setup) stepPauseLine(step, copy string) bool {
	return s.stepMovie(step, copy, moviepatch.PauseLine, "the paused line", "an older paused line class")
}

// stepCollection installs the Collection's Items category, game\Data\zz_CollectionItems.snap: the copy's own front-end
// movie (UIRuntime.gfx from code.snap, which must be the build's) with the class added (moviepatch.Collection) and the
// item list of the copy's own game data (gamecontent.Build, the content the server's setup writes; moviepatch.ItemList),
// and where the server host the copy is set up for has its UI channel (moviepatch.ChannelFile).
// Every player copy gets it: the Collection's menu shows a category Items whose options show the match items as the
// Collection's own cards.
func (s *Setup) stepCollection(step, copy, host string) bool {
	c, err := gamecontent.Build(copy)
	if err != nil {
		if s.Check {
			return s.report(Missing, step, fmt.Sprintf("the item data of %s: %v", s.show(copy), err))
		}
		return s.report(Failed, step, err.Error())
	}
	sp := moviepatch.Collection
	sp.ItemList = moviepatch.ItemList(c, false)
	sp.WebHost = host
	return s.stepMovie(step, copy, sp, "the Collection's items", "an older Collection class or item list")
}

// stepMovie writes spec's added archive into the copy when it isn't byte for byte what moviepatch makes now.
func (s *Setup) stepMovie(step, copy string, spec moviepatch.Spec, what, older string) bool {
	src := filepath.Join(copy, filepath.FromSlash(spec.Source))
	added := filepath.Join(copy, filepath.FromSlash(spec.Rel))
	source, err := os.ReadFile(src)
	if err != nil {
		if s.Check {
			return s.report(Missing, step, fmt.Sprintf("%s (the copy is incomplete)", s.show(src)))
		}
		return s.report(Failed, step, err.Error())
	}
	if h := sha256.Sum256(source); hex.EncodeToString(h[:]) != s.untouched(spec.Source) {
		return s.report(Failed, step, fmt.Sprintf("%s is not the untouched build-854 file (docs/file_manifest.csv); "+
			"delete %s and start again (it is extracted anew)", s.show(src), copy))
	}
	want, err := spec.BuildMaps(source, moviepatch.CopyMaps(filepath.Dir(src), DialogMaps(s.FolderMaps())...))
	if err != nil {
		return s.report(Failed, step, err.Error())
	}
	h := sha256.Sum256(want)
	line := fmt.Sprintf("%s: %s (%s)", s.show(added), what, hex.EncodeToString(h[:])[:16])
	have, err := os.ReadFile(added)
	if err == nil && bytes.Equal(have, want) {
		return s.report(OK, step, line)
	}
	why := older
	if err != nil {
		why = "not there"
	} else if spec.MapList && moviepatch.MapListOnly(have, want) {
		// Start-Client's front wrote the maps of the server a login went to (moviepatch.WriteMapList): current for a
		// check; the setup puts the copy's own list back (the front writes the server's again at the next login)
		if s.Check {
			return s.report(OK, step, line+" (with the map list of the server logged in to last)")
		}
		why = "the map list of the server logged in to last"
	} else if moviepatch.LoginStatusOnly(have, want) {
		// Start-Client wrote the last game's login into the cover (moviepatch.WriteLoginStatus): the same rule
		if s.Check {
			return s.report(OK, step, line+" (with the last game's login status)")
		}
		why = "the last game's login status"
	}
	if s.Check {
		st := Stale
		if err != nil {
			st = Missing
		}
		return s.report(st, step, s.show(added)+": "+why)
	}
	tmp := added + ".partial"
	err = os.WriteFile(tmp, want, 0o644)
	if err == nil {
		err = os.Rename(tmp, added)
	}
	if err != nil {
		os.Remove(tmp)
		return s.report(Failed, step, fmt.Sprintf("%s: %v (is the game running from this copy?)", s.show(added), err))
	}
	return s.report(Done, step, fmt.Sprintf("%s (was: %s)", line, why))
}

// removePicker takes a server picker of an earlier picker-mode start out of the client copy.
func (s *Setup) removePicker(step, copy string) bool {
	added := filepath.Join(copy, filepath.FromSlash(moviepatch.Rel))
	if _, err := os.Lstat(added); errors.Is(err, os.ErrNotExist) {
		return true
	}
	if s.Check {
		return s.report(Stale, step, s.show(added)+": the server picker of picker mode (removed at the next start)")
	}
	if err := os.Remove(added); err != nil {
		return s.report(Failed, step, fmt.Sprintf("%s: %v (is the game running from this copy?)", s.show(added), err))
	}
	return s.report(Done, step, s.show(added)+" removed (picker mode is off)")
}
