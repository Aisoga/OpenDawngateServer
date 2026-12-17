package blaze

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"dawngate/server/internal/content"
	"dawngate/server/internal/store"
)

// LOGINNOTE: a notice at the login when the player's copy lacks a custom skin or a map this server offers and a
// restart through Start-Client would fix it. Start-Client downloads the server's packages after the login (skin and map
// delivery) and installs them at its next start, so without a word the player keeps playing without them, and the
// skin guard withholds a skin from everyone in their games. The notice is the map check's record (MapNoteID, flags 3:
// a "System" chat line and the main menu's notification row, mapNoteSeconds), one per login naming skins and maps
// together, after the login's other system messages (handleLoginPersona). It is pushed without tellMap's count: its
// text differs from every refusal's, so a later refusal on the connection shows without a " (2)" (the client shows a
// record's text once, by text: a changed text shows again).

// contentLack is one custom skin or offered map a player's copy lacks.
type contentLack struct {
	name   string // the skin's name (lower case) or the level's, for the log
	shown  string // the skin's title or the map's display name, for the player
	why    string // the check's reason, for the log
	served bool   // the server hands its package out (SkinServed, MapServed)
	// counted: a skin the notice counts instead of naming (skinNamed false)
	counted bool
	item    content.Item // a skin's item (whether the notice may name it: skinNamed)
}

// loginLacks are what c's copy lacks of this server's custom skins and offered maps that a restart fixes (tell: a skin
// whose holdsSkin kind is skinAbsent or skinOtherVersion, a map whose canLoad fails by its version), and why the
// others the check couldn't settle stay untold (untold: a client without the tunnel, an older Start-Client's hello, a
// skin the server knows no version of, a map refused by the release check). A client whose Start-Client said in its
// hello that skin downloads are off (skinDownloadsOff) gets no word about skins (SKINFALL5): the skins it lacks are
// only listed in off, for the log, and no skin is untold.
func (s *Server) loginLacks(c *Conn) (skins, maps []contentLack, untold, off []string) {
	downloadsOff := skinDownloadsOff(c)
	for _, it := range s.customSkins() {
		name := strings.ToLower(it.Name)
		chk := s.holdsSkin(c, name, skinTitle(it))
		switch {
		case chk.kind == skinHeld:
		case downloadsOff:
			if chk.kind == skinAbsent || chk.kind == skinOtherVersion {
				off = append(off, name)
			}
		case chk.kind == skinAbsent || chk.kind == skinOtherVersion:
			skins = append(skins, contentLack{name: name, shown: skinTitle(it), why: chk.why,
				served: s.SkinServed != nil && s.SkinServed(name), item: it})
		default:
			untold = append(untold, name+": "+chk.why)
		}
	}
	for _, l := range OfferedLevels(s.hostedLevel(), s.CustomLevels) {
		mc := s.canLoad(c, l.Name)
		switch {
		case mc.ok:
		case mc.version:
			maps = append(maps, contentLack{name: l.Name, shown: LevelDisplay(l.Name), why: mc.why, served: s.mapServed(l.Name)})
		default:
			untold = append(untold, l.Name+": "+mc.why)
		}
	}
	return skins, maps, untold, off
}

// skinDownloadsOff says whether c's Start-Client said in its session hello that its player turned skin downloads off
// (tunnel.Addr.SkinDownloadsOff; false for a direct client and an earlier hello).
func skinDownloadsOff(c *Conn) bool { return c.TunnelAddr().SkinDownloadsOff() }

// contentNotice tells c's player (account a, persona p) at the login what its copy lacks (loginLacks) and how a
// restart gets it, and logs one line for a login that lacks something: what, whether it is handed out, and the text
// told or why nothing was told. This PC (Accounts.LocalTrust) is never told. A custom skin the account may neither use
// nor buy (skinNamed) is counted in the text, never named (LOGINNOTE2); the log keeps every name. A player who turned
// skin downloads off is told nothing about skins (SKINFALL5: maps as before); the log names the skins it lacks.
func (s *Server) contentNotice(c *Conn, a store.Account, p store.Persona) {
	if text := s.contentNoticeFor(c, a, p); text != "" {
		s.sys.mu.Lock()
		s.pushSystemLocked(c, []ClientMessage{MapNoteMessage(text)})
		s.sys.mu.Unlock()
	}
}

