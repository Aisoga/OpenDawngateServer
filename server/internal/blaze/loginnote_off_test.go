package blaze

import (
	"net"
	"strings"
	"testing"

	"dawngate/server/internal/store"
	"dawngate/server/internal/tunnel"
)

// noteConn is a client through the tunnel whose Start-Client's hello named maps and skins (nil: none named) and said
// whether skin downloads are off.
func noteConn(maps []tunnel.InstalledMap, skins []tunnel.InstalledSkin, off bool) *Conn {
	lo := net.ParseIP("127.0.0.1").To4()
	return &Conn{tun: tunnel.FakeSessionContentAddr(lo, 10041, "rel-A", true, maps, skins, off)}
}

// SKINFALL5: a player who turned skin downloads off (the hello's flag) is told nothing about skins, maps as before;
// the same copy without the flag (a version 5 hello) is told about both; an older hello (no skins named) can't be
// told about skins either way; a copy that holds everything gets no line; This PC is never told.
func TestLoginContentNoticeDownloadsOff(t *testing.T) {
	withLevels(t, ringLevel)
	ts := loginNoteServer(t, true, nil)
	s := ts.s
	acct := store.Account{}
	who := func(id int64, name string) store.Persona { return store.Persona{ID: id, Name: name} }
	mapOnly := contentNoticeText(nil, 0, []string{"Test Ring"}, true)
	both := contentNoticeText([]string{"Ash Fixture"}, 0, []string{"Test Ring"}, true)
	// the cases: off1 lacks ash and the map's version (off: the map alone told); off2 lacks both skins (another ember)
	// and holds the map (off: nothing told, a line); on3 is off1's copy with downloads on (a version 5 hello: both
	// told); off4 holds everything (no line); old5 named no skins (an older hello: skins can't be told, the map is)
	for i, cs := range []struct {
		name  string
		c     *Conn
		text  string
		lines []string
	}{
		{"off1", noteConn([]tunnel.InstalledMap{ringOther}, []tunnel.InstalledSkin{gEmber}, true), mapOnly,
			[]string{`login notice for 1 "off1": skins not told (its Start-Client says skin downloads are off): lacks ` +
				"fixture_ash; lacks CM_Ring: its copy's zz_CM_Ring.snap is " + ringOther.Short(), `; told "` + mapOnly + `"`}},
		{"off2", noteConn([]tunnel.InstalledMap{ringServer}, []tunnel.InstalledSkin{gEmberOther}, true), "",
			[]string{`login notice for 2 "off2": skins not told (its Start-Client says skin downloads are off): lacks ` +
				"fixture_ash, fixture_ember; not told: nothing a restart is known to fix"}},
		{"on3", noteConn([]tunnel.InstalledMap{ringOther}, []tunnel.InstalledSkin{gEmber}, false), both,
			[]string{`login notice for 3 "on3": lacks fixture_ash: its copy has no fixture_ash`, `; told "` + both + `"`}},
		{"off4", noteConn([]tunnel.InstalledMap{ringServer}, []tunnel.InstalledSkin{gEmber, gAsh}, true), "", nil},
		{"old5", noteConn([]tunnel.InstalledMap{ringOther}, nil, false), mapOnly,
			[]string{`login notice for 5 "old5": lacks CM_Ring`, "can't tell for fixture_ash: its Start-Client names no skins",
				`; told "` + mapOnly + `"`}},
	} {
		before := len(ts.log.String())
		if got := s.contentNoticeFor(cs.c, acct, who(int64(i+1), cs.name)); got != cs.text {
			t.Errorf("%s: told %q, want %q", cs.name, got, cs.text)
		}
		log := ts.log.String()[before:]
		if cs.lines == nil && strings.Contains(log, "login notice for") {
			t.Errorf("%s: a line for a copy that holds everything:\n%s", cs.name, log)
		}
		for _, want := range cs.lines {
			if !strings.Contains(log, want) {
				t.Errorf("%s: the log lacks %q:\n%s", cs.name, want, log)
			}
		}
		if cs.text != "" && strings.Contains(cs.text, "skin") != (cs.name == "on3") {
			t.Errorf("%s: the text %q", cs.name, cs.text)
		}
	}
	// This PC: never told, with the flag too
	s.Accounts.LocalTrust = true
	if got := s.contentNoticeFor(noteConn([]tunnel.InstalledMap{ringOther}, []tunnel.InstalledSkin{}, true), acct, who(6, "pc6")); got != "" {
		t.Errorf("This PC told %q", got)
	}
	if log := ts.log.String(); !strings.Contains(log, `login notice for 6 "pc6": skins not told`) ||
		!strings.Contains(log, "; not told: This PC (--local-trust)") {
		t.Errorf("This PC's log:\n%s", log)
	}
}
