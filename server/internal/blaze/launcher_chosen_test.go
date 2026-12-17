package blaze

import (
	"net"
	"strings"
	"testing"

	"dawngate/server/internal/store"
	"dawngate/server/internal/tunnel"
)

// chosenConn is a client through the tunnel whose Start-Client chose the content in its launcher (the hello's bit 1).
func chosenConn(maps []tunnel.InstalledMap, skins []tunnel.InstalledSkin) *Conn {
	lo := net.ParseIP("127.0.0.1").To4()
	return &Conn{tun: tunnel.FakeSessionChosenAddr(lo, 10041, "rel-A", true, maps, skins)}
}

// LAUNCH2a: a login whose hello says the content was chosen in the launcher gets no notice, whatever its copy lacks
// (skins and maps), and one line saying why; the same copy without the bit is told as before (TestLoginContentNotice*
// pin the texts).
func TestLoginContentNoticeChosen(t *testing.T) {
	withLevels(t, ringLevel)
	ts := loginNoteServer(t, true, nil)
	s := ts.s
	acct := store.Account{}
	lacks := []tunnel.InstalledMap{ringOther}
	if got := s.contentNoticeFor(chosenConn(lacks, []tunnel.InstalledSkin{gEmber}), acct, store.Persona{ID: 1, Name: "ch1"}); got != "" {
		t.Errorf("chosen: told %q", got)
	}
	log := ts.log.String()
	if !strings.Contains(log, `login notice for 1 "ch1": lacks fixture_ash`) ||
		!strings.Contains(log, "; not told: the player chose this server's content in Start-Client's launcher (its hello)") {
		t.Errorf("the log:\n%s", log)
	}
	want := contentNoticeText([]string{"Ash Fixture"}, 0, []string{"Test Ring"}, true)
	if got := s.contentNoticeFor(noteConn(lacks, []tunnel.InstalledSkin{gEmber}, false), acct, store.Persona{ID: 2, Name: "on2"}); got != want {
		t.Errorf("without the bit: told %q, want %q", got, want)
	}
	if !contentChosen(chosenConn(nil, nil)) || contentChosen(noteConn(nil, nil, true)) || contentChosen(nil) {
		t.Error("contentChosen")
	}
}

// LAUNCH2a: the map check's messages for a launcher client name the launcher and Play, fit the notification's box and
// fall back to shorter forms for long names; a client without the bit keeps the old texts; a check not decided by the
// map's version (the release rule) keeps the old text with the bit too.
func TestMapCheckLauncherTexts(t *testing.T) {
	withLevels(t, ringLevel)
	s := &Server{MapVersions: ringVersions(), Release: "rel-A"}
	mc := s.canLoad(chosenConn([]tunnel.InstalledMap{ringOther}, []tunnel.InstalledSkin{}), "CM_Ring")
	if mc.ok || !mc.version || !mc.chosen {
		t.Fatalf("canLoad: %+v", mc)
	}
	if none := s.canLoad(chosenConn([]tunnel.InstalledMap{mmInstall}, nil), "CM_Ring"); none.ok || !none.chosen {
		t.Errorf("without the archive: %+v", none)
	}
	for _, c := range []struct{ what, got, want string }{
		{"join", s.mapRefusedText("CM_Ring", `"[Ring] MP1"`, mc),
			`You can't join "[Ring] MP1": your game lacks its map Test Ring. Close the game, switch the map on in the launcher and press Play.`},
		{"join, a long name", s.mapRefusedText("CM_Ring", `"`+strings.Repeat("Friday night fun ", 3)+`"`, mc),
			"You can't join this game: your game lacks its map Test Ring. Close the game, switch the map on in the launcher and press Play."},
		{"join, markup in the name", s.mapRefusedText("CM_Ring", `"a<b"`, mc),
			"You can't join this game: your game lacks its map Test Ring. Close the game, switch the map on in the launcher and press Play."},
		{"create", s.mapFallbackText("CM_Ring", mc),
			"Your game plays on The Dawngate instead of Test Ring. To play it, close the game, switch the map on in the launcher and press Play."},
		{"queue", s.mapQueueText("CM_Ring", "", mc),
			"You can't queue: your game lacks the queue's map Test Ring. Close the game, switch the map on in the launcher and press Play."},
		{"queue, a party", s.mapQueueText("CM_Ring", "alpha", mc),
			"alpha's party can't queue with you: your game lacks the queue's map. Close the game, switch it on in the launcher and press Play."},
	} {
		if c.got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.what, c.got, c.want)
		}
		if !fitsNoticeBox(c.got) || strings.Contains(c.got, "LAUNCH") {
			t.Errorf("%s: doesn't fit the box: %q", c.what, noticeBoxWrap(c.got, noticeBoxWidth))
		}
	}
	// every form fits, also with the longest names: the last forms name nothing
	long := strings.Repeat("W", 40)
	for _, txt := range []string{launcherRefusedText("CM_Ring", long), launcherFallbackText("CM_Ring"),
		launcherQueueText("CM_Ring", long+"'s party can't queue with you")} {
		if !fitsNoticeBox(txt) {
			t.Errorf("doesn't fit: %q", txt)
		}
	}
	// without the bit: the old texts
	old := mc
	old.chosen = false
	if got := s.mapRefusedText("CM_Ring", `"x"`, old); !strings.Contains(got, "Copy this server's version of its map package") {
		t.Errorf("without the bit: %q", got)
	}
	// a check by the release (MM_Map_v3 has no version): the old text, bit or not
	rel := s.canLoad(&Conn{tun: tunnel.FakeSessionChosenAddr(net.ParseIP("127.0.0.1").To4(), 1, "rel-B", false, nil, nil)},
		"MM_Map_v3")
	if rel.ok || rel.chosen || !strings.Contains(s.mapRefusedText("MM_Map_v3", `"x"`, rel), "Start-Client.exe of") {
		t.Errorf("the release rule: %+v", rel)
	}
}