// contentNoticeFor is contentNotice's text for c ("": nothing to tell) after its log line.
func (s *Server) contentNoticeFor(c *Conn, a store.Account, p store.Persona) string {
	if c == nil {
		return ""
	}
	skins, maps, untold, off := s.loginLacks(c)
	if len(skins)+len(maps)+len(untold)+len(off) == 0 {
		return ""
	}
	var parts []string
	if len(off) > 0 {
		parts = append(parts, "skins not told (its Start-Client says skin downloads are off): lacks "+strings.Join(off, ", "))
	}
	served := len(skins)+len(maps) > 0
	if len(skins)+len(maps) > 0 {
		var whys []string
		for _, l := range append(append([]contentLack(nil), skins...), maps...) {
			whys = append(whys, l.name+": "+l.why)
			served = served && l.served
		}
		if len(skins) > 0 && !s.Accounts.LocalTrust {
			owner := s.ownerOf(a, nil)
			var counted []string
			for i := range skins {
				if !s.skinNamed(owner, skins[i].item) {
					skins[i].counted = true
					counted = append(counted, skins[i].name)
				}
			}
			if len(counted) > 0 {
				whys = append(whys, "counted, not named (the account neither owns nor can buy it): "+
					strings.Join(counted, ", "))
			}
		}
		parts = append(parts, fmt.Sprintf("lacks %s (handed out: %s)", strings.Join(whys, "; "), yesNo(served)))
	}
	if len(untold) > 0 {
		parts = append(parts, "can't tell for "+strings.Join(untold, "; "))
	}
	head := fmt.Sprintf("   login notice for %d %q: %s", p.ID, p.Name, strings.Join(parts, "; "))
	switch {
	case s.Accounts.LocalTrust:
		s.Log.Logf("blaze", "%s; not told: This PC (--local-trust)", head)
		return ""
	case contentChosen(c): // LAUNCH2a: what the copy lacks is the player's choice in the launcher
		s.Log.Logf("blaze", "%s; not told: the player chose this server's content in Start-Client's launcher (its hello)", head)
		return ""
	case len(skins)+len(maps) == 0:
		s.Log.Logf("blaze", "%s; not told: nothing a restart is known to fix", head)
		return ""
	}
	var named []string
	counted := 0
	for _, l := range skins {
		if l.counted {
			counted++
		} else {
			named = append(named, l.shown)
		}
	}
	text := contentNoticeText(named, counted, lackNames(maps), served)
	s.Log.Logf("blaze", "%s; told %q", head, text)
	return text
}

func lackNames(l []contentLack) []string {
	out := make([]string, len(l))
	for i, x := range l {
		out[i] = x.shown
	}
	return out
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// loginNotePrefix opens every login notice (the tests tell it from the map check's refusals on the same record by it).
const loginNotePrefix = "Your game lacks "

// The notification's text box (the envelope's panel, the row opened; a picture of the live client): four
// lines, word-wrapped, also after a hyphen, nothing past the fourth line (no scroll bar). The 154-character text of
// the first try (two skin titles of 12 and 20 characters) showed as four lines ending "… Start-" / "… from this" /
// "server: close the game and start Start-" and lost the rest: the wrap at 39
// characters reproduces those lines (TestNoticeBoxCalibration). A notice must fit at noticeBoxWidth, a margin of 5
// characters for letters wider than that text's [inferred: the font is proportional; capitals and W/M are wider].
const (
	noticeBoxLines = 4
	noticeBoxWidth = 34
)

// noticeBoxWrap is text wrapped as the notification box wraps it (greedy, at blanks and after hyphens; a piece longer
// than a line is cut) at width characters a line.
func noticeBoxWrap(text string, width int) []string {
	var lines []string
	cur := ""
	for _, word := range strings.Fields(text) {
		for i, piece := range hyphenPieces(word) {
			sep := ""
			if i == 0 && cur != "" {
				sep = " "
			}
			if utf8.RuneCountInString(cur+sep+piece) <= width {
				cur += sep + piece
				continue
			}
			if cur != "" {
				lines = append(lines, cur)
			}
			for r := []rune(piece); ; r = r[width:] {
				if len(r) <= width {
					cur = string(r)
					break
				}
				lines = append(lines, string(r[:width]))
			}
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines
}

// hyphenPieces cuts a word after each hyphen ("Start-Client.exe": "Start-", "Client.exe").
func hyphenPieces(word string) []string {
	var out []string
	for {
		i := strings.Index(word, "-")
		if i < 0 || i == len(word)-1 {
			return append(out, word)
		}
		out, word = append(out, word[:i+1]), word[i+1:]
	}
}

// fitsNoticeBox reports whether text shows whole in the notification's box.
func fitsNoticeBox(text string) bool {
	return len(noticeBoxWrap(text, noticeBoxWidth)) <= noticeBoxLines
}

// contentNoticeText is the login notice's text for the custom skins and maps a copy lacks (or has in another version:
// "lacks" the server's): skins it names by their titles, counted more it only counts (LOGINNOTE2: skins the account
// may neither use nor buy; their titles never reach the player), maps by their names. served when the server hands
// out every one of them (Start-Client fetched them at this login; the restart installs them), else the player copies
// the packages. It always passes NoticeText and fits the notification's box (fitsNoticeBox): names that don't fit (or
// hold a character the chat reads as markup) become counts ("2 custom skins and 1 map"), counts that don't the bare
// kinds. [Our wording: the approved "This server has <names> that your game doesn't have yet. ..." didn't fit the
// box; LOGINNOTE live. LOGINNOTE2's counted wording is the user's (2026-12-07), not seen live.]
func contentNoticeText(skins []string, counted int, maps []string, served bool) string {
	nSkins := len(skins) + counted
	var text string
	for _, what := range []string{contentNames(skins, counted, maps), contentCounts(nSkins, len(maps)),
		contentKinds(nSkins, len(maps))} {
		text = noticeWith(what, nSkins, len(maps), served)
		if t, err := NoticeText(text); err == nil && fitsNoticeBox(t) {
			return t
		}
	}
	return text // the bare kinds (TestContentNoticeText: they always fit)
}

// noticeWith is the notice's text naming what (names, counts or kinds) for skins custom skins and maps maps.
func noticeWith(what string, skins, maps int, served bool) string {
	obj := "them"
	if skins+maps == 1 {
		obj = "it"
	}
	if served {
		return fmt.Sprintf("%s%s. Close the game and restart Start-Client.exe to install %s.", loginNotePrefix, what, obj)
	}
	folder := "skins and maps folders"
	switch {
	case maps == 0:
		folder = "skins folder"
	case skins == 0:
		folder = "maps folder"
	}
	return fmt.Sprintf("%s%s. Copy %s into the %s beside Start-Client.exe and restart it.", loginNotePrefix, what, obj,
		folder)
}

// contentNames are "the custom skin Ember", "the custom skins Ember and Ash, and the map Test Ring", with counted
// skins "2 of this server's custom skins", "one of this server's custom skins and the map Test Ring", "the custom
// skin Ember and 2 other custom skins".
func contentNames(skins []string, counted int, maps []string) string {
	var s, m string
	switch len(skins) {
	case 0:
	case 1:
		s = "the custom skin " + skins[0]
	default:
		s = "the custom skins " + joinTitles(skins)
	}
	listed := len(skins) > 1 // s holds an "and" already
	switch {
	case counted == 0:
	case len(skins) == 0 && counted == 1:
		s = "one of this server's custom skins"
	case len(skins) == 0:
		s = fmt.Sprintf("%d of this server's custom skins", counted)
	default:
		other := fmt.Sprintf("%d other custom skins", counted)
		if counted == 1 {
			other = "one other custom skin"
		}
		if listed {
			s += ", and " + other
		} else {
			s += " and " + other
		}
		listed = true
	}
	switch len(maps) {
	case 0:
	case 1:
		m = "the map " + maps[0]
	default:
		m = "the maps " + joinTitles(maps)
	}
	switch {
	case m == "":
		return s
	case s == "":
		return m
	case listed:
		return s + ", and " + m
	}
	return s + " and " + m
}

// skinNamed reports whether the login notice may name the custom skin it to this owner (LOGINNOTE2, the user's rule):
// when the ownership rule gives it the skin (bought, granted, an admin's, free, default), or, with the economy on,
// when the skin is for sale. A held skin it doesn't own is only counted.
func (s *Server) skinNamed(o Owner, it content.Item) bool {
	t := s.econ()
	if t.Owns(o.Holder(), it) {
		return true
	}
	_, sold := t.Price(it.CatalogID)
	return t.On() && sold
}

// contentCounts are "1 custom skin", "2 custom skins and 1 map".
func contentCounts(skins, maps int) string {
	var parts []string
	if skins > 0 {
		parts = append(parts, plural(skins, "custom skin"))
	}
	if maps > 0 {
		parts = append(parts, plural(maps, "map"))
	}
	return strings.Join(parts, " and ")
}

// contentKinds are "custom skins", "maps", "custom skins and maps".
func contentKinds(skins, maps int) string {
	switch {
	case maps == 0:
		return "custom skins"
	case skins == 0:
		return "maps"
	}
	return "custom skins and maps"
}
